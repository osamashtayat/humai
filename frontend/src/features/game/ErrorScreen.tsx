import { useState } from 'react'
import { Wordmark } from '../../shared/ui/Wordmark'
import { gameErrorText } from './errorText'
import type { GameErrorCode } from './gameReducer'
import { useNow } from './useNow'

export interface ErrorScreenProps {
  code: GameErrorCode
  retryAfterSec?: number | undefined
  /** Look for a partner again. */
  onRetry: () => void
  /** Back to the landing page. */
  onBack: () => void
  /** Reload the app (for `protocol.invalid`). */
  onReload?: () => void
  now?: () => number
}

type Kind = 'wait' | 'again' | 'reload' | 'back'

interface Copy {
  title: string
  kind: Kind
}

// One calm title per problem (plan §5.2, design.md §4.6). The sentence under it comes from docs/protocol.md.
// `server.ai_capacity` reads exactly like `server.busy`: saying "no AI available" would tell players their next partner
// is human.
const copy: Record<string, Copy> = {
  'server.busy': { title: 'Too busy right now.', kind: 'wait' },
  'server.ai_capacity': { title: 'Too busy right now.', kind: 'wait' },
  'rate.limited': { title: 'A bit too fast.', kind: 'wait' },
  'session.expired': { title: 'Your chat ended.', kind: 'again' },
  'connection.lost': { title: 'Connection lost.', kind: 'again' },
  'protocol.invalid': { title: 'Something went wrong.', kind: 'reload' },
  'age.not_confirmed': { title: '18+ only.', kind: 'back' },
}
const fallback: Copy = { title: 'Something went wrong.', kind: 'again' }

function formatWait(ms: number): string {
  const total = Math.max(0, Math.ceil(ms / 1000))
  return `${Math.floor(total / 60)}:${(total % 60).toString().padStart(2, '0')}`
}

const reloadPage = () => location.reload()

/** A screen for a problem that ended what the player was doing: what happened, and the one thing to do next. */
export function ErrorScreen({ code, retryAfterSec, onRetry, onBack, onReload = reloadPage, now = Date.now }: ErrorScreenProps) {
  const { title, kind } = Object.hasOwn(copy, code) ? (copy[code] ?? fallback) : fallback
  // The error arrived as this screen mounted; the wait counts from then.
  const [shownAt] = useState(now)
  const waitMs = kind === 'wait' && retryAfterSec !== undefined ? retryAfterSec * 1000 : 0
  const clientNow = useNow(waitMs > 0 ? 250 : null, now)
  const leftMs = Math.max(0, shownAt + waitMs - clientNow)

  return (
    <main className="screen error-screen">
      <header>
        <Wordmark />
      </header>
      <h1 className="screen-title">{title}</h1>
      <p>{gameErrorText(code)}</p>
      {leftMs > 0 ? (
        <p className="muted" role="timer">
          You can try again in <span className="tabular">{formatWait(leftMs)}</span>
        </p>
      ) : null}
      <div className="screen-footer">
        {kind === 'reload' ? (
          <button type="button" className="primary-button" onClick={onReload}>
            Refresh
          </button>
        ) : kind === 'back' ? (
          <button type="button" className="primary-button" onClick={onBack}>
            Back
          </button>
        ) : (
          <button type="button" className="primary-button" disabled={leftMs > 0} onClick={onRetry}>
            {kind === 'wait' ? 'Try again' : 'Find a new chat'}
          </button>
        )}
        {kind === 'back' ? null : (
          <button type="button" className="text-button" onClick={onBack}>
            Back
          </button>
        )}
      </div>
    </main>
  )
}
