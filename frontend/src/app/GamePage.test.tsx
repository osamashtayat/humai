import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it } from 'vitest'
import { statsStore } from '../features/stats/useStats'
import { type MockTiming, type Scenario, gameHandler } from '../mocks/game'
import { server } from '../mocks/node'
import { statsHandler } from '../mocks/stats'
import { errorMessages } from '../shared/protocol/messages'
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
    expect(screen.getByText('Your partner may be a person or an AI. Chats are in English.')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Terms' })).toHaveAttribute('href', '/terms')
    expect(screen.getByRole('link', { name: 'Privacy' })).toHaveAttribute('href', '/privacy')
    expect(await screen.findByText(/fooled players/)).toBeInTheDocument()
  })

  it("won't search until the player confirms they're 18+ (D7)", async () => {
    const user = userEvent.setup()
    renderGame()
    await user.click(screen.getByRole('button', { name: 'Find my session' }))
    expect(screen.getByRole('alert')).toHaveTextContent(errorMessages['age.not_confirmed'])
    expect(screen.getByRole('checkbox', { name: "I'm 18 or older" })).toHaveFocus()
    expect(screen.queryByText(/Looking for/)).not.toBeInTheDocument()

    await user.click(screen.getByRole('checkbox', { name: "I'm 18 or older" }))
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Find my session' }))
    expect(screen.getByRole('heading', { name: 'Looking for someone.' })).toBeInTheDocument()
  })
})

describe('searching', () => {
  it('has no progress bar or estimate, and cancel returns to the landing page with the ticket dropped', async () => {
    const user = userEvent.setup()
    renderGame('human', { ...fast, matchDelayMs: 150 })
    await user.click(screen.getByRole('checkbox', { name: "I'm 18 or older" }))
    await user.click(screen.getByRole('button', { name: 'Find my session' }))
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument()
    expect(screen.queryByText(/\d+\s*(s|sec|seconds|min)/)).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(screen.getByRole('button', { name: 'Find my session' })).toBeInTheDocument()
    // The age answer survives the trip back.
    expect(screen.getByRole('checkbox', { name: "I'm 18 or older" })).toBeChecked()

    // The mock server dropped the ticket: no match arrives after the delay.
    await act(() => new Promise((r) => setTimeout(r, 300)))
    expect(screen.getByRole('button', { name: 'Find my session' })).toBeInTheDocument()
  })

  it('moves on to the round when a partner is found', async () => {
    const user = userEvent.setup()
    renderGame()
    await user.click(screen.getByRole('checkbox', { name: "I'm 18 or older" }))
    await user.click(screen.getByRole('button', { name: 'Find my session' }))
    await waitFor(() => expect(screen.queryByText(/Looking for/)).not.toBeInTheDocument())
  })
})
