import { act, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { http, HttpResponse } from 'msw'
import { beforeEach, describe, expect, it } from 'vitest'
import { server } from '../../mocks/node'
import { sampleStats, statsHandler } from '../../mocks/stats'
import { isStatsResponse } from './api'
import { StatsPanel } from './StatsPanel'
import { StatsTeaser } from './StatsTeaser'
import { STATS_REFRESH_MS, statsStore } from './useStats'

function countRequests() {
  const counter = { n: 0 }
  server.events.on('request:start', ({ request }) => {
    if (new URL(request.url).pathname === '/api/stats') counter.n++
  })
  return counter
}

beforeEach(() => {
  statsStore.reset()
  server.events.removeAllListeners()
})

describe('StatsTeaser', () => {
  it('shows how often the AI fools players', async () => {
    server.use(statsHandler('full'))
    render(<StatsTeaser />)
    expect(screen.getByText('Loading stats…')).toBeInTheDocument()
    const line = await screen.findByText(/The AI fooled players/)
    expect(line).toHaveTextContent('The AI fooled players 44% of the time. Players guess right 61% overall, over 1,240 rounds.')
  })

  it('has an empty state before any rounds', async () => {
    server.use(statsHandler('empty'))
    render(<StatsTeaser />)
    expect(await screen.findByText(/No rounds played yet/)).toBeInTheDocument()
  })

  it('stays quiet when stats fail', async () => {
    server.use(statsHandler('error'))
    const { container } = render(<StatsTeaser />)
    await act(() => statsStore.load(Date.now(), 0))
    expect(container).toBeEmptyDOMElement()
  })
})

it('teaser leaves out the fooled rate before any AI round was voted on', async () => {
  server.use(
    http.get('*/api/stats', () =>
      HttpResponse.json({ ...sampleStats, accuracyByPartner: { human: { rate: 0.7, n: 10 }, ai: { rate: null, n: 0 } } }),
    ),
  )
  render(<StatsTeaser />)
  const line = await screen.findByText(/Players guess right/)
  expect(line).toHaveTextContent('Players guess right 61% overall, over 1,240 rounds.')
  expect(line).not.toHaveTextContent('fooled')
})

describe('StatsPanel', () => {
  it('shows accuracy, the fooled rate, the real AI share and the models', async () => {
    server.use(statsHandler('full'))
    render(<StatsPanel />)
    const panel = await screen.findByRole('region', { name: 'Stats' })
    await within(panel).findByText('Players guess right')
    const rows = within(panel).getAllByRole('definition').map((d) => d.textContent)
    expect(rows).toEqual([
      '61% 1,240 rounds',
      '66% 610 rounds',
      '56% 630 rounds',
      '44% 630 rounds',
      '50% 1,415 rounds · the real mix, about half by design',
    ])
    const table = within(panel).getByRole('table', { name: /each AI model/ })
    expect(within(table).getAllByRole('row')).toHaveLength(3)
    expect(within(table).getByText('deepseek-v4.1-flash')).toBeInTheDocument()
    expect(within(table).getByText('46%')).toBeInTheDocument()
  })

  it('has an empty state', async () => {
    server.use(statsHandler('empty'))
    render(<StatsPanel />)
    expect(await screen.findByText(/No rounds played yet/)).toBeInTheDocument()
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
  })

  it('shows an error with a retry that recovers', async () => {
    server.use(statsHandler('error'))
    render(<StatsPanel />)
    const retry = await screen.findByRole('button', { name: 'Try again' })
    server.use(statsHandler('full'))
    await userEvent.click(retry)
    expect(await screen.findByText('Players guess right')).toBeInTheDocument()
  })

  it('keeps the last numbers when a refresh fails', async () => {
    server.use(statsHandler('full'))
    render(<StatsPanel />)
    await screen.findByText('Players guess right')
    server.use(statsHandler('error'))
    await act(() => statsStore.load(Date.now(), 0, true))
    expect(screen.getByText('Players guess right')).toBeInTheDocument()
    expect(screen.getByText(/Couldn't refresh/)).toBeInTheDocument()
  })

  it('treats a malformed response as an error', async () => {
    server.use(http.get('*/api/stats', () => HttpResponse.json({ accuracy: 0.5 })))
    render(<StatsPanel />)
    expect(await screen.findByRole('button', { name: 'Try again' })).toBeInTheDocument()
  })
})

describe('useStats', () => {
  it('shares one request between the teaser and the panel, and refreshes at most every 30 s', async () => {
    server.use(statsHandler('full'))
    const requests = countRequests()
    const now = Date.now()
    render(
      <>
        <StatsTeaser />
        <StatsPanel />
      </>,
    )
    await screen.findByText('Players guess right')
    expect(requests.n).toBe(1)

    await act(() => statsStore.load(now + STATS_REFRESH_MS - 1, STATS_REFRESH_MS))
    expect(requests.n).toBe(1)
    await act(() => statsStore.load(now + STATS_REFRESH_MS + 1_000, STATS_REFRESH_MS))
    expect(requests.n).toBe(2)
  })
})

it('the schema example passes the shape check and a wrong type fails it', () => {
  expect(isStatsResponse(sampleStats)).toBe(true)
  expect(isStatsResponse({ ...sampleStats, aiShare: { rate: '50%', n: 1 } })).toBe(false)
})
