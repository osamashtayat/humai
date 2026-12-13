import type { ReactNode } from 'react'
import './ui.css'

/** A full-width strip under the header for things the player should know but needn't act on (design.md §3). */
export function Notice({ children, onDismiss }: { children: ReactNode; onDismiss?: (() => void) | undefined }) {
  return (
    <div className="notice" role="status">
      <span>{children}</span>
      {onDismiss ? (
        <button type="button" className="text-button" onClick={onDismiss}>
          OK
        </button>
      ) : null}
    </div>
  )
}
