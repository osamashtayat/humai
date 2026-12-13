// The one place game phases change (plan §1.3). Pure: no React, no socket, no clock. Actions that depend on time carry
// the client's `now`; the reducer turns it into server time with the offset it keeps from `match_found` / `timer_sync`.
// Invalid transitions return the same state object, so callers can tell (useGame logs them in dev).
import type {
  ErrorCode,
  Guess,
  PartnerType,
  RoundEndReason,
  ServerEvent,
} from '../../shared/protocol/types'
import type { ConnectionStatus } from '../../shared/socket/gameConnection'

export type Phase = 'landing' | 'searching' | 'chatting' | 'voting' | 'revealed' | 'error'

/** Codes the client makes up itself, next to the server's ErrorCode. FE-06 gives each a screen. */
export type LocalErrorCode = 'connection.lost' | 'session.afk'
export type GameErrorCode = ErrorCode | LocalErrorCode

export type OwnMessageStatus = 'pending' | 'sent' | 'rejected'

export type ChatEntry =
  | {
      from: 'me'
      clientMsgId: string
      text: string
      status: OwnMessageStatus
      id?: string
      at?: number
      code?: ErrorCode
      /** Client clock when it was last sent, to spot one that never gets an ack. */
      sentAt?: number
    }
  | { from: 'partner'; id: string; text: string; at: number }

export interface Round {
  roundId: string
  endsAt: number
  earliestGuessAt: number
}

export interface Reveal {
  partner: PartnerType
  yourGuess: Guess | null
  correct: boolean | null
  globalAccuracy: number | null
}

export interface GameState {
  phase: Phase
  connection: ConnectionStatus
  /** serverTime ≈ Date.now() + clockOffsetMs */
  clockOffsetMs: number
  /** `serverNow` of the sync the offset came from; an older one (a replayed timer_sync) is ignored. */
  lastServerNow: number
  round: Round | null
  messages: ChatEntry[]
  partnerTyping: boolean
  partnerDeciding: boolean
  roundEnd: { reason: RoundEndReason; voteEndsAt: number } | null
  myGuess: Guess | null
  reveal: Reveal | null
  /** Client clock when the reveal arrived; the 60 s report window (D6) counts from it. */
  revealedAt: number | null
  reported: boolean
  /** Accepted message counts from before a reload (the texts aren't kept), for the early-guess rule. */
  carried: { mine: number; partner: number }
  /** Why the game is in the `error` phase. */
  error: { code: GameErrorCode; retryAfterSec?: number } | null
  /** A refusal that doesn't change the phase (e.g. `vote.too_early`), or why we're back on the landing page. */
  notice: { code: GameErrorCode } | null
}

export type GameAction =
  | { type: 'server'; event: ServerEvent; receivedAt: number }
  | { type: 'find' }
  | { type: 'cancel_search' }
  | { type: 'send_message'; clientMsgId: string; text: string; now?: number }
  | { type: 'retry_message'; clientMsgId: string; now: number }
  | { type: 'submit_guess'; guess: Guess }
  | { type: 'leave'; now: number }
  /** `now` (client clock) restarts the ack wait of pending messages, which the socket resends on (re)open. */
  | { type: 'connection'; status: ConnectionStatus; now?: number }
  | { type: 'connection_lost' }
  | { type: 'afk_ended' }
  | { type: 'dismiss' }

export const initialGameState: GameState = {
  phase: 'landing',
  connection: 'idle',
  clockOffsetMs: 0,
  lastServerNow: 0,
  round: null,
  messages: [],
  partnerTyping: false,
  partnerDeciding: false,
  roundEnd: null,
  myGuess: null,
  reveal: null,
  revealedAt: null,
  reported: false,
  carried: { mine: 0, partner: 0 },
  error: null,
  notice: null,
}

/** Codes that end whatever the player was doing. */
const fatalCodes: ReadonlySet<ErrorCode> = new Set(['server.busy', 'server.ai_capacity', 'session.expired', 'protocol.invalid'])
/** Codes that are fatal only while looking for a partner (they refuse `find_session`). */
const searchCodes: ReadonlySet<ErrorCode> = new Set(['rate.limited', 'age.not_confirmed'])

/** Accepted messages each side needs before an early guess (D11). */
export const MIN_MESSAGES_EACH = 2

const inRound = (phase: Phase) => phase === 'chatting' || phase === 'voting'

/** Back to a clean slate in `phase`, keeping only the connection status and clock. */
function fresh(state: GameState, phase: Phase, patch: Partial<GameState> = {}): GameState {
  const { connection, clockOffsetMs, lastServerNow } = state
  return { ...initialGameState, connection, clockOffsetMs, lastServerNow, phase, ...patch }
}

function updateOwn(state: GameState, clientMsgId: string, patch: Partial<Extract<ChatEntry, { from: 'me' }>>): GameState {
  let found = false
  const messages = state.messages.map((m) => {
    if (m.from !== 'me' || m.clientMsgId !== clientMsgId) return m
    found = true
    return { ...m, ...patch }
  })
  return found ? { ...state, messages } : state
}

function onServer(state: GameState, event: ServerEvent, receivedAt: number): GameState {
  switch (event.type) {
    case 'searching':
      return state.phase === 'searching' ? { ...state, notice: null } : state

    case 'match_found':
      if (state.phase !== 'searching') return state
      return fresh(state, 'chatting', {
        clockOffsetMs: event.serverNow - receivedAt,
        lastServerNow: event.serverNow,
        round: { roundId: event.roundId, endsAt: event.endsAt, earliestGuessAt: event.earliestGuessAt },
      })

    case 'chat_message':
      if (!inRound(state.phase)) return state
      if (state.messages.some((m) => m.from === 'partner' && m.id === event.id)) return state
      return {
        ...state,
        partnerTyping: false,
        messages: [...state.messages, { from: 'partner', id: event.id, text: event.text, at: event.at }],
      }

    case 'message_ack':
      if (!inRound(state.phase)) return state
      return updateOwn(state, event.clientMsgId, { status: 'sent', id: event.id, at: event.at })

    case 'message_rejected':
      if (!inRound(state.phase)) return state
      return updateOwn(state, event.clientMsgId, { status: 'rejected', code: event.code })

    case 'partner_typing':
      if (state.phase !== 'chatting') return state
      return { ...state, partnerTyping: event.state === 'start' }

    case 'timer_sync':
      if (!inRound(state.phase) || !state.round || event.serverNow < state.lastServerNow) return state
      return {
        ...state,
        clockOffsetMs: event.serverNow - receivedAt,
        lastServerNow: event.serverNow,
        round: { ...state.round, endsAt: event.endsAt },
      }

    case 'round_end':
      if (state.phase !== 'chatting') return state
      return {
        ...state,
        phase: 'voting',
        partnerTyping: false,
        roundEnd: { reason: event.reason, voteEndsAt: event.voteEndsAt },
      }

    case 'partner_deciding':
      if (state.phase !== 'chatting') return state
      return { ...state, partnerDeciding: true }

    case 'report_ack':
      if (!inRound(state.phase) && state.phase !== 'revealed') return state
      return { ...state, reported: true }

    case 'reveal_result':
      if (!inRound(state.phase)) return state
      return {
        ...state,
        phase: 'revealed',
        partnerTyping: false,
        revealedAt: receivedAt,
        reveal: {
          partner: event.partner,
          yourGuess: event.yourGuess,
          correct: event.correct,
          globalAccuracy: event.stats.globalAccuracy,
        },
      }

    case 'error': {
      const { code } = event
      const error = event.retryAfterSec === undefined ? { code } : { code, retryAfterSec: event.retryAfterSec }
      if (fatalCodes.has(code) || (searchCodes.has(code) && state.phase === 'searching')) {
        return fresh(state, 'error', { error })
      }
      return { ...state, notice: { code } }
    }
  }
}

export function gameReducer(state: GameState, action: GameAction): GameState {
  switch (action.type) {
    case 'server':
      return onServer(state, action.event, action.receivedAt)

    case 'find':
      if (state.phase !== 'landing' && state.phase !== 'revealed' && state.phase !== 'error') return state
      return fresh(state, 'searching')

    case 'cancel_search':
      return state.phase === 'searching' ? fresh(state, 'landing') : state

    case 'send_message':
      if (state.phase !== 'chatting') return state
      if (state.messages.some((m) => m.from === 'me' && m.clientMsgId === action.clientMsgId)) return state
      return {
        ...state,
        notice: null,
        messages: [
          ...state.messages,
          {
            from: 'me',
            clientMsgId: action.clientMsgId,
            text: action.text,
            status: 'pending',
            ...(action.now === undefined ? {} : { sentAt: action.now }),
          },
        ],
      }

    case 'retry_message': {
      if (state.phase !== 'chatting') return state
      const pending = state.messages.some((m) => m.from === 'me' && m.clientMsgId === action.clientMsgId && m.status === 'pending')
      return pending ? updateOwn(state, action.clientMsgId, { sentAt: action.now }) : state
    }

    case 'submit_guess':
      if (state.phase !== 'voting' || state.myGuess !== null) return state
      return { ...state, myGuess: action.guess }

    case 'leave':
      // Skip (D13): the round ends for us at once, with no reveal.
      if (!canLeave(state, action.now)) return state
      return fresh(state, 'landing')

    case 'connection': {
      if (state.connection === action.status) return state
      const { now } = action
      if (action.status !== 'open' || now === undefined || !state.messages.some((m) => m.from === 'me' && m.status === 'pending')) {
        return { ...state, connection: action.status }
      }
      const messages = state.messages.map((m) => (m.from === 'me' && m.status === 'pending' ? { ...m, sentAt: now } : m))
      return { ...state, connection: action.status, messages }
    }

    case 'connection_lost':
      // The socket couldn't come back within the resume grace. While searching there's nothing to lose: start over.
      if (state.phase === 'searching') return fresh(state, 'landing', { notice: { code: 'connection.lost' } })
      if (!inRound(state.phase)) return state
      return fresh(state, 'error', { error: { code: 'connection.lost' } })

    case 'afk_ended':
      return state.phase === 'chatting' ? fresh(state, 'landing', { notice: { code: 'session.afk' } }) : state

    case 'dismiss':
      if (state.phase === 'error') return fresh(state, 'landing')
      return state.notice ? { ...state, notice: null } : state
  }
}

// Selectors. `now` is the client clock (Date.now()).

export const serverNow = (state: GameState, now: number) => now + state.clockOffsetMs

/** Milliseconds left in the chat, never negative; 0 outside a round. */
export function chatRemainingMs(state: GameState, now: number): number {
  if (!state.round) return 0
  return Math.max(0, state.round.endsAt - serverNow(state, now))
}

/** Milliseconds left to vote, never negative; 0 outside the voting phase. */
export function voteRemainingMs(state: GameState, now: number): number {
  if (state.phase !== 'voting' || !state.roundEnd) return 0
  return Math.max(0, state.roundEnd.voteEndsAt - serverNow(state, now))
}

export function acceptedCounts(state: GameState): { mine: number; partner: number } {
  let { mine, partner } = state.carried
  for (const m of state.messages) {
    if (m.from === 'partner') partner++
    else if (m.status === 'sent') mine++
  }
  return { mine, partner }
}

/** Early guess (D2, D11): after `earliestGuessAt` and 2 accepted messages from each side. */
export function canRequestVote(state: GameState, now: number): boolean {
  if (state.phase !== 'chatting' || !state.round) return false
  const { mine, partner } = acceptedCounts(state)
  return serverNow(state, now) >= state.round.earliestGuessAt && mine >= MIN_MESSAGES_EACH && partner >= MIN_MESSAGES_EACH
}

/** An own message still waiting for its ack `timeoutMs` after it was (re)sent. */
export function isUndelivered(entry: ChatEntry, now: number, timeoutMs: number): boolean {
  return entry.from === 'me' && entry.status === 'pending' && entry.sentAt !== undefined && now - entry.sentAt >= timeoutMs
}

/** A report is accepted during the round and up to this long after the reveal (D6). */
export const REPORT_WINDOW_MS = 60_000

/** Whether the player can still report this round (D6). */
export function canReport(state: GameState, now: number): boolean {
  if (state.reported) return false
  if (state.phase === 'chatting' || state.phase === 'voting') return true
  return state.phase === 'revealed' && state.revealedAt !== null && now - state.revealedAt < REPORT_WINDOW_MS
}

/** Skip (D13): after `earliestGuessAt` (45 s), no message-count gate. */
export function canLeave(state: GameState, now: number): boolean {
  return state.phase === 'chatting' && !!state.round && serverNow(state, now) >= state.round.earliestGuessAt
}
