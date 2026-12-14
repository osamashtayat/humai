import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { ServerEvent } from '../../shared/protocol/types'
import { type GameAction, type GameState, gameReducer, initialGameState } from '../game/gameReducer'
import type { GameActions } from '../game/useGame'
import { ChatRoom } from './ChatRoom'
import { Composer, TYPING_IDLE_MS } from './Composer'
import { formatClock } from './format'

// Crafted states through the real reducer; the mock-server paths are in app/GamePage.test.tsx.
const T0 = 1_800_000_000_000
const SKEW = 5_000 // client clock 5 s behind the server
const server = (event: ServerEvent, receivedAt = T0 - SKEW): GameAction => ({ type: 'server', event, receivedAt })
const run = (...actions: GameAction[]) => actions.reduce(gameReducer, initialGameState)
const chatting = (): GameState =>
  run(
    { type: 'find' },
    server({
      type: 'match_found',
      seq: 1,
      roundId: 'r1',
      serverNow: T0,
      endsAt: T0 + 120_000,
      earliestGuessAt: T0 + 45_000,
      resumeToken: 'tok_abcdefghijklmnop',
    }),
  )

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

/** Client time `serverMs` after the match, on the skewed client clock. */
const at = (serverMs: number) => () => T0 - SKEW + serverMs

describe('formatClock', () => {
  it('rounds up and pads', () => {
    expect(formatClock(120_000)).toBe('2:00')
    expect(formatClock(59_001)).toBe('1:00')
    expect(formatClock(9_000)).toBe('0:09')
    expect(formatClock(-5)).toBe('0:00')
  })
})

describe('ChatRoom', () => {
  it('counts down from endsAt on the server clock, and follows a timer_sync after a resume', async () => {
    const state = chatting()
    const { rerender } = render(<ChatRoom state={state} actions={stubActions()} now={at(30_000)} />)
    expect(screen.getByText('1:30')).toBeInTheDocument()

    // Resumed: the client clock jumped (now 20 s behind) and the server moved endsAt by a second.
    const resumed = gameReducer(state, server({ type: 'timer_sync', seq: 9, serverNow: T0 + 60_000, endsAt: T0 + 121_000 }, T0 + 40_000))
    rerender(<ChatRoom state={resumed} actions={stubActions()} now={() => T0 + 40_000} />)
    await act(() => new Promise((r) => setTimeout(r, 300))) // the next clock tick
    expect(screen.getByText('1:01')).toBeInTheDocument()
  })

  it('shows own, partner, pending and rejected messages, keeping a rejected text with its reason', () => {
    const state = [
      { type: 'send_message', clientMsgId: 'c1', text: 'hello', now: T0 - SKEW } as const,
      server({ type: 'message_ack', seq: 2, clientMsgId: 'c1', id: 'm1', at: T0 + 1 }),
      server({ type: 'chat_message', seq: 3, id: 'p1', from: 'partner', text: 'hey you', at: T0 + 2 }),
      { type: 'send_message', clientMsgId: 'c2', text: 'bad words', now: T0 - SKEW } as const,
      server({ type: 'message_rejected', seq: 4, clientMsgId: 'c2', code: 'chat.blocked_content' }),
      { type: 'send_message', clientMsgId: 'c3', text: 'on its way', now: T0 - SKEW + 9_000 } as const,
    ].reduce(gameReducer, chatting())
    render(<ChatRoom state={state} actions={stubActions()} now={at(10_000)} />)
    const list = screen.getByRole('list', { name: 'Conversation' })
    expect(within(list).getByText('hello')).toBeInTheDocument()
    expect(within(list).getByText('hey you')).toBeInTheDocument()
    expect(within(list).getByText('bad words')).toBeInTheDocument()
    expect(within(list).getByText("That message can't be sent.")).toBeInTheDocument()
    expect(within(list).getByText('(sending)', { exact: false })).toBeInTheDocument()
    expect(screen.queryByText('Not delivered.', { exact: false })).not.toBeInTheDocument()
  })

  it('marks a message with no ack after the timeout as not delivered, with a retry', async () => {
    const user = userEvent.setup()
    const actions = stubActions()
    const state = [
      { type: 'connection', status: 'open' } as const,
      { type: 'send_message', clientMsgId: 'c1', text: 'hello?', now: T0 - SKEW } as const,
    ].reduce(gameReducer, chatting())
    const { rerender } = render(<ChatRoom state={state} actions={actions} now={at(10_000)} ackTimeoutMs={10_000} />)
    expect(screen.getByText('Not delivered.', { exact: false })).toBeInTheDocument()

    // While reconnecting the socket resends it by itself, so no retry is offered.
    rerender(<ChatRoom state={{ ...state, connection: 'reconnecting' }} actions={actions} now={at(10_000)} ackTimeoutMs={10_000} />)
    expect(screen.queryByText('Not delivered.', { exact: false })).not.toBeInTheDocument()
    rerender(<ChatRoom state={state} actions={actions} now={at(10_000)} ackTimeoutMs={10_000} />)
    await user.click(screen.getByRole('button', { name: 'Try again' }))
    expect(actions.retryMessage).toHaveBeenCalledWith('c1')
  })

  it('locks the early guess until 0:45 and two messages each (D11), and skip until 0:45 (D13)', async () => {
    const user = userEvent.setup()
    const actions = stubActions()
    const early = render(<ChatRoom state={chatting()} actions={actions} now={at(50_000)} />)
    expect(screen.getByRole('button', { name: "I'm ready to guess" })).toBeDisabled()
    expect(screen.getByText('Unlocks after 0:45 and two messages each')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Skip' })).toBeEnabled()
    early.unmount()

    const talked = [
      { type: 'send_message', clientMsgId: 'c1', text: 'a' } as const,
      server({ type: 'message_ack', seq: 2, clientMsgId: 'c1', id: 'm1', at: T0 }),
      { type: 'send_message', clientMsgId: 'c2', text: 'b' } as const,
      server({ type: 'message_ack', seq: 3, clientMsgId: 'c2', id: 'm2', at: T0 }),
      server({ type: 'chat_message', seq: 4, id: 'p1', from: 'partner', text: 'x', at: T0 }),
      server({ type: 'chat_message', seq: 5, id: 'p2', from: 'partner', text: 'y', at: T0 }),
    ].reduce(gameReducer, chatting())
    const before = render(<ChatRoom state={talked} actions={actions} now={at(44_000)} />)
    expect(screen.getByRole('button', { name: "I'm ready to guess" })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Skip' })).toBeDisabled()
    before.unmount()

    render(<ChatRoom state={talked} actions={actions} now={at(45_000)} />)
    await user.click(screen.getByRole('button', { name: "I'm ready to guess" }))
    expect(actions.requestVote).toHaveBeenCalled()
    expect(screen.queryByText('Unlocks after 0:45 and two messages each')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Skip' }))
    expect(actions.leave).toHaveBeenCalled()
  })

  it('shows partner typing and partner deciding, with the chat still open (D2)', () => {
    const state = [
      server({ type: 'partner_typing', seq: 2, state: 'start' }),
      server({ type: 'partner_deciding', seq: 3 }),
    ].reduce(gameReducer, chatting())
    render(<ChatRoom state={state} actions={stubActions()} now={at(50_000)} />)
    expect(screen.getByLabelText('Partner is typing')).toBeInTheDocument()
    expect(screen.getByText('Your partner is ready to guess. You can keep chatting.')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Message' })).toBeEnabled()
  })

  it('shows a refusal as its text, never raw', () => {
    const state = gameReducer(chatting(), server({ type: 'error', seq: 2, code: 'vote.too_early' }))
    render(<ChatRoom state={state} actions={stubActions()} now={at(50_000)} />)
    expect(screen.getByText('You can guess after 45 seconds and two messages each.')).toBeInTheDocument()
  })
})

describe('Composer', () => {
  it('sends typing start once per burst and stop after 2 s idle', () => {
    vi.useFakeTimers()
    try {
      const onTyping = vi.fn()
      render(<Composer onSend={() => null} onTyping={onTyping} />)
      const input = screen.getByRole('textbox', { name: 'Message' })
      for (const v of ['h', 'he', 'hey']) {
        act(() => {
          input.focus()
        })
        // fireEvent through the React onChange path
        act(() => {
          Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value')?.set?.call(input, v)
          input.dispatchEvent(new Event('input', { bubbles: true }))
        })
        act(() => vi.advanceTimersByTime(500))
      }
      expect(onTyping.mock.calls).toEqual([['start']])
      act(() => vi.advanceTimersByTime(TYPING_IDLE_MS))
      expect(onTyping.mock.calls).toEqual([['start'], ['stop']])
    } finally {
      vi.useRealTimers()
    }
  })

  it('sends, clears and stops typing; keeps the text when refused', async () => {
    const user = userEvent.setup()
    const onTyping = vi.fn()
    const onSend = vi.fn((text: string) => (text === 'nope' ? ('too_long' as const) : null))
    render(<Composer onSend={onSend} onTyping={onTyping} />)
    const input = screen.getByRole('textbox', { name: 'Message' })
    await user.type(input, 'hi{Enter}')
    expect(onSend).toHaveBeenCalledWith('hi')
    expect(input).toHaveValue('')
    expect(onTyping.mock.calls).toEqual([['start'], ['stop']])

    await user.type(input, 'nope{Enter}')
    expect(input).toHaveValue('nope')
    expect(screen.getByRole('alert')).toHaveTextContent('That message is too long.')
  })

  it('keeps focus in the input when tapping Send so the phone keyboard stays open', async () => {
    const user = userEvent.setup()
    const onSend = vi.fn(() => null)
    render(<Composer onSend={onSend} onTyping={() => {}} />)
    const input = screen.getByRole('textbox', { name: 'Message' })
    await user.type(input, 'hello')
    await user.click(screen.getByRole('button', { name: 'Send' }))
    expect(onSend).toHaveBeenCalledWith('hello')
    expect(input).toHaveValue('')
    expect(input).toHaveFocus()
  })

  it('shows the English-only note as soon as a non-Latin letter is typed, and drops it when it is gone', async () => {
    const user = userEvent.setup()
    render(<Composer onSend={() => null} onTyping={() => {}} />)
    const input = screen.getByRole('textbox', { name: 'Message' })
    await user.type(input, 'café ok 👋 2!')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    await user.type(input, ' привет')
    expect(screen.getByRole('alert')).toHaveTextContent('English only, please.')
    expect(input).toHaveAttribute('aria-invalid', 'true')
    await user.clear(input)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('keeps the text and shows the English-only note when the send is refused for it', async () => {
    const user = userEvent.setup()
    const onSend = vi.fn(() => 'not_english' as const)
    render(<Composer onSend={onSend} onTyping={() => {}} />)
    const input = screen.getByRole('textbox', { name: 'Message' })
    await user.type(input, 'hi{Enter}')
    expect(input).toHaveValue('hi')
    expect(screen.getByRole('alert')).toHaveTextContent('English only, please.')
  })

  it('shows a byte counter (UTF-8 after NFC) from 80% of 512 bytes', async () => {
    const user = userEvent.setup()
    render(<Composer onSend={() => null} onTyping={() => {}} />)
    const input = screen.getByRole('textbox', { name: 'Message' })
    await user.click(input)
    await user.paste('é'.repeat(204)) // 408 bytes: under 80%
    expect(screen.queryByText(/\/ 512/)).not.toBeInTheDocument()
    await user.paste('é') // 410 bytes
    expect(screen.getByText('410 / 512')).toBeInTheDocument()
    await user.paste('é'.repeat(60)) // 530 bytes: over
    expect(screen.getByRole('alert')).toHaveTextContent('That message is too long.')
  })
})
