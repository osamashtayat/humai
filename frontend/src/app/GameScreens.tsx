import { ChatRoom, RoundEndNotice } from '../features/chat'
import { ConnectionNotice } from '../features/game/ConnectionNotice'
import { ErrorScreen } from '../features/game/ErrorScreen'
import { gameErrorText, landingNoticeText } from '../features/game/errorText'
import type { GameState } from '../features/game/gameReducer'
import type { GameActions } from '../features/game/useGame'
import { Landing } from '../features/landing'
import { Searching } from '../features/searching'
import { Notice } from '../shared/ui/Notice'
import { Wordmark } from '../shared/ui/Wordmark'

export interface GameScreensProps {
  state: GameState
  actions: GameActions
  ageConfirmed: boolean
  onAgeConfirmedChange: (confirmed: boolean) => void
  now?: () => number
}

/** One screen per phase (plan §1.3), from the reducer's state alone. */
export function GameScreens({ state, actions, ageConfirmed, onAgeConfirmedChange, now }: GameScreensProps) {
  const notice = state.notice ? gameErrorText(state.notice.code) : null
  switch (state.phase) {
    case 'landing':
      return (
        <Landing
          onFind={actions.find}
          ageConfirmed={ageConfirmed}
          onAgeConfirmedChange={onAgeConfirmedChange}
          notice={state.notice ? landingNoticeText(state.notice.code) : null}
          onDismissNotice={actions.dismiss}
        />
      )
    case 'searching':
      return (
        <Searching
          onCancel={actions.cancelSearch}
          notice={
            <>
              <ConnectionNotice connection={state.connection} />
              {notice ? <Notice onDismiss={actions.dismiss}>{notice}</Notice> : null}
            </>
          }
        />
      )
    case 'chatting':
      return <ChatRoom state={state} actions={actions} {...(now ? { now } : {})} />
    case 'error':
      return (
        <ErrorScreen
          code={state.error?.code ?? 'protocol.invalid'}
          retryAfterSec={state.error?.retryAfterSec}
          onRetry={() => actions.find(ageConfirmed)}
          onBack={actions.dismiss}
          {...(now ? { now } : {})}
        />
      )
    default:
      // Placeholders until FE-04 builds the vote and reveal screens.
      return (
        <main className="screen">
          <header>
            <Wordmark />
          </header>
          <ConnectionNotice connection={state.connection} />
          {state.phase === 'voting' && state.roundEnd ? <RoundEndNotice reason={state.roundEnd.reason} /> : null}
          {notice ? <Notice onDismiss={actions.dismiss}>{notice}</Notice> : null}
          <p>{`Phase: ${state.phase}`}</p>
          {state.phase === 'voting' ? (
            <div className="screen-footer">
              <button type="button" className="primary-button" onClick={() => actions.guess('human')}>
                Human
              </button>
              <button type="button" className="primary-button" onClick={() => actions.guess('ai')}>
                AI
              </button>
            </div>
          ) : (
            <div className="screen-footer">
              <button type="button" className="primary-button" onClick={() => actions.find(ageConfirmed)}>
                Play again
              </button>
            </div>
          )}
        </main>
      )
  }
}
