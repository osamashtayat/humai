import { useState } from 'react'
import { Notice } from '../../shared/ui/Notice'
import { gameErrorText } from '../game/errorText'
import { type GameState, canReport as reportOpen } from '../game/gameReducer'
import type { GameActions } from '../game/useGame'
import { useNow } from '../game/useNow'
import { PUBLIC_STATS, StatsPanel } from '../stats'
import './reveal.css'

export interface RevealScreenProps {
  state: GameState
  actions: GameActions
  ageConfirmed: boolean
  onReport: () => void
  now?: () => number
  /** Show the accuracy line and the stats panel; defaults to the PUBLIC_STATS switch (FE-10). */
  publicStats?: boolean
}

function verdict(reveal: NonNullable<GameState['reveal']>): string | null {
  if (reveal.yourGuess === null || reveal.correct === null) return null
  const guessed = `You guessed ${reveal.yourGuess === 'ai' ? 'AI' : 'human'}.`
  if (reveal.correct) return `${guessed} Right.`
  return reveal.partner === 'ai' ? `${guessed} Fooled.` : `${guessed} Wrong.`
}

/** Step 5 (spec §2): the answer in black and white. An AI turns the screen ink, a human turns it white. */
export function RevealScreen({
  state,
  actions,
  ageConfirmed,
  onReport,
  now = Date.now,
  publicStats = PUBLIC_STATS,
}: RevealScreenProps) {
  const clientNow = useNow(1_000, now)
  const [showStats, setShowStats] = useState(false)
  const reveal = state.reveal
  if (!reveal) return null

  const ai = reveal.partner === 'ai'
  const line = verdict(reveal)
  const canReport = reportOpen(state, clientNow)
  const accuracy = !publicStats || reveal.globalAccuracy === null ? null : Math.round(reveal.globalAccuracy * 100)

  return (
    <main className={`screen reveal ${ai ? 'reveal-ai' : 'reveal-human'}`}>
      {state.notice ? <Notice onDismiss={actions.dismiss}>{gameErrorText(state.notice.code)}</Notice> : null}
      <p className="reveal-lead">Your partner was</p>
      <h1 className="reveal-answer">{ai ? <em>an AI.</em> : 'a human.'}</h1>
      {line ? (
        <p className="reveal-chip">
          <span aria-hidden="true">{reveal.correct ? '✓ ' : '✕ '}</span>
          {line}
        </p>
      ) : (
        <p className="reveal-chip">You didn't guess.</p>
      )}
      {accuracy !== null ? <p className="reveal-accuracy">Players guess right {accuracy}% of the time.</p> : null}
      <div className="screen-footer">
        <button type="button" className="primary-button" onClick={() => actions.find(ageConfirmed)}>
          Play again
        </button>
        {publicStats ? (
          <button type="button" className="text-button" aria-expanded={showStats} onClick={() => setShowStats((s) => !s)}>
            {showStats ? 'Hide the numbers' : 'See the numbers'}
          </button>
        ) : null}
        {canReport ? (
          <button type="button" className="text-button" onClick={onReport}>
            Report this chat
          </button>
        ) : null}
        {state.reported ? <p className="small reveal-reported">Reported. Thanks.</p> : null}
      </div>
      {publicStats && showStats ? (
        <div className="reveal-stats">
          <StatsPanel />
        </div>
      ) : null}
    </main>
  )
}
