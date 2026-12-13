import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { RoundEndReason, ServerEvent } from '../../shared/protocol/types'
import { type GameAction, type GameState, gameReducer, initialGameState } from '../game/gameReducer'
import type { GameActions } from '../game/useGame'
import { VoteScreen } from './VoteScreen'

const T0 = 1_800_000_000_000
const ev = (event: ServerEvent): GameAction => ({ type: 'server', event, receivedAt: T0 })

function voting(reason: RoundEndReason = 'timeout'): GameState {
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
    ev({ type: 'round_end', seq: 2, reason, voteEndsAt: T0 + 20_000 }),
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

describe('VoteScreen', () => {
  it('counts the 20 s vote window down from voteEndsAt', () => {
    render(<VoteScreen state={voting()} actions={stubActions()} onReport={() => {}} now={() => T0 + 5_000} />)
    expect(screen.getByText('0:15')).toBeInTheDocument()
  })

  it('sends the guess, then shows it with a ✓ and locks both halves', async () => {
    const user = userEvent.setup()
    const actions = stubActions()
    const { rerender } = render(<VoteScreen state={voting()} actions={actions} onReport={() => {}} now={() => T0} />)
    await user.click(screen.getByRole('button', { name: /^AI/ }))
    expect(actions.guess).toHaveBeenCalledWith('ai')

    const guessed = gameReducer(voting(), { type: 'submit_guess', guess: 'ai' })
    rerender(<VoteScreen state={guessed} actions={actions} onReport={() => {}} now={() => T0} />)
    expect(screen.getByRole('button', { name: /AI/ })).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByRole('button', { name: /AI/ })).toHaveTextContent('✓')
    expect(screen.getByRole('button', { name: /Human/ })).toBeDisabled()
    expect(screen.getByRole('button', { name: /AI/ })).toBeDisabled()
  })

  it('says when the partner left', () => {
    render(<VoteScreen state={voting('partner_left')} actions={stubActions()} onReport={() => {}} now={() => T0} />)
    expect(screen.getByText('Your partner left the chat.')).toBeInTheDocument()
  })

  it('opens the report sheet', async () => {
    const onReport = vi.fn()
    render(<VoteScreen state={voting()} actions={stubActions()} onReport={onReport} now={() => T0} />)
    await userEvent.setup().click(screen.getByRole('button', { name: 'Report this chat' }))
    expect(onReport).toHaveBeenCalled()
  })
})
