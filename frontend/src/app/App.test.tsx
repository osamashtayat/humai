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

  it('renders the shell with the stats teaser', async () => {
    render(<App />)
    expect(screen.getByRole('heading', { name: 'HUMAI' })).toBeInTheDocument()
    expect(await screen.findByText(/fooled players/)).toBeInTheDocument()
  })
})
