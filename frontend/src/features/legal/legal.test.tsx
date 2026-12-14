import { render, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { LegalPage } from './LegalPage'

describe('LegalPage', () => {
  it('discloses up front that an AI partner may claim to be human', () => {
    render(<LegalPage doc="terms" />)
    expect(screen.getByText(/an AI partner may tell you it is human/)).toBeInTheDocument()
    expect(screen.getByText(/Chats are English only\./)).toBeInTheDocument()
    expect(document.title).toBe('Terms of Use · HUMAI')
  })

  it('names the operator, the contact email and Jordanian law', () => {
    render(<LegalPage doc="terms" />)
    expect(screen.getByText(/between you and Osama, who runs HUMAI/)).toBeInTheDocument()
    expect(screen.queryByText(/“we”, “us”/)).not.toBeInTheDocument()
    expect(screen.getAllByRole('link', { name: 'lohengram23@gmail.com' })[0]).toHaveAttribute(
      'href',
      'mailto:lohengram23@gmail.com',
    )
    expect(screen.getByText(/governed by the law of the Hashemite Kingdom of Jordan/)).toBeInTheDocument()
  })

  it('has no unfilled details left', () => {
    for (const doc of ['terms', 'privacy'] as const) {
      const { unmount } = render(<LegalPage doc={doc} />)
      expect(screen.queryByText(/to be filled/)).not.toBeInTheDocument()
      expect(screen.getByText(/Effective date: 14 December 2026/)).toBeInTheDocument()
      unmount()
    }
  })

  it('links the two pages to each other and back to the game', () => {
    render(<LegalPage doc="privacy" />)
    const nav = screen.getByRole('navigation', { name: 'Legal' })
    expect(within(nav).getByRole('link', { name: 'Terms' })).toHaveAttribute('href', '/terms')
    expect(screen.getByRole('link', { name: 'Back to the game' })).toHaveAttribute('href', '/')
    expect(screen.getByText(/encrypted for 14 days/)).toBeInTheDocument()
  })
})
