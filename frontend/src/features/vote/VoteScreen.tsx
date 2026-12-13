import { ConnectionNotice } from '../game/ConnectionNotice'
import { gameErrorText } from '../game/errorText'
import { type GameState, voteRemainingMs } from '../game/gameReducer'
import type { GameActions } from '../game/useGame'
import { useNow } from '../game/useNow'
import { RoundEndNotice } from '../chat'
import { Timer } from '../chat/Timer'
import { Notice } from '../../shared/ui/Notice'
import type { Guess } from '../../shared/protocol/types'
import './vote.css'

/** The vote window (D12): 20 s; no vote means a reveal with no score. */
export const VOTE_MS = 20_000

export interface VoteScreenProps {
  state: GameState
  actions: GameActions
  /** Opens the report sheet (shown by the caller). */
  onReport: () => void
  now?: () => number
}

const options: { guess: Guess; word: string; line: string }[] = [
  { guess: 'human', word: 'Human', line: 'A real person typed that.' },
  { guess: 'ai', word: 'AI', line: 'A machine was on the other side.' },
]

/** Step 4 (spec §2): who was that? Two full-width halves; a tap locks both. */
export function VoteScreen({ state, actions, onReport, now = Date.now }: VoteScreenProps) {
  const clientNow = useNow(250, now)
  const locked = state.myGuess !== null

  return (
    <main className="screen vote">
      <Timer remainingMs={voteRemainingMs(state, clientNow)} totalMs={VOTE_MS} />
      <ConnectionNotice connection={state.connection} />
      {state.roundEnd ? <RoundEndNotice reason={state.roundEnd.reason} /> : null}
      {state.notice ? <Notice onDismiss={actions.dismiss}>{gameErrorText(state.notice.code)}</Notice> : null}
      <h1 className="screen-title">
        Who was <em>that?</em>
      </h1>
      <div className="vote-halves" role="group" aria-label="Your guess">
        {options.map((o) => {
          const chosen = state.myGuess === o.guess
          return (
            <button
              key={o.guess}
              type="button"
              className={`vote-half vote-${o.guess}${chosen ? ' chosen' : ''}`}
              aria-pressed={chosen}
              disabled={locked}
              onClick={() => actions.guess(o.guess)}
            >
              <span className="vote-word">
                {chosen ? <span aria-hidden="true">✓ </span> : null}
                {o.word}
              </span>
              <span className="vote-line small">{o.line}</span>
            </button>
          )
        })}
      </div>
      {locked ? <p className="muted small vote-status">Locked in. Waiting for the reveal…</p> : null}
      <div className="vote-footer">
        <button type="button" className="text-button" onClick={onReport}>
          Report this chat
        </button>
      </div>
    </main>
  )
}
