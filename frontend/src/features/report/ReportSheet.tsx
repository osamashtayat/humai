import { useId, useState } from 'react'
import type { ReportReason } from '../../shared/protocol/types'
import './report.css'

const reasons: { value: ReportReason; label: string }[] = [
  { value: 'harassment', label: 'Harassment or bullying' },
  { value: 'sexual', label: 'Sexual content' },
  { value: 'hate', label: 'Hate speech' },
  { value: 'spam', label: 'Spam or scam' },
  { value: 'other', label: 'Something else' },
]

export interface ReportSheetProps {
  /** False when the report couldn't go out; the sheet lets the player try again. */
  onReport: (reason: ReportReason) => boolean
  onClose: () => void
  /** The server stored the report (`report_ack`). */
  reported: boolean
  /** Why the last attempt failed, already in words (e.g. report.window_closed). */
  problem?: string | null | undefined
}

/** Report this chat (D6): a fixed reason, no free text. The reported round is kept 14 days for human review. */
export function ReportSheet({ onReport, onClose, reported, problem }: ReportSheetProps) {
  const [reason, setReason] = useState<ReportReason | null>(null)
  const [sent, setSent] = useState(false)
  const [notSent, setNotSent] = useState(false)
  const titleId = useId()

  if (reported) {
    return (
      <section className="report-sheet" role="dialog" aria-labelledby={titleId}>
        <h2 id={titleId} className="report-title">
          Thanks.
        </h2>
        <p>We'll review this chat. Reported chats are kept for 14 days, then deleted.</p>
        <button type="button" className="text-button" onClick={onClose}>
          Close
        </button>
      </section>
    )
  }

  return (
    <section className="report-sheet" role="dialog" aria-labelledby={titleId}>
      <form
        onSubmit={(e) => {
          e.preventDefault()
          if (!reason || sent) return
          const ok = onReport(reason)
          setSent(ok)
          setNotSent(!ok)
        }}
      >
        <fieldset>
          <legend id={titleId} className="report-title">
            Report this chat
          </legend>
          {reasons.map((r) => (
            <label key={r.value} className="report-reason">
              <input
                type="radio"
                name="report-reason"
                value={r.value}
                checked={reason === r.value}
                onChange={() => setReason(r.value)}
              />
              {r.label}
            </label>
          ))}
        </fieldset>
        {problem || notSent ? (
          <p className="small" role="alert">
            {problem ?? "The report didn't go out. Check your connection and try again."}
          </p>
        ) : null}
        <p className="small muted">This chat is kept for 14 days so a person can review it, then deleted.</p>
        <div className="report-actions">
          <button type="submit" className="primary-button" disabled={!reason || (sent && !problem)}>
            {sent && !problem ? 'Sending…' : 'Send report'}
          </button>
          <button type="button" className="text-button" onClick={onClose}>
            Cancel
          </button>
        </div>
      </form>
    </section>
  )
}
