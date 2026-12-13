import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { type MockTiming, type Scenario, gameHandler } from '../../mocks/game'
import { server } from '../../mocks/node'
import { ROUND_STORAGE_KEY, type UseGameOptions, useGame } from './useGame'

const fast: MockTiming = { matchDelayMs: 10, roundMs: 2_000, earliestGuessMs: 0, voteMs: 2_000, replyDelayMs: 30 }

class MemoryStorage {
  data = new Map<string, string>()
  getItem = (k: string) => this.data.get(k) ?? null
  setItem = (k: string, v: string) => void this.data.set(k, v)
  removeItem = (k: string) => void this.data.delete(k)
}

let hidden = false
Object.defineProperty(document, 'hidden', { configurable: true, get: () => hidden })
afterEach(() => {
  hidden = false
})

function play(scenario: Scenario, timing: MockTiming = fast, options: UseGameOptions = {}) {
  server.use(gameHandler(scenario, timing))
  let n = 0
  const storage = options.storage ?? new MemoryStorage()
  const hook = renderHook(() => useGame({ storage, newId: () => `c${++n}`, ...options }))
  return { ...hook, storage, current: () => hook.result.current }
}

async function startRound(h: ReturnType<typeof play>) {
  act(() => h.current().actions.find(true))
  expect(h.current().state.phase).toBe('searching')
  await waitFor(() => expect(h.current().state.phase).toBe('chatting'))
}

async function exchange(h: ReturnType<typeof play>, text: string, partnerCount: number) {
  act(() => {
    expect(h.current().actions.sendMessage(text)).toBeNull()
  })
  await waitFor(() => {
    const partner = h.current().state.messages.filter((m) => m.from === 'partner')
    expect(partner.length).toBeGreaterThanOrEqual(partnerCount)
  })
}

describe('useGame against the mock server', () => {
  it('plays a full round: chat, early guess, vote, reveal', async () => {
    const h = play('human')
    await startRound(h)
    await waitFor(() => expect(h.current().state.messages[0]).toMatchObject({ from: 'partner', text: 'hey' }))

    await exchange(h, 'hello there', 2)
    await exchange(h, 'how are you', 3)
    const mine = h.current().state.messages.filter((m) => m.from === 'me')
    expect(mine.map((m) => m.status)).toEqual(['sent', 'sent'])

    act(() => {
      expect(h.current().actions.requestVote()).toBe(true)
    })
    await waitFor(() => expect(h.current().state.phase).toBe('voting'))
    expect(h.current().state.roundEnd?.reason).toBe('early_guess')

    act(() => h.current().actions.guess('human'))
    await waitFor(() => expect(h.current().state.phase).toBe('revealed'))
    expect(h.current().state.reveal).toEqual({ partner: 'human', yourGuess: 'human', correct: true, globalAccuracy: 0.61 })
    expect(h.storage.getItem(ROUND_STORAGE_KEY)).toBeNull()

    // Play again on the same socket.
    act(() => h.current().actions.find(true))
    await waitFor(() => expect(h.current().state.phase).toBe('chatting'))
    h.unmount()
  })

  it('times out to a reveal with no score when nobody votes (D12)', async () => {
    const h = play('bot', { ...fast, roundMs: 50, voteMs: 50 })
    await startRound(h)
    await waitFor(() => expect(h.current().state.phase).toBe('voting'))
    expect(h.current().state.roundEnd?.reason).toBe('timeout')
    await waitFor(() => expect(h.current().state.phase).toBe('revealed'))
    expect(h.current().state.reveal).toMatchObject({ partner: 'ai', yourGuess: null, correct: null })
    h.unmount()
  })

  it('shows server.busy with its retry time', async () => {
    const h = play('busy')
    act(() => h.current().actions.find(true))
    await waitFor(() => expect(h.current().state.phase).toBe('error'))
    expect(h.current().state.error).toEqual({ code: 'server.busy', retryAfterSec: 10 })
    h.unmount()
  })

  it('marks a rejected message and keeps its text', async () => {
    const h = play('rejects')
    await startRound(h)
    act(() => void h.current().actions.sendMessage('first'))
    act(() => void h.current().actions.sendMessage('second'))
    await waitFor(() => {
      const mine = h.current().state.messages.filter((m) => m.from === 'me')
      expect(mine).toMatchObject([
        { text: 'first', status: 'sent' },
        { text: 'second', status: 'rejected', code: 'chat.blocked_content' },
      ])
    })
    h.unmount()
  })

  it('shows the partner deciding early, with the chat still open', async () => {
    const h = play('partner_decides')
    await startRound(h)
    await exchange(h, 'one', 1)
    act(() => void h.current().actions.sendMessage('two'))
    await waitFor(() => expect(h.current().state.partnerDeciding).toBe(true))
    expect(h.current().state.phase).toBe('chatting')
    h.unmount()
  })

  it('ends the chat when the partner leaves', async () => {
    const h = play('partner_leaves')
    await startRound(h)
    await exchange(h, 'one', 1)
    act(() => void h.current().actions.sendMessage('two'))
    await waitFor(() => expect(h.current().state.roundEnd?.reason).toBe('partner_left'))
    expect(h.current().state.phase).toBe('voting')
    h.unmount()
  })

  it('skips after 45 s with no reveal (D13)', async () => {
    const h = play('human')
    await startRound(h)
    let left = false
    act(() => {
      left = h.current().actions.leave()
    })
    expect(left).toBe(true)
    expect(h.current().state.phase).toBe('landing')
    expect(h.current().state.reveal).toBeNull()
    h.unmount()
  })

  it('find does nothing mid-round', async () => {
    const h = play('human')
    await startRound(h)
    const before = h.current().state
    act(() => h.current().actions.find(true))
    expect(h.current().state).toBe(before)
    h.unmount()
  })

  it('refuses empty, too long and non-Latin text before sending', async () => {
    const h = play('human')
    await startRound(h)
    act(() => {
      expect(h.current().actions.sendMessage('é'.repeat(257))).toBe('too_long')
      expect(h.current().actions.sendMessage('   ')).toBe('empty')
      expect(h.current().actions.sendMessage('مرحبا')).toBe('not_english')
    })
    expect(h.current().state.messages.filter((m) => m.from === 'me')).toEqual([])
    h.unmount()
  })

  it('ends the session when the tab stays hidden during the chat (D13)', async () => {
    const h = play('human', fast, { hiddenTabLimitMs: 50 })
    await startRound(h)
    act(() => {
      hidden = true
      document.dispatchEvent(new Event('visibilitychange'))
    })
    await waitFor(() => expect(h.current().state.phase).toBe('landing'))
    expect(h.current().state.notice).toEqual({ code: 'session.afk' })
    expect(h.current().state.connection).toBe('idle')
    h.unmount()
  })

  it('a tab that comes back in time keeps playing', async () => {
    const h = play('human', fast, { hiddenTabLimitMs: 80 })
    await startRound(h)
    act(() => {
      hidden = true
      document.dispatchEvent(new Event('visibilitychange'))
    })
    act(() => {
      hidden = false
      document.dispatchEvent(new Event('visibilitychange'))
    })
    await new Promise((r) => setTimeout(r, 150))
    expect(h.current().state.phase).toBe('chatting')
    h.unmount()
  })

  it('resumes the round after a page reload', async () => {
    const h = play('human', { ...fast, roundMs: 60_000 })
    await startRound(h)
    await exchange(h, 'one', 2)
    await waitFor(() => expect(h.current().state.messages.filter((m) => m.from === 'me')[0]).toMatchObject({ status: 'sent' }))
    const endsAt = h.current().state.round?.endsAt
    h.unmount() // the tab reloads: socket closed, sessionStorage kept

    const reloaded = renderHook(() => useGame({ storage: h.storage }))
    expect(reloaded.result.current.state.phase).toBe('chatting')
    expect(reloaded.result.current.state.round?.endsAt).toBe(endsAt)
    expect(reloaded.result.current.state.messages).toEqual([]) // no message text is stored
    expect(h.storage.getItem(ROUND_STORAGE_KEY)).not.toContain('hey')
    expect(reloaded.result.current.state.carried).toEqual({ mine: 1, partner: 2 })
    await waitFor(() => expect(reloaded.result.current.state.connection).toBe('open'))
    reloaded.unmount()
  })
})
