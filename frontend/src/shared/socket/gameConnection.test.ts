import { ws } from 'msw'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { server } from '../../mocks/node'
import type { ClientEvent, ServerEvent } from '../protocol/types'
import { type ConnectionStatus, GameConnection, type GameConnectionOptions, RESUME_STORAGE_KEY } from './gameConnection'

const URL = 'ws://localhost/game'

type Client = Parameters<Parameters<ReturnType<typeof ws.link>['addEventListener']>[1]>[0]['client']

/** A scripted server: records each connection's frames and lets the test push events or drop the socket. */
function fakeServer(onFrame?: (event: ClientEvent, conn: Conn) => void) {
  const conns: Conn[] = []
  server.use(
    ws.link(URL).addEventListener('connection', ({ client }) => {
      const conn = new Conn(client)
      conns.push(conn)
      client.addEventListener('message', (e) => {
        const event = JSON.parse(String(e.data)) as ClientEvent
        conn.received.push(event)
        onFrame?.(event, conn)
      })
    }),
  )
  return conns
}

class Conn {
  received: ClientEvent[] = []
  constructor(private readonly client: Client) {}
  send(event: ServerEvent) {
    this.client.send(JSON.stringify(event))
  }
  drop() {
    this.client.close(4001, 'test drop')
  }
}

class MemoryStorage {
  data = new Map<string, string>()
  getItem = (k: string) => this.data.get(k) ?? null
  setItem = (k: string, v: string) => void this.data.set(k, v)
  removeItem = (k: string) => void this.data.delete(k)
}

const matchFound = (seq: number, token = 'tok_resume_aaaaaaaaaa'): ServerEvent => ({
  type: 'match_found',
  seq,
  roundId: 'r1',
  serverNow: 1,
  endsAt: 120_001,
  earliestGuessAt: 45_001,
  resumeToken: token,
})

function nth(list: Conn[], i: number): Conn {
  const c = list[i]
  if (!c) throw new Error(`no connection #${i}`)
  return c
}

const conns: GameConnection[] = []
afterEach(() => {
  for (const c of conns.splice(0)) c.dispose()
})

function connect(opts: Partial<GameConnectionOptions> = {}) {
  const events: ServerEvent[] = []
  const statuses: ConnectionStatus[] = []
  const onLost = vi.fn()
  const storage = new MemoryStorage()
  const conn = new GameConnection({
    url: URL,
    onEvent: (e) => events.push(e),
    onStatus: (s) => statuses.push(s),
    onLost,
    storage,
    backoffBaseMs: 10,
    backoffMaxMs: 40,
    graceMs: 1_000,
    watchdogMs: 20,
    ...opts,
  })
  conns.push(conn)
  conn.attach()
  return { conn, events, statuses, onLost, storage }
}

const find: ClientEvent = { type: 'find_session', ageConfirmed: true }

describe('GameConnection', () => {
  it('opens on find_session and delivers typed events', async () => {
    const srv = fakeServer((e, c) => {
      if (e.type === 'find_session') c.send({ type: 'searching', seq: 1 })
    })
    const { conn, events, statuses } = connect()
    expect(conn.send(find)).toBe(true)
    await vi.waitFor(() => expect(events).toEqual([{ type: 'searching', seq: 1 }]))
    expect(srv[0]?.received).toEqual([find])
    expect(statuses).toEqual(['connecting', 'open'])
  })

  it('drops events with a seq it has already seen', async () => {
    const srv = fakeServer()
    const { conn, events } = connect()
    conn.send(find)
    await vi.waitFor(() => expect(srv[0]?.received).toHaveLength(1))
    const c = nth(srv, 0)
    c.send({ type: 'searching', seq: 1 })
    c.send({ type: 'searching', seq: 1 })
    c.send(matchFound(2))
    c.send({ type: 'partner_typing', seq: 2, state: 'start' })
    c.send({ type: 'partner_typing', seq: 3, state: 'start' })
    await vi.waitFor(() => expect(events.map((e) => e.seq)).toEqual([1, 2, 3]))
  })

  it('resumes after a drop with the token and lastSeq, then re-sends un-acked messages', async () => {
    const srv = fakeServer()
    const { conn, events, statuses, storage } = connect()
    conn.send(find)
    await vi.waitFor(() => expect(srv).toHaveLength(1))
    const first = nth(srv, 0)
    first.send(matchFound(1))
    first.send({ type: 'chat_message', seq: 2, id: 'p1', from: 'partner', text: 'hi', at: 2 })
    await vi.waitFor(() => expect(events).toHaveLength(2))
    expect(JSON.parse(storage.getItem(RESUME_STORAGE_KEY) ?? 'null')).toEqual({ token: 'tok_resume_aaaaaaaaaa', lastSeq: 2 })

    const acked: ClientEvent = { type: 'chat_message', clientMsgId: 'c1', text: 'one' }
    const lost: ClientEvent = { type: 'chat_message', clientMsgId: 'c2', text: 'two' }
    conn.send(acked)
    conn.send(lost)
    await vi.waitFor(() => expect(first.received).toHaveLength(3))
    first.send({ type: 'message_ack', seq: 3, clientMsgId: 'c1', id: 'm1', at: 3 })
    await vi.waitFor(() => expect(events).toHaveLength(3))

    first.drop()
    await vi.waitFor(() => expect(srv).toHaveLength(2))
    const second = nth(srv, 1)
    await vi.waitFor(() =>
      expect(second.received).toEqual([{ type: 'resume', token: 'tok_resume_aaaaaaaaaa', lastSeq: 3 }, lost]),
    )
    expect(statuses).toContain('reconnecting')
    expect(statuses.at(-1)).toBe('open')

    // The server replays from the ring; what we already have is dropped, the rest delivered once.
    second.send({ type: 'message_ack', seq: 3, clientMsgId: 'c1', id: 'm1', at: 3 })
    second.send({ type: 'message_ack', seq: 4, clientMsgId: 'c2', id: 'm2', at: 4 })
    second.send({ type: 'timer_sync', seq: 5, serverNow: 5, endsAt: 120_001 })
    await vi.waitFor(() => expect(events.map((e) => e.seq)).toEqual([1, 2, 3, 4, 5]))
  })

  it('resumes after a page reload from sessionStorage', async () => {
    const srv = fakeServer()
    const storage = new MemoryStorage()
    storage.setItem(RESUME_STORAGE_KEY, JSON.stringify({ token: 'tok_saved_bbbbbbbbbbbb', lastSeq: 7 }))
    const { conn } = connect({ storage })
    expect(conn.hasSession).toBe(true)
    await vi.waitFor(() => expect(srv[0]?.received).toEqual([{ type: 'resume', token: 'tok_saved_bbbbbbbbbbbb', lastSeq: 7 }]))
  })

  it('gives up after the grace and forgets the round', async () => {
    let accept = true
    const srv = fakeServer()
    server.use(
      ws.link(URL).addEventListener('connection', ({ client }) => {
        if (!accept) client.close(4002, 'down')
      }),
    )
    const { conn, onLost, storage } = connect({ graceMs: 150 })
    conn.send(find)
    await vi.waitFor(() => expect(srv).toHaveLength(1))
    nth(srv, 0).send(matchFound(1))
    await vi.waitFor(() => expect(storage.getItem(RESUME_STORAGE_KEY)).not.toBeNull())
    accept = false
    nth(srv, 0).drop()
    await vi.waitFor(() => expect(onLost).toHaveBeenCalledTimes(1), { timeout: 2_000 })
    expect(storage.getItem(RESUME_STORAGE_KEY)).toBeNull()
    expect(conn.hasSession).toBe(false)
  })

  it('re-sends find_session when the socket drops while searching', async () => {
    const srv = fakeServer()
    const { conn } = connect()
    conn.send(find)
    await vi.waitFor(() => expect(srv[0]?.received).toEqual([find]))
    nth(srv, 0).drop()
    await vi.waitFor(() => expect(srv[1]?.received).toEqual([find]))
  })

  it('stays closed after a drop when there is nothing to resume', async () => {
    const srv = fakeServer((e, c) => {
      if (e.type === 'find_session') c.send({ type: 'error', seq: 1, code: 'server.busy', retryAfterSec: 5 })
    })
    const { conn, statuses } = connect()
    conn.send(find)
    await vi.waitFor(() => expect(srv[0]?.received).toHaveLength(1))
    await vi.waitFor(() => expect(statuses.at(-1)).toBe('open'))
    nth(srv, 0).drop()
    await vi.waitFor(() => expect(statuses.at(-1)).toBe('idle'))
    await new Promise((r) => setTimeout(r, 100))
    expect(srv).toHaveLength(1)
  })

  it('treats a silent round as a drop and resumes', async () => {
    const srv = fakeServer()
    const { conn } = connect({ staleMs: 60 })
    conn.send(find)
    await vi.waitFor(() => expect(srv).toHaveLength(1))
    nth(srv, 0).send(matchFound(1))
    // No timer_sync arrives: the watchdog reconnects and resumes.
    await vi.waitFor(() => expect(srv[1]?.received[0]).toMatchObject({ type: 'resume', lastSeq: 1 }))
  })

  it('checks the socket when the tab becomes visible or the network comes back', async () => {
    const srv = fakeServer()
    const { conn } = connect({ watchdogMs: 60_000, backoffBaseMs: 60_000, backoffMaxMs: 60_000, graceMs: 120_000, random: () => 1 })
    conn.send(find)
    await vi.waitFor(() => expect(srv).toHaveLength(1))
    nth(srv, 0).send(matchFound(1))
    await new Promise((r) => setTimeout(r, 20))
    nth(srv, 0).drop() // the backoff timer would wait a minute
    await new Promise((r) => setTimeout(r, 20))
    expect(srv).toHaveLength(1)
    window.dispatchEvent(new Event('online'))
    await vi.waitFor(() => expect(srv[1]?.received[0]).toMatchObject({ type: 'resume' }))
  })

  it('endSession closes cleanly and never resumes', async () => {
    const srv = fakeServer()
    const { conn, storage, statuses } = connect()
    conn.send(find)
    await vi.waitFor(() => expect(srv).toHaveLength(1))
    nth(srv, 0).send(matchFound(1))
    await vi.waitFor(() => expect(conn.hasSession).toBe(true))
    conn.endSession()
    expect(conn.hasSession).toBe(false)
    expect(storage.getItem(RESUME_STORAGE_KEY)).toBeNull()
    expect(statuses.at(-1)).toBe('idle')
    await new Promise((r) => setTimeout(r, 100))
    expect(srv).toHaveLength(1)
  })

  it('forgets the round after the reveal, session.expired, or a skip', async () => {
    const srv = fakeServer()
    const { conn } = connect()
    conn.send(find)
    await vi.waitFor(() => expect(srv).toHaveLength(1))
    const c = nth(srv, 0)
    c.send(matchFound(1))
    await vi.waitFor(() => expect(conn.hasSession).toBe(true))
    c.send({ type: 'reveal_result', seq: 2, partner: 'ai', yourGuess: 'ai', correct: true, stats: { globalAccuracy: 0.5 } })
    await vi.waitFor(() => expect(conn.hasSession).toBe(false))

    conn.send(find)
    c.send(matchFound(3, 'tok_second_cccccccccc'))
    await vi.waitFor(() => expect(conn.hasSession).toBe(true))
    c.send({ type: 'error', seq: 4, code: 'session.expired' })
    await vi.waitFor(() => expect(conn.hasSession).toBe(false))

    conn.send(find)
    c.send(matchFound(5, 'tok_third_dddddddddddd'))
    await vi.waitFor(() => expect(conn.hasSession).toBe(true))
    conn.send({ type: 'leave_session' })
    expect(conn.hasSession).toBe(false)
  })

  it('refuses a match that crossed a cancel_search, and closes', async () => {
    const srv = fakeServer()
    const { conn, events, storage, statuses } = connect()
    conn.send(find)
    await vi.waitFor(() => expect(srv).toHaveLength(1))
    conn.send({ type: 'cancel_search' })
    nth(srv, 0).send(matchFound(1))
    await vi.waitFor(() => expect(statuses.at(-1)).toBe('idle'))
    expect(events).toEqual([])
    expect(conn.hasSession).toBe(false)
    expect(storage.getItem(RESUME_STORAGE_KEY)).toBeNull()
  })
})
