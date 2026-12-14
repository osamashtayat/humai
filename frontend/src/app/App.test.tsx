import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { statsStore } from '../features/stats/useStats'
import { server } from '../mocks/node'
import { statsHandler } from '../mocks/stats'
import { App } from './App'

describe('App', () => {
  beforeEach(() => {
    statsStore.reset()
    server.use(statsHandler('full'))
  })

  it('opens on the landing page with the stats teaser', async () => {
    render(<App />)
    expect(screen.getByText('HUMAI', { selector: '.visually-hidden' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Find my session' })).toBeInTheDocument()
    expect(await screen.findByText(/Players guess right/)).toBeInTheDocument()
  })

  it('serves the terms and privacy pages on their paths', () => {
    const { unmount } = render(<App path="/terms" />)
    expect(screen.getByRole('heading', { level: 1, name: 'Terms of Use' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Find my session' })).not.toBeInTheDocument()
    unmount()
    render(<App path="/privacy/" />)
    expect(screen.getByRole('heading', { level: 1, name: 'Privacy Notice' })).toBeInTheDocument()
  })
})
