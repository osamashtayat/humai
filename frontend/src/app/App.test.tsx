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
    expect(await screen.findByText(/fooled players/)).toBeInTheDocument()
  })
})
