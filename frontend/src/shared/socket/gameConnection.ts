// The game WebSocket, without React. useGameSocket wraps it; everything else talks to the server through that hook.
//
// It owns what has to survive a dropped connection: the resume token, the last `seq` seen, the chat messages the
// server hasn't acked yet, and the pending search. On an unexpected close it reconnects with exponential backoff and
// full jitter inside the server's 15 s grace, sends `resume { token, lastSeq }`, then re-sends un-acked messages (the
// server acks a repeated `clientMsgId` again but never delivers it twice). Events with a `seq` it has already seen
// are dropped, so a replay never duplicates a bubble. Token and lastSeq live in sessionStorage, so reloading the tab
// resumes the round.
import type { ChatMessage, ClientEvent, FindSession, ServerEvent } from '../protocol/types'

export type ConnectionStatus = 'idle' | 'connecting' | 'open' | 'reconnecting'

type KeyValueStorage = Pick<Storage, 'getItem' | 'setItem' | 'removeItem'>

export interface GameConnectionOptions {
  url: string
  onEvent: (event: ServerEvent) => void
  onStatus: (status: ConnectionStatus) => void
  /** The connection couldn't come back within the grace; the round (or search) is gone. */
  onLost: () => void
  storage?: KeyValueStorage | null
  /** Server resume grace (plan §3.4). */
  graceMs?: number
  backoffBaseMs?: number
  backoffMaxMs?: number
  /** In a round, no server event for this long means a silent drop (timer_sync comes every 30 s). */
  staleMs?: number
  /** How often to check for a silent drop while in a round or searching. */
  watchdogMs?: number
  random?: () => number
  now?: () => number
}

export const RESUME_STORAGE_KEY = 'humai.resume'

interface SavedResume {
  token: string
  lastSeq: number
}

/** The saved resume token and lastSeq, if this tab was in a round. */
export function readSavedResume(storage: KeyValueStorage | null | undefined): SavedResume | null {
  try {
    const raw = storage?.getItem(RESUME_STORAGE_KEY)
    if (!raw) return null
    const value: unknown = JSON.parse(raw)
    if (
      typeof value === 'object' &&
      value !== null &&
      'token' in value &&
      'lastSeq' in value &&
      typeof value.token === 'string' &&
      typeof value.lastSeq === 'number'
    ) {
      return { token: value.token, lastSeq: value.lastSeq }
    }
  } catch {
    // Unavailable storage or bad JSON: start clean.
  }
  return null
}

/** `ws(s)://<this origin>/ws`: same origin in production, the Vite proxy or MSW in dev. */
export function defaultGameSocketUrl(): string {
  return `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/ws`
}

function sessionStorageOrNull(): KeyValueStorage | null {
  try {
    return globalThis.sessionStorage ?? null
  } catch {
    return null
  }
}

function isServerEvent(value: unknown): value is ServerEvent {
  return typeof value === 'object' && value !== null && 'type' in value && typeof value.type === 'string'
}

export class GameConnection {
  private readonly opts: Required<Omit<GameConnectionOptions, 'storage'>> & { storage: KeyValueStorage | null }
  private ws: WebSocket | null = null
  private status: ConnectionStatus = 'idle'
  private token: string | null = null
  private lastSeq = 0
  private search: FindSession | null = null
  private readonly unacked = new Map<string, ChatMessage>()
  private droppedAt: number | null = null
  private attempt = 0
  private retryTimer: ReturnType<typeof setTimeout> | null = null
  private watchdog: ReturnType<typeof setInterval> | null = null
  private lastEventAt = 0
  private disposed = false

  constructor(options: GameConnectionOptions) {
    this.opts = {
      graceMs: 15_000,
      backoffBaseMs: 500,
      backoffMaxMs: 4_000,
      staleMs: 45_000,
      watchdogMs: 5_000,
      random: Math.random,
      now: Date.now,
      ...options,
      storage: options.storage === undefined ? sessionStorageOrNull() : options.storage,
    }
    const saved = readSavedResume(this.opts.storage)
    if (saved) {
      this.token = saved.token
      this.lastSeq = saved.lastSeq
    }
  }

  /** Start listening for page events; resume at once if the tab was in a round before a reload. */
  attach(): void {
    window.addEventListener('online', this.onWake)
    document.addEventListener('visibilitychange', this.onVisibility)
    if (this.token) this.reconnectNow()
  }

  /** Stop everything and close the socket (component unmount). The saved resume stays for a reload. */
  dispose(): void {
    this.disposed = true
    window.removeEventListener('online', this.onWake)
    document.removeEventListener('visibilitychange', this.onVisibility)
    this.clearTimers()
    this.closeSocket(1000)
    this.setStatus('idle')
  }

  get hasSession(): boolean {
    return this.token !== null
  }

  /** Send a client event. Returns false when it couldn't go out now (chat messages are retried after a resume). */
  send(event: ClientEvent): boolean {
    if (this.disposed) return false
    switch (event.type) {
      case 'find_session':
        this.search = event
        if (this.ws?.readyState === WebSocket.OPEN) return this.write(event)
        // A new search starts a new player session on a new socket.
        this.forgetRound()
        this.reconnectNow()
        return true
      case 'cancel_search':
        this.search = null
        break
      case 'chat_message':
        this.unacked.set(event.clientMsgId, event)
        break
      case 'leave_session': {
        // Skipping ends our round (D13): nothing to resume after this.
        const sent = this.write(event)
        this.forgetRound()
        return sent
      }
      default:
        break
    }
    return this.write(event)
  }

  /** End the session on purpose (hidden-tab AFK, D13): close cleanly, never resume. */
  endSession(): void {
    this.forgetRound()
    this.search = null
    this.clearTimers()
    this.closeSocket(1000)
    this.setStatus('idle')
  }

  // --- internals ---

  private write(event: ClientEvent): boolean {
    if (this.ws?.readyState !== WebSocket.OPEN) return false
    this.ws.send(JSON.stringify(event))
    return true
  }

  private setStatus(status: ConnectionStatus): void {
    if (this.status === status) return
    this.status = status
    this.opts.onStatus(status)
  }

  private get wantsConnection(): boolean {
    return this.token !== null || this.search !== null
  }

  private save(): void {
    try {
      if (this.token) {
        const saved: SavedResume = { token: this.token, lastSeq: this.lastSeq }
        this.opts.storage?.setItem(RESUME_STORAGE_KEY, JSON.stringify(saved))
      } else {
        this.opts.storage?.removeItem(RESUME_STORAGE_KEY)
      }
    } catch {
      // Storage full or blocked: resume after a reload won't work, a dropped socket still will.
    }
  }

  private forgetRound(): void {
    this.token = null
    this.lastSeq = 0
    this.unacked.clear()
    this.save()
  }

  private clearTimers(): void {
    if (this.retryTimer !== null) clearTimeout(this.retryTimer)
    if (this.watchdog !== null) clearInterval(this.watchdog)
    this.retryTimer = null
    this.watchdog = null
  }

  private closeSocket(code: number): void {
    const ws = this.ws
    if (!ws) return
    this.ws = null
    ws.onopen = ws.onmessage = ws.onclose = ws.onerror = null
    if (ws.readyState === WebSocket.CONNECTING || ws.readyState === WebSocket.OPEN) ws.close(code)
  }

  private reconnectNow(): void {
    if (this.retryTimer !== null) clearTimeout(this.retryTimer)
    this.retryTimer = null
    this.attempt = 0
    this.open()
  }

  private open(): void {
    if (this.disposed) return
    this.closeSocket(1000)
    this.setStatus(this.droppedAt === null ? 'connecting' : 'reconnecting')
    const ws = new WebSocket(this.opts.url)
    this.ws = ws
    ws.onopen = () => this.onOpen()
    ws.onmessage = (e: MessageEvent) => this.onMessage(e.data)
    ws.onclose = () => this.onDrop()
    // An error is always followed by a close; handle it there.
    ws.onerror = null
    this.startWatchdog()
  }

  private onOpen(): void {
    this.droppedAt = null
    this.attempt = 0
    this.lastEventAt = this.opts.now()
    this.setStatus('open')
    if (this.token) {
      this.write({ type: 'resume', token: this.token, lastSeq: this.lastSeq })
      for (const message of this.unacked.values()) this.write(message)
    } else {
      this.lastSeq = 0 // a fresh player session numbers its events from 1
      if (this.search) this.write(this.search)
    }
  }

  private onMessage(data: unknown): void {
    if (typeof data !== 'string') return
    let event: unknown
    try {
      event = JSON.parse(data)
    } catch {
      return
    }
    if (!isServerEvent(event)) return
    this.lastEventAt = this.opts.now()
    if (typeof event.seq === 'number') {
      if (event.seq <= this.lastSeq) return // already seen: a replay after resume
      if (import.meta.env.DEV && event.seq > this.lastSeq + 1 && this.lastSeq > 0) {
        console.warn(`[socket] seq gap: ${this.lastSeq} → ${event.seq}`)
      }
      this.lastSeq = event.seq
    }

    switch (event.type) {
      case 'match_found':
        if (!this.search) {
          // The player cancelled while the server was pairing them (the two crossed). Don't take the seat: close, so
          // the server sees a dead seat and handles it like a closed tab.
          this.endSession()
          return
        }
        this.search = null
        this.token = event.resumeToken
        this.unacked.clear()
        break
      case 'message_ack':
      case 'message_rejected':
        this.unacked.delete(event.clientMsgId)
        break
      case 'reveal_result':
        // The round is over: nothing left to resume. The socket stays open for a report or the next search.
        this.token = null
        this.unacked.clear()
        break
      case 'error':
        if (event.code === 'session.expired') this.forgetRound()
        if (this.search && !this.token) this.search = null // a refused find_session (busy, rate limited, …)
        break
      default:
        break
    }
    this.save()
    this.opts.onEvent(event)
  }

  private onDrop(): void {
    this.ws = null
    if (this.disposed) return
    if (!this.wantsConnection) {
      this.clearTimers()
      this.setStatus('idle')
      return
    }
    this.droppedAt ??= this.opts.now()
    this.scheduleRetry()
  }

  private scheduleRetry(): void {
    const elapsed = this.opts.now() - (this.droppedAt ?? this.opts.now())
    if (elapsed >= this.opts.graceMs) {
      this.giveUp()
      return
    }
    const cap = Math.min(this.opts.backoffMaxMs, this.opts.backoffBaseMs * 2 ** this.attempt)
    const delay = Math.min(this.opts.random() * cap, this.opts.graceMs - elapsed)
    this.attempt++
    this.setStatus('reconnecting')
    this.retryTimer = setTimeout(() => {
      this.retryTimer = null
      this.open()
    }, delay)
  }

  private giveUp(): void {
    this.forgetRound()
    this.search = null
    this.droppedAt = null
    this.clearTimers()
    this.closeSocket(1000)
    this.setStatus('idle')
    this.opts.onLost()
  }

  private startWatchdog(): void {
    if (this.watchdog !== null) return
    this.watchdog = setInterval(() => this.checkHealth(), this.opts.watchdogMs)
  }

  /**
   * Catch silent mobile drops: no event for `staleMs` in a round, or a socket that died while the tab slept.
   * `woken` (tab visible again, network back) skips a pending backoff wait: now is the best moment to retry.
   */
  private checkHealth(woken = false): void {
    if (!this.wantsConnection) {
      if (this.watchdog !== null) clearInterval(this.watchdog)
      this.watchdog = null
      return
    }
    if (this.retryTimer !== null && !woken) return
    const ws = this.ws
    const dead = !ws || ws.readyState === WebSocket.CLOSING || ws.readyState === WebSocket.CLOSED
    const stale =
      this.token !== null && ws?.readyState === WebSocket.OPEN && this.opts.now() - this.lastEventAt > this.opts.staleMs
    if (dead || stale) {
      this.closeSocket(4000)
      this.droppedAt ??= this.opts.now()
      this.reconnectNow()
    }
  }

  private readonly onWake = () => this.checkHealth(true)

  private readonly onVisibility = () => {
    if (document.visibilityState === 'visible') this.checkHealth(true)
  }
}
