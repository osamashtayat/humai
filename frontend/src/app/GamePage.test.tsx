import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it } from 'vitest'
import { PUBLIC_STATS } from '../features/stats'
import { statsStore } from '../features/stats/useStats'
import { type MockTiming, type Scenario, gameHandler } from '../mocks/game'
import { server } from '../mocks/node'
import { statsHandler } from '../mocks/stats'
import { errorMessages } from '../shared/protocol/messages'
import { DISCLOSURE } from '../shared/ui/disclosure'
import { GamePage } from './GamePage'

const fast: MockTiming = { matchDelayMs: 40, roundMs: 5_000, earliestGuessMs: 0, voteMs: 2_000, replyDelayMs: 30 }

class MemoryStorage {
  data = new Map<string, string>()
  getItem = (k: string) => this.data.get(k) ?? null
  setItem = (k: string, v: string) => void this.data.set(k, v)
  removeItem = (k: string) => void this.data.delete(k)
}

function renderGame(scenario: Scenario = 'human', timing: MockTiming = fast) {
  server.use(gameHandler(scenario, timing))
  return render(<GamePage game={{ storage: new MemoryStorage() }} />)
}

beforeEach(() => {
  statsStore.reset()
  server.use(statsHandler('full'))
})

describe('landing', () => {
  it('shows the pitch, the AI disclosure, the English note, the stats teaser and the legal links', async () => {
    renderGame()
    expect(screen.getByRole('heading', { name: /Two minutes\. One stranger\. Human or AI\?/ })).toBeInTheDocument()
    expect(screen.getByText(DISCLOSURE)).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Terms' })).toHaveAttribute('href', '/terms')
    expect(screen.getByRole('link', { name: 'Privacy' })).toHaveAttribute('href', '/privacy')
    if (PUBLIC_STATS) expect(await screen.findByText(/Players guess right/)).toBeInTheDocument()
    else expect(screen.queryByText(/Players guess right|Loading stats/)).not.toBeInTheDocument()
  })

  it("won't search until the player confirms they're 18+ (D7)", async () => {
    const user = userEvent.setup()
    renderGame()
    await user.click(screen.getByRole('button', { name: 'Find my session' }))
    expect(screen.getByRole('alert')).toHaveTextContent(errorMessages['age.not_confirmed'])
    expect(screen.getByRole('checkbox', { name: /^I'm 18 or older/ })).toHaveFocus()
    expect(screen.queryByText(/Looking for/)).not.toBeInTheDocument()

    await user.click(screen.getByRole('checkbox', { name: /^I'm 18 or older/ }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Find my session' }))
    expect(screen.getByRole('heading', { name: 'Looking for someone.' })).toBeInTheDocument()
  })
})

describe('searching', () => {
  it('has no progress bar or estimate, and cancel returns to the landing page with the ticket dropped', async () => {
    const user = userEvent.setup()
    renderGame('human', { ...fast, matchDelayMs: 150 })
    await user.click(screen.getByRole('checkbox', { name: /^I'm 18 or older/ }))
    await user.click(screen.getByRole('button', { name: 'Find my session' }))
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument()
    expect(screen.queryByText(/\d+\s*(s|sec|seconds|min)/)).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.getByRole('button', { name: 'Find my session' })).toBeInTheDocument()
    // The age answer survives the trip back.
    expect(screen.getByRole('checkbox', { name: /^I'm 18 or older/ })).toBeChecked()

    // The mock server dropped the ticket: no match arrives after the delay.
    await act(() => new Promise((r) => setTimeout(r, 300)))
    expect(screen.getByRole('button', { name: 'Find my session' })).toBeInTheDocument()
  })

  it('moves on to the round when a partner is found', async () => {
    const user = userEvent.setup()
    renderGame()
    await user.click(screen.getByRole('checkbox', { name: /^I'm 18 or older/ }))
    await user.click(screen.getByRole('button', { name: 'Find my session' }))
    await waitFor(() => expect(screen.queryByText(/Looking for/)).not.toBeInTheDocument())
  })
})

async function startChat(scenario: Scenario, timing: MockTiming = fast) {
  const user = userEvent.setup()
  renderGame(scenario, timing)
  await user.click(screen.getByRole('checkbox', { name: /^I'm 18 or older/ }))
  await user.click(screen.getByRole('button', { name: 'Find my session' }))
  await screen.findByRole('textbox', { name: 'Message' })
  return user
}

describe('chat (with the mock server)', () => {
  it('sends and receives, then an early guess opens the vote', async () => {
    const user = await startChat('human')
    const list = () => screen.getByRole('list', { name: 'Conversation' })
    expect(await within(list()).findByText('hey')).toBeInTheDocument()
    const input = screen.getByRole('textbox', { name: 'Message' })
    await user.type(input, 'hello there{Enter}')
    expect(await within(list()).findByText('haha yeah')).toBeInTheDocument()
    await user.type(input, 'how are you{Enter}')
    expect(await within(list()).findByText('wait really?')).toBeInTheDocument()

    const guess = screen.getByRole('button', { name: "I'm ready to guess" })
    await waitFor(() => expect(guess).toBeEnabled())
    await user.click(guess)
    expect(await screen.findByRole('heading', { name: 'Who was that?' })).toBeInTheDocument()

    // Vote, reveal, play again (FE-04).
    await user.click(screen.getByRole('button', { name: /^Human/ }))
    expect(await screen.findByRole('heading', { name: 'a human.' })).toBeInTheDocument()
    expect(screen.getByText('You guessed human. Right.')).toBeInTheDocument()
    if (PUBLIC_STATS) expect(screen.getByText('Players guess right 61% of the time.')).toBeInTheDocument()
    else expect(screen.queryByText(/Players guess right/)).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Play again' }))
    expect(await screen.findByRole('textbox', { name: 'Message' })).toBeInTheDocument()
  })

  it('no vote in time still reveals, with no score (D12)', async () => {
    await startChat('bot', { ...fast, roundMs: 100, voteMs: 100 })
    expect(await screen.findByRole('heading', { name: 'Who was that?' })).toBeInTheDocument()
    expect(await screen.findByRole('heading', { name: 'an AI.' })).toBeInTheDocument()
    expect(screen.getByText("You didn't guess.")).toBeInTheDocument()
    expect(screen.queryByText(/Right\.|Fooled\.|Wrong\./)).not.toBeInTheDocument()
  })

  it('reports the chat with a fixed reason (D6)', async () => {
    const user = await startChat('human')
    await user.click(screen.getByRole('button', { name: 'Report' }))
    const sheet = screen.getByRole('dialog', { name: 'Report this chat' })
    expect(within(sheet).getByRole('button', { name: 'Send report' })).toBeDisabled()
    await user.click(within(sheet).getByRole('radio', { name: 'Harassment or bullying' }))
    await user.click(within(sheet).getByRole('button', { name: 'Send report' }))
    expect(await screen.findByRole('dialog', { name: 'Thanks.' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })

  it('shows why a message was rejected and keeps its text', async () => {
    const user = await startChat('rejects')
    const input = screen.getByRole('textbox', { name: 'Message' })
    await user.type(input, 'first{Enter}')
    await user.type(input, 'second{Enter}')
    expect(await screen.findByText("That message can't be sent.")).toBeInTheDocument()
    expect(screen.getByText('second')).toBeInTheDocument()
  })

  it('tells the player when the partner left', async () => {
    const user = await startChat('partner_leaves')
    const input = screen.getByRole('textbox', { name: 'Message' })
    await user.type(input, 'one{Enter}')
    await user.type(input, 'two{Enter}')
    expect(await screen.findByText('Your partner left the chat.')).toBeInTheDocument()
  })

  it('skip ends the round with no reveal and returns to the landing page (D13)', async () => {
    const user = await startChat('human')
    await user.click(screen.getByRole('button', { name: 'Skip' }))
    expect(screen.getByRole('button', { name: 'Find my session' })).toBeInTheDocument()
  })
})

describe('errors (with the mock server)', () => {
  it('a busy server shows the busy screen with its wait', async () => {
    const user = userEvent.setup()
    renderGame('busy')
    await user.click(screen.getByRole('checkbox', { name: /^I'm 18 or older/ }))
    await user.click(screen.getByRole('button', { name: 'Find my session' }))
    expect(await screen.findByRole('heading', { name: 'Too busy right now.' })).toBeInTheDocument()
    expect(screen.getByRole('timer')).toHaveTextContent('0:10')
    await user.click(screen.getByRole('button', { name: 'Back' }))
    expect(screen.getByRole('button', { name: 'Find my session' })).toBeInTheDocument()
  })
})
