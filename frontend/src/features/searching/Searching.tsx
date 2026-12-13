import { Wordmark } from '../../shared/ui/Wordmark'

/** Step 2 (spec §2): we're looking. No progress bar or time estimate; the blinking slash is the only loader. */
export function Searching({ onCancel }: { onCancel: () => void }) {
  return (
    <main className="screen searching">
      <header>
        <Wordmark searching />
      </header>
      <div role="status">
        <h1 className="headline">
          Looking for <em>someone.</em>
        </h1>
      </div>
      <p className="disclosure">Your partner may be a person or an AI. Chats are in English.</p>
      <div className="screen-footer">
        <button type="button" className="text-button" onClick={onCancel}>
          Cancel
        </button>
      </div>
    </main>
  )
}
