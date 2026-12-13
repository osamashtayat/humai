import { describe, expect, it } from 'vitest'
import type { ServerEvent } from '../../shared/protocol/types'
import {
  type GameAction,
  type GameState,
  type Phase,
  canLeave,
  canRequestVote,
  chatRemainingMs,
  gameReducer,
  initialGameState,
  isUndelivered,
  canReport,
  REPORT_WINDOW_MS,
  voteRemainingMs,
} from './gameReducer'

const T0 = 1_800_000_000_000 // server time at match_found
const SKEW = 5_000 // client clock is 5 s behind the server
const round = { roundId: 'round1', endsAt: T0 + 120_000, earliestGuessAt: T0 + 45_000 }

const server = (event: ServerEvent, receivedAt = T0 - SKEW): GameAction => ({ type: 'server', event, receivedAt })
const run = (state: GameState, ...actions: GameAction[]) => actions.reduce(gameReducer, state)

const matchFound: ServerEvent = {
  type: 'match_found',
  seq: 2,
  roundId: 'round1',
  serverNow: T0,
  endsAt: round.endsAt,
  earliestGuessAt: round.earliestGuessAt,
  resumeToken: 'tok_abcdefghijklmnop',
}

const states: Record<Phase, GameState> = {
  landing: initialGameState,
  searching: run(initialGameState, { type: 'find' }),
  chatting: run(initialGameState, { type: 'find' }, server(matchFound)),
  voting: run(
    initialGameState,
    { type: 'find' },
    server(matchFound),
    server({ type: 'round_end', seq: 3, reason: 'timeout', voteEndsAt: T0 + 140_000 }),
  ),
  revealed: run(
    initialGameState,
    { type: 'find' },
    server(matchFound),
    server({ type: 'round_end', seq: 3, reason: 'timeout', voteEndsAt: T0 + 140_000 }),
    server({ type: 'reveal_result', seq: 4, partner: 'ai', yourGuess: 'human', correct: false, stats: { globalAccuracy: 0.6 } }),
  ),
  error: run(initialGameState, { type: 'find' }, server({ type: 'error', seq: 1, code: 'server.busy', retryAfterSec: 10 })),
}
const phases = Object.keys(states) as Phase[]

/** For every server event: the phases it applies in and the phase it leads to. Elsewhere it's ignored. */
const serverTable: { event: ServerEvent; from: Phase[]; to?: Phase; check?: (s: GameState) => void }[] = [
  { event: { type: 'searching', seq: 1 }, from: ['searching'], to: 'searching' },
  {
    event: matchFound,
    from: ['searching'],
    to: 'chatting',
    check: (s) => {
      expect(s.round).toEqual(round)
      expect(s.clockOffsetMs).toBe(SKEW)
    },
  },
  {
    event: { type: 'chat_message', seq: 5, id: 'p1', from: 'partner', text: 'hey', at: T0 + 1 },
    from: ['chatting', 'voting'],
    check: (s) => expect(s.messages.at(-1)).toEqual({ from: 'partner', id: 'p1', text: 'hey', at: T0 + 1 }),
  },
  { event: { type: 'partner_typing', seq: 5, state: 'start' }, from: ['chatting'], check: (s) => expect(s.partnerTyping).toBe(true) },
  {
    event: { type: 'timer_sync', seq: 5, serverNow: T0 + 30_000, endsAt: T0 + 119_000 },
    from: ['chatting', 'voting'],
    check: (s) => expect(s.round?.endsAt).toBe(T0 + 119_000),
  },
  {
    event: { type: 'round_end', seq: 5, reason: 'early_guess', voteEndsAt: T0 + 70_000 },
    from: ['chatting'],
    to: 'voting',
    check: (s) => expect(s.roundEnd).toEqual({ reason: 'early_guess', voteEndsAt: T0 + 70_000 }),
  },
  { event: { type: 'partner_deciding', seq: 5 }, from: ['chatting'], check: (s) => expect(s.partnerDeciding).toBe(true) },
  { event: { type: 'report_ack', seq: 5 }, from: ['chatting', 'voting', 'revealed'], check: (s) => expect(s.reported).toBe(true) },
  {
    event: { type: 'reveal_result', seq: 5, partner: 'human', yourGuess: null, correct: null, stats: { globalAccuracy: null } },
    from: ['chatting', 'voting'],
    to: 'revealed',
    check: (s) => expect(s.reveal).toEqual({ partner: 'human', yourGuess: null, correct: null, globalAccuracy: null }),
  },
]

describe('gameReducer: server events per phase', () => {
  for (const { event, from, to, check } of serverTable) {
    for (const phase of phases) {
      const applies = from.includes(phase)
      it(`${event.type} in ${phase} is ${applies ? 'applied' : 'ignored'}`, () => {
        const before = states[phase]
        const after = gameReducer(before, server(event))
        if (!applies) {
          expect(after).toBe(before)
          return
        }
        expect(after.phase).toBe(to ?? phase)
        check?.(after)
      })
    }
  }
})

describe('gameReducer: own messages', () => {
  const sent = run(states.chatting, { type: 'send_message', clientMsgId: 'c1', text: 'hi' })

  it('adds a pending bubble once per clientMsgId', () => {
    expect(sent.messages).toEqual([{ from: 'me', clientMsgId: 'c1', text: 'hi', status: 'pending' }])
    expect(gameReducer(sent, { type: 'send_message', clientMsgId: 'c1', text: 'hi' })).toBe(sent)
  })

  it('marks it sent on message_ack', () => {
    const s = gameReducer(sent, server({ type: 'message_ack', seq: 3, clientMsgId: 'c1', id: 'm1', at: T0 + 2 }))
    expect(s.messages[0]).toMatchObject({ status: 'sent', id: 'm1', at: T0 + 2 })
  })

  it('marks it rejected with the code, keeping the text', () => {
    const s = gameReducer(sent, server({ type: 'message_rejected', seq: 3, clientMsgId: 'c1', code: 'chat.blocked_content' }))
    expect(s.messages[0]).toMatchObject({ status: 'rejected', code: 'chat.blocked_content', text: 'hi' })
  })

  it('ignores acks for unknown ids and messages outside the chat', () => {
    expect(gameReducer(sent, server({ type: 'message_ack', seq: 3, clientMsgId: 'nope', id: 'm1', at: 1 }))).toBe(sent)
    for (const phase of ['landing', 'searching', 'voting', 'revealed', 'error'] as const) {
      expect(gameReducer(states[phase], { type: 'send_message', clientMsgId: 'c2', text: 'x' })).toBe(states[phase])
    }
  })

  it('does not duplicate a replayed partner message', () => {
    const msg = server({ type: 'chat_message', seq: 3, id: 'p1', from: 'partner', text: 'yo', at: T0 })
    const once = gameReducer(states.chatting, msg)
    expect(gameReducer(once, msg)).toBe(once)
  })
})

describe('gameReducer: errors', () => {
  it.each(['server.busy', 'server.ai_capacity', 'session.expired', 'protocol.invalid'] as const)(
    '%s ends the game in any phase',
    (code) => {
      for (const phase of phases) {
        const s = gameReducer(states[phase], server({ type: 'error', seq: 9, code, retryAfterSec: 5 }))
        expect(s.phase).toBe('error')
        expect(s.error).toEqual({ code, retryAfterSec: 5 })
        expect(s.round).toBeNull()
      }
    },
  )

  it.each(['rate.limited', 'age.not_confirmed'] as const)('%s is fatal only while searching', (code) => {
    expect(gameReducer(states.searching, server({ type: 'error', seq: 2, code })).phase).toBe('error')
    const chatting = gameReducer(states.chatting, server({ type: 'error', seq: 9, code }))
    expect(chatting.phase).toBe('chatting')
    expect(chatting.notice).toEqual({ code })
  })

  it.each(['vote.too_early', 'vote.already_cast', 'leave.too_early', 'report.window_closed', 'chat.too_fast'] as const)(
    '%s is a notice that keeps the phase',
    (code) => {
      const s = gameReducer(states.chatting, server({ type: 'error', seq: 9, code }))
      expect(s.phase).toBe('chatting')
      expect(s.notice).toEqual({ code })
      expect(gameReducer(s, { type: 'dismiss' }).notice).toBeNull()
    },
  )

  it('dismiss leaves the error phase for the landing page', () => {
    const s = gameReducer(states.error, { type: 'dismiss' })
    expect(s.phase).toBe('landing')
    expect(s.error).toBeNull()
  })
})

describe('gameReducer: local actions', () => {
  it('find works from landing, revealed and error only', () => {
    for (const phase of phases) {
      const after = gameReducer(states[phase], { type: 'find' })
      if (phase === 'landing' || phase === 'revealed' || phase === 'error') {
        expect(after.phase).toBe('searching')
        expect(after.reveal).toBeNull()
      } else {
        expect(after).toBe(states[phase])
      }
    }
  })

  it('cancel_search goes back to landing only from searching', () => {
    expect(gameReducer(states.searching, { type: 'cancel_search' }).phase).toBe('landing')
    expect(gameReducer(states.chatting, { type: 'cancel_search' })).toBe(states.chatting)
  })

  it('submit_guess records one guess while voting', () => {
    const s = gameReducer(states.voting, { type: 'submit_guess', guess: 'ai' })
    expect(s.myGuess).toBe('ai')
    expect(gameReducer(s, { type: 'submit_guess', guess: 'human' })).toBe(s)
    expect(gameReducer(states.chatting, { type: 'submit_guess', guess: 'ai' })).toBe(states.chatting)
  })

  it('leave (skip) is allowed after 45 s of server time and ends the round with no reveal', () => {
    const at44 = T0 + 44_000 - SKEW
    const at45 = T0 + 45_000 - SKEW
    expect(gameReducer(states.chatting, { type: 'leave', now: at44 })).toBe(states.chatting)
    const s = gameReducer(states.chatting, { type: 'leave', now: at45 })
    expect(s.phase).toBe('landing')
    expect(s.reveal).toBeNull()
  })

  it('afk_ended returns to landing with a notice, only from the chat', () => {
    const s = gameReducer(states.chatting, { type: 'afk_ended' })
    expect(s.phase).toBe('landing')
    expect(s.notice).toEqual({ code: 'session.afk' })
    expect(gameReducer(states.voting, { type: 'afk_ended' })).toBe(states.voting)
  })

  it('connection_lost: back to landing while searching, error in a round, ignored otherwise', () => {
    expect(gameReducer(states.searching, { type: 'connection_lost' })).toMatchObject({
      phase: 'landing',
      notice: { code: 'connection.lost' },
    })
    expect(gameReducer(states.chatting, { type: 'connection_lost' })).toMatchObject({
      phase: 'error',
      error: { code: 'connection.lost' },
    })
    expect(gameReducer(states.voting, { type: 'connection_lost' }).phase).toBe('error')
    expect(gameReducer(states.revealed, { type: 'connection_lost' })).toBe(states.revealed)
  })

  it('connection status is tracked without changing the phase', () => {
    const s = gameReducer(states.chatting, { type: 'connection', status: 'reconnecting' })
    expect(s).toMatchObject({ phase: 'chatting', connection: 'reconnecting' })
    expect(gameReducer(s, { type: 'connection', status: 'reconnecting' })).toBe(s)
  })
})

it('ignores a timer_sync older than the last one (a replay after resume)', () => {
  const synced = gameReducer(states.chatting, server({ type: 'timer_sync', seq: 9, serverNow: T0 + 60_000, endsAt: T0 + 120_500 }, T0 + 60_000 - SKEW))
  const replayed = server({ type: 'timer_sync', seq: 10, serverNow: T0 + 30_000, endsAt: T0 + 120_000 }, T0 + 61_000 - SKEW)
  expect(gameReducer(synced, replayed)).toBe(synced)
})

describe('selectors', () => {
  const withMessages = (mine: number, partner: number) => {
    let s = states.chatting
    for (let i = 0; i < mine; i++) {
      s = run(
        s,
        { type: 'send_message', clientMsgId: `c${i}`, text: 'x' },
        server({ type: 'message_ack', seq: 10 + i, clientMsgId: `c${i}`, id: `m${i}`, at: T0 }),
      )
    }
    for (let i = 0; i < partner; i++) {
      s = gameReducer(s, server({ type: 'chat_message', seq: 20 + i, id: `p${i}`, from: 'partner', text: 'y', at: T0 }))
    }
    return s
  }
  const at = (serverMs: number) => serverMs - SKEW

  it('countdowns use the server clock', () => {
    expect(chatRemainingMs(states.chatting, at(T0 + 100_000))).toBe(20_000)
    expect(chatRemainingMs(states.chatting, at(T0 + 130_000))).toBe(0)
    expect(voteRemainingMs(states.voting, at(T0 + 130_000))).toBe(10_000)
    expect(voteRemainingMs(states.chatting, at(T0))).toBe(0)
  })

  it('early guess needs 45 s and 2 accepted messages each (D11)', () => {
    expect(canRequestVote(withMessages(2, 2), at(T0 + 44_999))).toBe(false)
    expect(canRequestVote(withMessages(1, 2), at(T0 + 50_000))).toBe(false)
    expect(canRequestVote(withMessages(2, 1), at(T0 + 50_000))).toBe(false)
    expect(canRequestVote(withMessages(2, 2), at(T0 + 45_000))).toBe(true)
    const rejected = run(
      withMessages(1, 2),
      { type: 'send_message', clientMsgId: 'r', text: 'x' },
      server({ type: 'message_rejected', seq: 40, clientMsgId: 'r', code: 'chat.blocked_content' }),
    )
    expect(canRequestVote(rejected, at(T0 + 50_000))).toBe(false)
  })

  it('counts carried over a reload toward the early guess', () => {
    const restored = { ...states.chatting, carried: { mine: 2, partner: 2 } }
    expect(canRequestVote(restored, at(T0 + 50_000))).toBe(true)
  })

  it('skip needs 45 s and no messages (D13)', () => {
    expect(canLeave(states.chatting, at(T0 + 44_999))).toBe(false)
    expect(canLeave(states.chatting, at(T0 + 45_000))).toBe(true)
    expect(canLeave(states.voting, at(T0 + 60_000))).toBe(false)
  })
})

it('handles every server event type in the schema', () => {
  // A compile-time and run-time guard: adding an event to the schema without a row here fails.
  const handled: Record<ServerEvent['type'], true> = {
    searching: true,
    match_found: true,
    chat_message: true,
    message_ack: true,
    message_rejected: true,
    partner_typing: true,
    timer_sync: true,
    round_end: true,
    partner_deciding: true,
    report_ack: true,
    reveal_result: true,
    error: true,
  }
  const tested = new Set([...serverTable.map((r) => r.event.type), 'message_ack', 'message_rejected', 'error'])
  expect([...tested].sort()).toEqual(Object.keys(handled).sort())
})

describe('undelivered messages', () => {
  const sent = run(states.chatting, { type: 'send_message', clientMsgId: 'c1', text: 'hi', now: 1_000 })

  it('stamps the client send time and flags a pending message once the ack is overdue', () => {
    const [entry] = sent.messages
    expect(entry).toMatchObject({ from: 'me', status: 'pending', sentAt: 1_000 })
    if (!entry) throw new Error('no entry')
    expect(isUndelivered(entry, 10_999, 10_000)).toBe(false)
    expect(isUndelivered(entry, 11_000, 10_000)).toBe(true)
  })

  it('restarts the wait on a retry, and only for a pending message in the chat', () => {
    const retried = run(sent, { type: 'retry_message', clientMsgId: 'c1', now: 20_000 })
    expect(retried.messages[0]).toMatchObject({ sentAt: 20_000 })
    const acked = run(sent, server({ type: 'message_ack', seq: 3, clientMsgId: 'c1', id: 'm1', at: T0 + 1 }))
    expect(gameReducer(acked, { type: 'retry_message', clientMsgId: 'c1', now: 20_000 })).toBe(acked)
    expect(gameReducer(sent, { type: 'retry_message', clientMsgId: 'nope', now: 20_000 })).toBe(sent)
    const acked2 = acked.messages[0]
    if (!acked2) throw new Error('no entry')
    expect(isUndelivered(acked2, 99_999, 10_000)).toBe(false)
  })

  it('restarts the wait when the socket comes back, since it resends pending messages then', () => {
    const down = run(sent, { type: 'connection', status: 'reconnecting', now: 5_000 })
    expect(down.messages[0]).toMatchObject({ sentAt: 1_000 })
    const up = run(down, { type: 'connection', status: 'open', now: 30_000 })
    expect(up.messages[0]).toMatchObject({ sentAt: 30_000 })
  })
})

describe('canReport (D6)', () => {
  it('is open during the round and for 60 s after the reveal arrived, and closes once reported', () => {
    expect(canReport(states.chatting, 0)).toBe(true)
    expect(canReport(states.voting, 0)).toBe(true)
    const at = states.revealed.revealedAt ?? 0
    expect(at).toBe(T0 - SKEW)
    expect(canReport(states.revealed, at + REPORT_WINDOW_MS - 1)).toBe(true)
    expect(canReport(states.revealed, at + REPORT_WINDOW_MS)).toBe(false)
    expect(canReport(states.landing, 0)).toBe(false)
    expect(canReport(run(states.revealed, server({ type: 'report_ack', seq: 9 })), at)).toBe(false)
  })
})
