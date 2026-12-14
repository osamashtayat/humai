import { Notice } from '../../shared/ui/Notice'
import { Wordmark } from '../../shared/ui/Wordmark'
import { type GameState, canLeave, canRequestVote, chatRemainingMs, isUndelivered } from '../game/gameReducer'
import { ConnectionNotice } from '../game/ConnectionNotice'
import { gameErrorText } from '../game/errorText'
import type { GameActions } from '../game/useGame'
import { useNow } from '../game/useNow'
import { Composer } from './Composer'
import { MessageList } from './MessageList'
import { Timer } from './Timer'
import { useViewportHeight } from './useViewportHeight'
import './chat.css'

/** The chat lasts two minutes (plan §2); only the bar's scale uses this, the clock comes from `endsAt`. */
export const ROUND_MS = 120_000
/** An own message with no ack after this long shows as not delivered, with a retry. */
export const ACK_TIMEOUT_MS = 10_000

export interface ChatRoomProps {
  state: GameState
  actions: GameActions
  now?: () => number
  ackTimeoutMs?: number
  /** Opens the report sheet (D6); the caller shows it. */
  onReport?: () => void
}

/** Step 3 (spec §2): the two-minute chat, the early guess (D2, D11) and skip (D13). */
export function ChatRoom({ state, actions, now = Date.now, ackTimeoutMs = ACK_TIMEOUT_MS, onReport }: ChatRoomProps) {
  const clientNow = useNow(250, now)
  const viewportHeight = useViewportHeight()

  // Only while connected: a dropped socket resends pending messages itself when it comes back (FE-01).
  const failed = new Set<string>()
  for (const m of state.connection === 'open' ? state.messages : []) {
    if (m.from === 'me' && isUndelivered(m, clientNow, ackTimeoutMs)) failed.add(m.clientMsgId)
  }

  const voteReady = canRequestVote(state, clientNow)
  const skipReady = canLeave(state, clientNow)

  return (
    <main className="screen chat" style={viewportHeight ? { height: viewportHeight.height, top: viewportHeight.offsetTop } : undefined}>
      <Timer remainingMs={chatRemainingMs(state, clientNow)} totalMs={ROUND_MS} />
      <header className="chat-header">
        <Wordmark />
      </header>
      <ConnectionNotice connection={state.connection} />
      {state.partnerDeciding ? <Notice>Your partner is ready to guess. You can keep chatting.</Notice> : null}
      {state.notice ? <Notice onDismiss={actions.dismiss}>{gameErrorText(state.notice.code)}</Notice> : null}
      <p className="chat-subline small">
        <span>
          You are talking to <em>someone.</em>
        </span>
        <span className="muted">May be an AI, even if they say they're not · English chat</span>
      </p>
      <MessageList
        messages={state.messages}
        partnerTyping={state.partnerTyping}
        failed={failed}
        onRetry={(id) => actions.retryMessage(id)}
        viewportHeight={viewportHeight?.height}
      />
      <footer className="chat-footer">
        <div className="chat-actions">
          <div className="guess">
            <button
              type="button"
              className="outline-button"
              disabled={!voteReady}
              aria-describedby={voteReady ? undefined : 'guess-hint'}
              onClick={() => actions.requestVote()}
            >
              I'm ready to guess
            </button>
            {voteReady ? null : (
              <p id="guess-hint" className="small muted">
                Unlocks after 0:45 and two messages each
              </p>
            )}
          </div>
          {onReport ? (
            <button type="button" className="text-button" onClick={onReport}>
              Report
            </button>
          ) : null}
          <button
            type="button"
            className="text-button"
            disabled={!skipReady}
            title={skipReady ? undefined : 'Unlocks after 0:45'}
            onClick={() => actions.leave()}
          >
            Skip
          </button>
        </div>
        <Composer onSend={actions.sendMessage} onTyping={actions.setTyping} />
      </footer>
    </main>
  )
}
