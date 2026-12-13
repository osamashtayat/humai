import './ui.css'

/** `HUM/AI` (design.md §3). While searching, the slash blinks: the only loader in the app. */
export function Wordmark({ searching = false }: { searching?: boolean }) {
  return (
    <p className="wordmark" aria-label="HUMAI">
      HUM<em className={searching ? 'wordmark-slash blinking' : 'wordmark-slash'}>/</em>AI
    </p>
  )
}
