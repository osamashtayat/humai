import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { FAQ } from './about'
import { Landing } from './Landing'

describe('Landing', () => {
  it('shows how the game works and the FAQ below the screen (FE-11)', () => {
    render(<Landing onFind={vi.fn()} ageConfirmed={false} onAgeConfirmedChange={vi.fn()} showStats={false} />)
    expect(screen.getByRole('heading', { level: 2, name: 'How it works' })).toBeInTheDocument()
    for (const { q, a } of FAQ) {
      expect(screen.getByRole('heading', { level: 3, name: q })).toBeInTheDocument()
      expect(screen.getByText(a)).toBeInTheDocument()
    }
  })
})
