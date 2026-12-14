import { act, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ServerEvent } from '../../shared/protocol/types'
import { server as mockServer } from '../../mocks/node'
import { statsHandler } from '../../mocks/stats'
import { type GameAction, type GameState, REPORT_WINDOW_MS, gameReducer, initialGameState } from '../game/gameReducer'
import type { GameActions } from '../game/useGame'
import { statsStore } from '../stats/useStats'
import { RevealScreen } from './RevealScreen'

const T0 = 1_800_000_000_000
const ev = (event: ServerEvent): GameAction => ({ type: 'server', event, receivedAt: T0 })

function revealed(partner: 'human' | 'ai', yourGuess: 'human' | 'ai' | null, globalAccuracy: number | null = 0.61): GameState {
  return [
    { type: 'find' } as const,
    ev({
      type: 'match_found',
      seq: 1,
      roundId: 'r1',
      serverNow: T0,
      endsAt: T0 + 120_000,
      earliestGuessAt: T0 + 45_000,
      resumeToken: 'tok_abcdefghijklmnop',
    }),
    ev({ type: 'round_end', seq: 2, reason: 'timeout', voteEndsAt: T0 + 140_000 }),
    ev({
      type: 'reveal_result',
      seq: 3,
      partner,
      yourGuess,
      correct: yourGuess === null ? null : yourGuess === partner,
      stats: { globalAccuracy },
    }),
  ].reduce(gameReducer, initialGameState)
}

function stubActions(): GameActions {
  return {
    find: vi.fn(() => true),
    cancelSearch: vi.fn(),
    sendMessage: vi.fn(() => null),
    retryMessage: vi.fn(() => true),
    setTyping: vi.fn(),
    requestVote: vi.fn(() => true),
    leave: vi.fn(() => true),
    guess: vi.fn(),
    report: vi.fn(() => true),
    dismiss: vi.fn(),
  }
}

const show = (state: GameState, now = () => T0, publicStats = true) =>
  render(
    <RevealScreen
      state={state}
      actions={stubActions()}
      ageConfirmed
      onReport={() => {}}
      now={now}
      publicStats={publicStats}
    />,
  )

beforeEach(() => {
  statsStore.reset()
  mockServer.use(statsHandler('full'))
})

describe('RevealScreen', () => {
  it.each([
    ['ai', 'human', 'an AI.', 'You guessed human. Fooled.', 'reveal-ai'],
    ['ai', 'ai', 'an AI.', 'You guessed AI. Right.', 'reveal-ai'],
    ['human', 'human', 'a human.', 'You guessed human. Right.', 'reveal-human'],
    ['human', 'ai', 'a human.', 'You guessed AI. Wrong.', 'reveal-human'],
  ] as const)('partner %s, guess %s', (partner, guess, answer, line, theme) => {
    const { container } = show(revealed(partner, guess))
    expect(screen.getByRole('heading', { name: answer })).toBeInTheDocument()
    expect(screen.getByText(line)).toBeInTheDocument()
    expect(container.querySelector('main')).toHaveClass(theme)
  })

  it('leaves out the accuracy line before there is data', () => {
    show(revealed('human', 'human', null))
    expect(screen.queryByText(/Players guess right/)).not.toBeInTheDocument()
  })

  it('offers a report for 60 s after the reveal, then not (D6)', async () => {
    let clock = T0
    show(revealed('ai', 'human'), () => clock)
    expect(screen.getByRole('button', { name: 'Report this chat' })).toBeInTheDocument()
    clock = T0 + REPORT_WINDOW_MS
    await act(() => new Promise((r) => setTimeout(r, 1_100)))
    expect(screen.queryByRole('button', { name: 'Report this chat' })).not.toBeInTheDocument()
  })

  it('shows report.window_closed as its text', () => {
    show(gameReducer(revealed('ai', 'human'), ev({ type: 'error', seq: 4, code: 'report.window_closed' })))
    expect(screen.getByText("It's too late to report this chat.")).toBeInTheDocument()
  })

  it('hides the accuracy line and the stats link while public stats are off (FE-10)', () => {
    show(revealed('ai', 'human'), () => T0, false)
    expect(screen.queryByText(/Players guess right/)).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'See the numbers' })).not.toBeInTheDocument()
  })

  it('links the stats panel', async () => {
    show(revealed('ai', 'human'))
    act(() => screen.getByRole('button', { name: 'See the numbers' }).click())
    expect(await screen.findByRole('region', { name: 'Stats' })).toBeInTheDocument()
  })
})
