import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { type GameAction, type GameState, type LocalErrorCode, gameReducer, initialGameState } from '../features/game/gameReducer'
import { SEARCH_LOST_TEXT, localErrorMessages } from '../features/game/errorText'
import type { GameActions } from '../features/game/useGame'
import { statsStore } from '../features/stats/useStats'
import { server as mockServer } from '../mocks/node'
import { statsHandler } from '../mocks/stats'
import { errorMessages } from '../shared/protocol/messages'
import type { ErrorCode, ServerEvent } from '../shared/protocol/types'
import { ErrorBoundary } from '../shared/ui/ErrorBoundary'
import { GameScreens } from './GameScreens'

const T0 = 1_800_000_000_000
const server = (event: ServerEvent): GameAction => ({ type: 'server', event, receivedAt: T0 })
const run = (state: GameState, ...actions: GameAction[]) => actions.reduce(gameReducer, state)
const searching = run(initialGameState, { type: 'find' })
const chatting = run(
  searching,
  { type: 'connection', status: 'open' },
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

function show(state: GameState, actions = stubActions(), now = () => T0) {
  return render(<GameScreens state={state} actions={actions} ageConfirmed onAgeConfirmedChange={() => {}} now={now} />)
}

const codes = Object.keys(errorMessages) as ErrorCode[]

beforeEach(() => {
  statsStore.reset()
  mockServer.use(statsHandler('full'))
})

describe('every error code has a UI state, in words', () => {
  for (const code of codes) {
    for (const [phase, base] of [
      ['searching', searching],
      ['chatting', chatting],
    ] as const) {
      it(`${code} while ${phase}`, () => {
        const state = run(base, server({ type: 'error', seq: 9, code, retryAfterSec: 5 }))
        const { container } = show(state)
        expect(screen.getByText(errorMessages[code])).toBeInTheDocument()
        expect(container.textContent).not.toContain(code)
      })
    }
  }

  for (const code of Object.keys(localErrorMessages) as LocalErrorCode[]) {
    it(`${code} (client side)`, () => {
      const state =
        code === 'connection.lost' ? run(chatting, { type: 'connection_lost' }) : run(chatting, { type: 'afk_ended' })
      const { container } = show(state)
      expect(screen.getByText(localErrorMessages[code])).toBeInTheDocument()
      expect(container.textContent).not.toContain(code)
    })
  }
})

describe('a search cut off by the connection', () => {
  it('says no chat was lost', () => {
    show(run(searching, { type: 'connection_lost' }))
    expect(screen.getByText(SEARCH_LOST_TEXT)).toBeInTheDocument()
  })
})

describe('error screens', () => {
  it('server.busy counts down retryAfter, then offers a retry', async () => {
    const user = userEvent.setup()
    const actions = stubActions()
    let clock = T0
    const state = run(searching, server({ type: 'error', seq: 2, code: 'server.busy', retryAfterSec: 10 }))
    const { rerender } = show(state, actions, () => clock)
    expect(screen.getByRole('heading', { name: 'Too busy right now.' })).toBeInTheDocument()
    expect(screen.getByRole('timer')).toHaveTextContent('You can try again in 0:10')
    expect(screen.getByRole('button', { name: 'Try again' })).toBeDisabled()

    clock = T0 + 10_000
    rerender(<GameScreens state={{ ...state }} actions={actions} ageConfirmed onAgeConfirmedChange={() => {}} now={() => clock} />)
    await vi.waitFor(() => expect(screen.getByRole('button', { name: 'Try again' })).toBeEnabled())
    expect(screen.queryByRole('timer')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Try again' }))
    expect(actions.find).toHaveBeenCalledWith(true)
  })

  it('server.ai_capacity looks exactly like server.busy apart from its sentence', () => {
    const busy = show(run(searching, server({ type: 'error', seq: 2, code: 'server.busy', retryAfterSec: 30 })))
    const busyTitle = screen.getByRole('heading').textContent
    busy.unmount()
    show(run(searching, server({ type: 'error', seq: 2, code: 'server.ai_capacity', retryAfterSec: 30 })))
    expect(screen.getByRole('heading').textContent).toBe(busyTitle)
    expect(screen.getByText(errorMessages['server.ai_capacity'])).toBeInTheDocument()
  })

  it('a lost connection ends the round with a way to start again', async () => {
    const user = userEvent.setup()
    const actions = stubActions()
    show(run(chatting, { type: 'connection_lost' }), actions)
    expect(screen.getByRole('heading', { name: 'Connection lost.' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Find a new chat' }))
    expect(actions.find).toHaveBeenCalledWith(true)
    await user.click(screen.getByRole('button', { name: 'Back' }))
    expect(actions.dismiss).toHaveBeenCalled()
  })

  it('protocol.invalid asks for a refresh', () => {
    show(run(chatting, server({ type: 'error', seq: 2, code: 'protocol.invalid' })))
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeInTheDocument()
  })
})

describe('reconnecting', () => {
  it('shows a banner during the chat while the socket resumes, and keeps the chat', () => {
    show(run(chatting, { type: 'connection', status: 'reconnecting' }))
    expect(screen.getByText('Reconnecting…')).toBeInTheDocument()
    expect(screen.getByRole('textbox', { name: 'Message' })).toBeInTheDocument()
  })

  it('shows it while searching too', () => {
    show(run(searching, { type: 'connection', status: 'reconnecting' }))
    expect(screen.getByText('Reconnecting…')).toBeInTheDocument()
  })

  it('hides it once the connection is back', () => {
    show(run(chatting, { type: 'connection', status: 'reconnecting' }, { type: 'connection', status: 'open' }))
    expect(screen.queryByText('Reconnecting…')).not.toBeInTheDocument()
  })
})

describe('ErrorBoundary', () => {
  it('replaces a crashed screen with a calm one and never shows the error text', async () => {
    vi.spyOn(console, 'error').mockImplementation(() => {})
    const reload = vi.fn()
    function Boom(): never {
      throw new Error('secret internal detail')
    }
    const { container } = render(
      <ErrorBoundary onReload={reload}>
        <Boom />
      </ErrorBoundary>,
    )
    expect(screen.getByRole('heading', { name: 'Something went wrong.' })).toBeInTheDocument()
    expect(container.textContent).not.toContain('secret internal detail')
    await userEvent.setup().click(screen.getByRole('button', { name: 'Refresh' }))
    expect(reload).toHaveBeenCalled()
  })
})

describe('report sheet window (D6)', () => {
  const revealed = run(
    chatting,
    server({ type: 'round_end', seq: 2, reason: 'timeout', voteEndsAt: T0 + 20_000 }),
    { type: 'server', event: { type: 'reveal_result', seq: 3, partner: 'ai', yourGuess: null, correct: null, stats: { globalAccuracy: null } }, receivedAt: T0 },
  )

  it('closes an open sheet once the 60 s after the reveal have passed', async () => {
    const user = userEvent.setup()
    let clock = T0
    show(revealed, stubActions(), () => clock)
    await user.click(screen.getByRole('button', { name: 'Report this chat' }))
    expect(screen.getByRole('dialog', { name: 'Report this chat' })).toBeInTheDocument()
    clock = T0 + 60_000
    await vi.waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument(), { timeout: 2_000 })
  })

  it('shows report.window_closed inside the open sheet', async () => {
    const user = userEvent.setup()
    const { rerender } = show(revealed)
    await user.click(screen.getByRole('button', { name: 'Report this chat' }))
    const refused = run(revealed, server({ type: 'error', seq: 4, code: 'report.window_closed' }))
    rerender(<GameScreens state={refused} actions={stubActions()} ageConfirmed onAgeConfirmedChange={() => {}} now={() => T0} />)
    expect(screen.getByRole('dialog', { name: 'Report this chat' })).toHaveTextContent("It's too late to report this chat.")
  })
})

describe('report sheet is modal', () => {
  it('makes the screen behind it inert while open', async () => {
    const user = userEvent.setup()
    const { container } = show(chatting)
    await user.click(screen.getByRole('button', { name: 'Report' }))
    expect(container.querySelector('.phase')).toHaveAttribute('inert')
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(container.querySelector('.phase')).not.toHaveAttribute('inert')
  })
})
