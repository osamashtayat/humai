// A scripted game server for dev and tests (MSW WebSocket API). It follows docs/protocol.md closely enough to drive
// every phase: queue, match, chat with acks, typing, early vote, skip, vote window, reveal, report, resume.
// Pick a partner in dev with `?mock=<scenario>` (remembered in localStorage).
import { type WebSocketHandlerConnection, ws } from 'msw'
import type { ClientEvent, PartnerType, ServerEvent } from '../shared/protocol/types'

export const scenarios = ['human', 'bot', 'partner_leaves', 'partner_decides', 'busy', 'rejects'] as const
export type Scenario = (typeof scenarios)[number]

export const scenarioInfo: Record<Scenario, string> = {
  human: 'a chatty "human" who opens and answers everything',
  bot: 'a quick, terse "bot"',
  partner_leaves: 'the partner leaves after two exchanges',
  partner_decides: 'the partner decides early after your second message',
  busy: 'the server is busy (find_session → server.busy)',
  rejects: 'every second message is rejected (chat.blocked_content)',
}

export interface MockTiming {
  matchDelayMs: number
  roundMs: number
  earliestGuessMs: number
  voteMs: number
  replyDelayMs: number
}

export const realTiming: MockTiming = {
  matchDelayMs: 2_500,
  roundMs: 120_000,
  earliestGuessMs: 45_000,
  voteMs: 20_000,
  replyDelayMs: 1_500,
}

const lines: Record<'human' | 'bot', string[]> = {
  human: ['haha yeah', 'wait really?', 'same tbh', 'where are you from', 'ok that’s fair', 'lol no way'],
  bot: ['yeah', 'lol', 'idk', 'true', 'maybe'],
}

/** Round state shared across connections, so a resume (or a page reload) finds its round again. */
interface MockRound {
  token: string
  seq: number
  endsAt: number
  earliestGuessAt: number
  voteEndsAt: number | null
  guessed: boolean
  playerMessages: number
  partnerMessages: number
  partnerVoted: boolean
  over: boolean
  acked: Map<string, ServerEvent & { type: 'message_ack' | 'message_rejected' }>
  timers: Set<ReturnType<typeof setTimeout>>
  send: (event: DistributiveOmit<ServerEvent, 'seq'>) => void
}

type DistributiveOmit<T, K extends PropertyKey> = T extends unknown ? Omit<T, K> : never

const rounds = new Map<string, MockRound>()
let nextId = 1
const id = (prefix: string) => `${prefix}${nextId++}`

export function gameHandler(scenario: Scenario = 'human', timing: MockTiming = realTiming) {
  const link = ws.link(/\/ws$/)
  const partnerKind: PartnerType = scenario === 'bot' ? 'ai' : 'human'
  const voice = scenario === 'bot' ? lines.bot : lines.human

  return link.addEventListener('connection', ({ client }: WebSocketHandlerConnection) => {
    let seq = 0
    let round: MockRound | null = null
    let searchTimer: ReturnType<typeof setTimeout> | null = null

    const raw = (event: DistributiveOmit<ServerEvent, 'seq'>) => {
      if (round) round.seq++
      else seq++
      client.send(JSON.stringify({ ...event, seq: round ? round.seq : seq }))
    }

    // Timers outlive a socket (resume), so round events go out through the round's current connection.
    const emit = (event: DistributiveOmit<ServerEvent, 'seq'>) => (round ? round.send(event) : raw(event))

    const later = (ms: number, fn: () => void) => {
      if (!round) return
      const r = round
      const t = setTimeout(() => {
        r.timers.delete(t)
        if (!r.over) fn()
      }, ms)
      r.timers.add(t)
    }

    const endChat = (reason: 'timeout' | 'early_guess' | 'partner_left') => {
      if (!round || round.voteEndsAt !== null) return
      round.voteEndsAt = Date.now() + timing.voteMs
      emit({ type: 'round_end', reason, voteEndsAt: round.voteEndsAt })
      later(timing.voteMs, () => reveal(null))
    }

    const reveal = (guess: 'human' | 'ai' | null) => {
      if (!round) return
      emit({
        type: 'reveal_result',
        partner: partnerKind,
        yourGuess: guess,
        correct: guess === null ? null : guess === partnerKind,
        stats: { globalAccuracy: 0.61 },
      })
      finish()
    }

    const finish = () => {
      if (!round) return
      round.over = true
      for (const t of round.timers) clearTimeout(t)
      rounds.delete(round.token)
      seq = round.seq
      round = null
    }

    const partnerSays = (text: string, typingMs = timing.replyDelayMs) => {
      later(typingMs / 3, () => {
        emit({ type: 'partner_typing', state: 'start' })
        later((typingMs * 2) / 3, () => {
          if (!round) return
          round.partnerMessages++
          emit({ type: 'chat_message', id: id('p'), from: 'partner', text, at: Date.now() })
        })
      })
    }

    const startRound = () => {
      const now = Date.now()
      round = {
        token: `tok_${id('r')}_mock_resume_token`,
        seq,
        endsAt: now + timing.roundMs,
        earliestGuessAt: now + timing.earliestGuessMs,
        voteEndsAt: null,
        guessed: false,
        playerMessages: 0,
        partnerMessages: 0,
        partnerVoted: false,
        over: false,
        acked: new Map(),
        timers: new Set(),
        send: raw,
      }
      rounds.set(round.token, round)
      raw({
        type: 'match_found',
        roundId: id('round'),
        serverNow: now,
        endsAt: round.endsAt,
        earliestGuessAt: round.earliestGuessAt,
        resumeToken: round.token,
      })
      later(timing.roundMs, () => endChat('timeout'))
      if (scenario !== 'bot') partnerSays('hey', timing.replyDelayMs)
    }

    const onChat = (event: Extract<ClientEvent, { type: 'chat_message' }>) => {
      if (!round || round.voteEndsAt !== null) return
      const repeat = round.acked.get(event.clientMsgId)
      if (repeat) {
        // A retry: answer the same way, deliver nothing new.
        raw({ ...repeat })
        return
      }
      const attempt = round.acked.size + 1
      if (scenario === 'rejects' && attempt % 2 === 0) {
        const rejected = { type: 'message_rejected', clientMsgId: event.clientMsgId, code: 'chat.blocked_content' } as const
        round.acked.set(event.clientMsgId, { ...rejected, seq: 0 })
        raw(rejected)
        return
      }
      const ack = { type: 'message_ack', clientMsgId: event.clientMsgId, id: id('m'), at: Date.now() } as const
      round.acked.set(event.clientMsgId, { ...ack, seq: 0 })
      round.playerMessages++
      raw(ack)

      const n = round.playerMessages
      if (scenario === 'partner_leaves' && n >= 2) {
        partnerSays('gtg sorry')
        later(timing.replyDelayMs * 2, () => endChat('partner_left'))
        return
      }
      if (scenario === 'partner_decides' && n === 2 && !round.partnerVoted) {
        round.partnerVoted = true
        later(timing.replyDelayMs / 2, () => emit({ type: 'partner_deciding' }))
        return
      }
      if (round.partnerVoted) return
      partnerSays(voice[(n - 1) % voice.length] ?? 'ok', scenario === 'bot' ? timing.replyDelayMs / 3 : timing.replyDelayMs)
    }

    client.addEventListener('message', (frame) => {
      let event: ClientEvent
      try {
        event = JSON.parse(String(frame.data)) as ClientEvent
      } catch {
        raw({ type: 'error', code: 'protocol.invalid' })
        return
      }
      switch (event.type) {
        case 'find_session':
          if (scenario === 'busy') {
            raw({ type: 'error', code: 'server.busy', retryAfterSec: 10 })
            return
          }
          raw({ type: 'searching' })
          searchTimer = setTimeout(startRound, timing.matchDelayMs)
          return
        case 'cancel_search':
          if (searchTimer !== null) clearTimeout(searchTimer)
          searchTimer = null
          return
        case 'chat_message':
          onChat(event)
          return
        case 'typing':
          return
        case 'request_vote':
          if (!round) return
          if (Date.now() < round.earliestGuessAt || round.playerMessages < 2 || round.partnerMessages < 2) {
            raw({ type: 'error', code: 'vote.too_early' })
            return
          }
          endChat('early_guess')
          return
        case 'leave_session':
          if (!round) return
          if (Date.now() < round.earliestGuessAt) {
            raw({ type: 'error', code: 'leave.too_early' })
            return
          }
          finish()
          return
        case 'submit_guess':
          if (!round || round.voteEndsAt === null) return
          if (round.guessed) {
            raw({ type: 'error', code: 'vote.already_cast' })
            return
          }
          round.guessed = true
          reveal(event.guess)
          return
        case 'report':
          raw({ type: 'report_ack' })
          return
        case 'resume': {
          const found = rounds.get(event.token)
          if (!found) {
            raw({ type: 'error', code: 'session.expired' })
            return
          }
          round = found
          round.send = raw
          // The mock keeps no replay ring: it only resyncs the clock.
          raw({ type: 'timer_sync', serverNow: Date.now(), endsAt: round.endsAt })
          return
        }
      }
    })

    client.addEventListener('close', () => {
      if (searchTimer !== null) clearTimeout(searchTimer)
      // A round survives the socket (resume grace); the mock simply leaves it running.
    })
  })
}

/** The scenario chosen in dev: `?mock=<name>` (remembered), else the last one, else `human`. */
export function scenarioFromLocation(): Scenario {
  const isScenario = (v: string | null): v is Scenario => v !== null && (scenarios as readonly string[]).includes(v)
  const fromQuery = new URLSearchParams(location.search).get('mock')
  if (isScenario(fromQuery)) {
    localStorage.setItem('humai.mock', fromQuery)
    return fromQuery
  }
  const saved = localStorage.getItem('humai.mock')
  return isScenario(saved) ? saved : 'human'
}
