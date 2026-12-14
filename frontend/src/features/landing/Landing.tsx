import { useId, useRef, useState } from 'react'
import { errorMessages } from '../../shared/protocol/messages'
import { DISCLOSURE } from '../../shared/ui/disclosure'
import { Notice } from '../../shared/ui/Notice'
import { Wordmark } from '../../shared/ui/Wordmark'
import { PUBLIC_STATS, StatsTeaser } from '../stats'
import './landing.css'

export interface LandingProps {
  /** Asks to join the queue; the game refuses unless ageConfirmed (D7). */
  onFind: (ageConfirmed: boolean) => void
  ageConfirmed: boolean
  onAgeConfirmedChange: (confirmed: boolean) => void
  /** Why we're back here (a dropped connection, an AFK end…), already in words. */
  notice?: string | null
  onDismissNotice?: () => void
  /** Show the stats line; defaults to the PUBLIC_STATS switch (FE-10). */
  showStats?: boolean
}

/** Step 1 (spec §2): who you might meet, the 18+ gate, and the button. */
export function Landing({
  onFind,
  ageConfirmed,
  onAgeConfirmedChange,
  notice,
  onDismissNotice,
  showStats = PUBLIC_STATS,
}: LandingProps) {
  const [askedForAge, setAskedForAge] = useState(false)
  const checkboxRef = useRef<HTMLInputElement>(null)
  const ageHintId = useId()

  const find = () => {
    if (!ageConfirmed) {
      setAskedForAge(true)
      checkboxRef.current?.focus()
      return
    }
    onFind(true)
  }

  return (
    <main className="screen landing">
      <header>
        <Wordmark />
      </header>
      {notice ? <Notice onDismiss={onDismissNotice}>{notice}</Notice> : null}
      <h1 className="headline">
        Two minutes. One stranger. <em>Human or AI?</em>
      </h1>
      <p className="disclosure">{DISCLOSURE}</p>
      {showStats ? <StatsTeaser /> : null}
      <div className="screen-footer">
        <label className="age-check">
          <input
            ref={checkboxRef}
            type="checkbox"
            checked={ageConfirmed}
            aria-describedby={askedForAge && !ageConfirmed ? ageHintId : undefined}
            onChange={(e) => {
              onAgeConfirmedChange(e.target.checked)
              if (e.target.checked) setAskedForAge(false)
            }}
          />
          I'm 18 or older, and I accept the Terms and Privacy Notice, including that my partner may be an AI that
          says it's human.
        </label>
        {askedForAge && !ageConfirmed ? (
          <p id={ageHintId} className="small age-hint" role="alert">
            {errorMessages['age.not_confirmed']}
          </p>
        ) : null}
        <button type="button" className="primary-button" onClick={find}>
          Find my session
        </button>
        <nav className="legal small" aria-label="Legal">
          <a href="/terms">Terms</a>
          <a href="/privacy">Privacy</a>
        </nav>
      </div>
    </main>
  )
}
