import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { ReportSheet } from './ReportSheet'

describe('ReportSheet', () => {
  it('lets the player try again when the report could not go out', async () => {
    const user = userEvent.setup()
    const onReport = vi.fn(() => false)
    render(<ReportSheet onReport={onReport} onClose={() => {}} reported={false} />)
    await user.click(screen.getByRole('radio', { name: 'Spam or scam' }))
    await user.click(screen.getByRole('button', { name: 'Send report' }))
    expect(onReport).toHaveBeenCalledWith('spam')
    expect(screen.getByRole('alert')).toHaveTextContent("The report didn't go out.")
    expect(screen.getByRole('button', { name: 'Send report' })).toBeEnabled()
  })

  it('shows a refusal such as report.window_closed instead of hanging on "Sending…"', async () => {
    const user = userEvent.setup()
    const { rerender } = render(<ReportSheet onReport={() => true} onClose={() => {}} reported={false} />)
    await user.click(screen.getByRole('radio', { name: 'Hate speech' }))
    await user.click(screen.getByRole('button', { name: 'Send report' }))
    expect(screen.getByRole('button', { name: 'Sending…' })).toBeDisabled()
    rerender(
      <ReportSheet onReport={() => true} onClose={() => {}} reported={false} problem="It's too late to report this chat." />,
    )
    expect(screen.getByRole('alert')).toHaveTextContent("It's too late to report this chat.")
    expect(screen.queryByText('Sending…')).not.toBeInTheDocument()
  })
})

describe('ReportSheet focus', () => {
  it('takes focus on open, closes on Escape, and gives focus back to the opener', async () => {
    const user = userEvent.setup()
    const opener = document.createElement('button')
    document.body.append(opener)
    opener.focus()
    const onClose = vi.fn()
    const { unmount } = render(<ReportSheet onReport={() => true} onClose={onClose} reported={false} />)
    expect(screen.getByRole('radio', { name: 'Harassment or bullying' })).toHaveFocus()
    await user.keyboard('{Escape}')
    expect(onClose).toHaveBeenCalled()
    unmount()
    expect(opener).toHaveFocus()
    opener.remove()
  })
})
