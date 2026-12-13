import { useCallback, useEffect, useMemo, useReducer } from 'react'
import type { Guess, ReportReason, TypingState } from '../../shared/protocol/types'
import { readSavedResume } from '../../shared/socket/gameConnection'
import { type GameSocketOptions, useGameSocket } from '../../shared/socket/useGameSocket'
import {
  type GameAction,
  type GameState,
  acceptedCounts,
  canLeave,
  canRequestVote,
  gameReducer,
  initialGameState,
} from './gameReducer'
import { type TextProblem, checkText } from './limits'

/** A tab hidden this long during the chat ends the session (D13). */
export const HIDDEN_TAB_LIMIT_MS = 30_000

export const ROUND_STORAGE_KEY = 'humai.round'

export interface UseGameOptions {
  socket?: GameSocketOptions
  hiddenTabLimitMs?: number
  storage?: Pick<Storage, 'getItem' | 'setItem' | 'removeItem'> | null
  newId?: () => string
  now?: () => number
}

export interface GameActions {
  /** Join the queue. Refused (false) unless the player confirmed they're 18+ (D7) or a round is in progress. */
  find: (ageConfirmed: boolean) => boolean
  cancelSearch: () => void
  /** Returns why the text can't be sent, or null once it's on its way. */
  sendMessage: (text: string) => TextProblem | null
  /** Send a pending message again with its clientMsgId; the server acks a repeat without delivering it twice. */
  retryMessage: (clientMsgId: string) => boolean
  setTyping: (state: TypingState) => void
  requestVote: () => boolean
  leave: () => boolean
  guess: (guess: Guess) => void
  /** False when it couldn't go out now (socket down). */
  report: (reason: ReportReason) => boolean
  dismiss: () => void
}

type RoundSnapshot = Pick<
  GameState,
  'phase' | 'clockOffsetMs' | 'lastServerNow' | 'round' | 'roundEnd' | 'partnerDeciding' | 'myGuess' | 'carried'
>

function sessionStorageOrNull() {
  try {
    return globalThis.sessionStorage ?? null
  } catch {
    return null
  }
}

/**
 * After a reload mid-round, start from the saved round (timing and phase, no message text) so the resumed events have
 * a round to land in. Only used when the socket also has a resume token.
 */
function restore(storage: UseGameOptions['storage']): GameState {
  try {
    if (!readSavedResume(storage)) return initialGameState
    const raw = storage?.getItem(ROUND_STORAGE_KEY)
    if (!raw) return initialGameState
    const snap = JSON.parse(raw) as RoundSnapshot
    if ((snap.phase !== 'chatting' && snap.phase !== 'voting') || !snap.round) return initialGameState
    return { ...initialGameState, ...snap }
  } catch {
    return initialGameState
  }
}

function devReducer(state: GameState, action: GameAction): GameState {
  const next = gameReducer(state, action)
  if (import.meta.env.DEV && next === state && action.type !== 'connection' && import.meta.env.MODE !== 'test') {
    console.debug('[game] ignored', action.type === 'server' ? action.event.type : action.type, 'in', state.phase)
  }
  return next
}

/** The game: reducer state plus the socket, and the intents the UI can call. */
export function useGame(options: UseGameOptions = {}): { state: GameState; actions: GameActions } {
  const storage = options.storage === undefined ? sessionStorageOrNull() : options.storage
  const now = options.now ?? Date.now
  const newId = options.newId ?? (() => crypto.randomUUID())
  const hiddenLimit = options.hiddenTabLimitMs ?? HIDDEN_TAB_LIMIT_MS

  const [state, dispatch] = useReducer(devReducer, storage, restore)

  const socket = useGameSocket(
    {
      onEvent: (event) => dispatch({ type: 'server', event, receivedAt: now() }),
      onStatus: (status) => dispatch({ type: 'connection', status, now: now() }),
      onLost: () => dispatch({ type: 'connection_lost' }),
    },
    { storage, ...options.socket },
  )

  // Keep the round's timing in sessionStorage so a reload can resume it. Never the message text.
  const { phase, clockOffsetMs, lastServerNow, round, roundEnd, partnerDeciding, myGuess } = state
  // Counts only (no text), so the early-guess rule (D11) still holds after a reload.
  const { mine, partner } = acceptedCounts(state)
  useEffect(() => {
    try {
      if ((phase === 'chatting' || phase === 'voting') && round) {
        const carried = { mine, partner }
        const snap: RoundSnapshot = { phase, clockOffsetMs, lastServerNow, round, roundEnd, partnerDeciding, myGuess, carried }
        storage?.setItem(ROUND_STORAGE_KEY, JSON.stringify(snap))
      } else {
        storage?.removeItem(ROUND_STORAGE_KEY)
      }
    } catch {
      // Storage blocked: a reload won't resume.
    }
  }, [storage, phase, clockOffsetMs, lastServerNow, round, roundEnd, partnerDeciding, myGuess, mine, partner])

  // A tab hidden for 30 s during the chat ends the session cleanly; the partner just sees partner_left (D13).
  useEffect(() => {
    if (phase !== 'chatting') return
    let timer: ReturnType<typeof setTimeout> | null = null
    const stop = () => {
      if (timer !== null) clearTimeout(timer)
      timer = null
    }
    const check = () => {
      if (document.hidden && timer === null) {
        timer = setTimeout(() => {
          socket.endSession()
          dispatch({ type: 'afk_ended' })
        }, hiddenLimit)
      } else if (!document.hidden) {
        stop()
      }
    }
    check()
    document.addEventListener('visibilitychange', check)
    return () => {
      document.removeEventListener('visibilitychange', check)
      stop()
    }
  }, [phase, socket, hiddenLimit])

  const { phase: currentPhase } = state
  const find = useCallback(
    (ageConfirmed: boolean) => {
      if (!ageConfirmed) return false
      // Only where the reducer accepts it: a find mid-round would make the socket drop the round.
      if (currentPhase !== 'landing' && currentPhase !== 'revealed' && currentPhase !== 'error') return false
      dispatch({ type: 'find' })
      socket.send({ type: 'find_session', ageConfirmed: true })
      return true
    },
    [socket, currentPhase],
  )

  const actions = useMemo<GameActions>(
    () => ({
      find,
      cancelSearch: () => {
        socket.send({ type: 'cancel_search' })
        dispatch({ type: 'cancel_search' })
      },
      sendMessage: (text) => {
        if (state.phase !== 'chatting') return 'empty'
        const clientMsgId = newId()
        const problem = checkText(text, clientMsgId)
        if (problem) return problem
        const normalized = text.normalize('NFC')
        dispatch({ type: 'send_message', clientMsgId, text: normalized, now: now() })
        socket.send({ type: 'chat_message', clientMsgId, text: normalized })
        return null
      },
      retryMessage: (clientMsgId) => {
        if (state.phase !== 'chatting') return false
        const m = state.messages.find((e) => e.from === 'me' && e.clientMsgId === clientMsgId)
        if (!m || m.from !== 'me' || m.status !== 'pending') return false
        if (!socket.send({ type: 'chat_message', clientMsgId, text: m.text })) return false
        dispatch({ type: 'retry_message', clientMsgId, now: now() })
        return true
      },
      setTyping: (typing) => {
        if (state.phase === 'chatting') socket.send({ type: 'typing', state: typing })
      },
      requestVote: () => (canRequestVote(state, now()) ? socket.send({ type: 'request_vote' }) : false),
      leave: () => {
        if (!canLeave(state, now())) return false
        socket.send({ type: 'leave_session' })
        dispatch({ type: 'leave', now: now() })
        return true
      },
      guess: (guess) => {
        if (state.phase !== 'voting' || state.myGuess !== null) return
        dispatch({ type: 'submit_guess', guess })
        socket.send({ type: 'submit_guess', guess })
      },
      report: (reason) => socket.send({ type: 'report', reason }),
      dismiss: () => dispatch({ type: 'dismiss' }),
    }),
    // newId and now are only read when an action runs; tests pass stable functions.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [find, socket, state],
  )

  return { state, actions }
}
