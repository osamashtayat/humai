import { useState } from 'react'
import { ChatRoom, RoundEndNotice } from '../features/chat'
import { gameErrorText } from '../features/game/errorText'
import { type UseGameOptions, useGame } from '../features/game/useGame'
import { Landing } from '../features/landing'
import { Searching } from '../features/searching'
import { Wordmark } from '../shared/ui/Wordmark'

/** The game, one screen per phase (plan §1.3). Phases come only from the game reducer. */
export function GamePage({ game }: { game?: UseGameOptions }) {
  const { state, actions } = useGame(game)
  // Kept while the page lives, so "Play again" and a return to the landing page don't ask twice.
  const [ageConfirmed, setAgeConfirmed] = useState(false)

  switch (state.phase) {
    case 'landing':
      return (
        <Landing
          onFind={actions.find}
          ageConfirmed={ageConfirmed}
          onAgeConfirmedChange={setAgeConfirmed}
          notice={state.notice ? gameErrorText(state.notice.code) : null}
          onDismissNotice={actions.dismiss}
        />
      )
    case 'searching':
      return <Searching onCancel={actions.cancelSearch} />
    case 'chatting':
      return <ChatRoom state={state} actions={actions} />
    default:
      // Placeholders until their screens land: vote and reveal (FE-04), errors (FE-06).
      return (
        <main className="screen">
          <header>
            <Wordmark />
          </header>
          {state.phase === 'voting' && state.roundEnd ? <RoundEndNotice reason={state.roundEnd.reason} /> : null}
          <p>
            {state.phase === 'error' && state.error ? gameErrorText(state.error.code) : `Phase: ${state.phase}`}
          </p>
          {state.phase === 'voting' ? (
            <div className="screen-footer">
              <button type="button" className="primary-button" onClick={() => actions.guess('human')}>
                Human
              </button>
              <button type="button" className="primary-button" onClick={() => actions.guess('ai')}>
                AI
              </button>
            </div>
          ) : null}
          {state.phase === 'revealed' || state.phase === 'error' ? (
            <div className="screen-footer">
              <button type="button" className="primary-button" onClick={() => actions.find(ageConfirmed)}>
                Play again
              </button>
              {state.phase === 'error' ? (
                <button type="button" className="text-button" onClick={actions.dismiss}>
                  Back
                </button>
              ) : null}
            </div>
          ) : null}
        </main>
      )
  }
}
