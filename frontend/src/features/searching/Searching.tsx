import type { ReactNode } from 'react'
import { DISCLOSURE } from '../../shared/ui/disclosure'
import { Wordmark } from '../../shared/ui/Wordmark'

/** Step 2 (spec §2): we're looking. No progress bar or time estimate; the blinking slash is the only loader. */
export function Searching({ onCancel, notice }: { onCancel: () => void; notice?: ReactNode }) {
  return (
    <main className="screen searching">
      <header>
        <Wordmark searching />
      </header>
      {notice}
      <div role="status">
        <h1 className="headline">
          Looking for <em>someone.</em>
        </h1>
      </div>
      <p className="disclosure">{DISCLOSURE}</p>
      <div className="screen-footer">
        <button type="button" className="text-button" onClick={onCancel}>
          Cancel
        </button>
      </div>
    </main>
  )
}
