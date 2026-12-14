import { useLayoutEffect, useRef } from 'react'
import type { ChatEntry } from '../game/gameReducer'
import { errorMessage } from '../../shared/protocol/messages'

/** Pixels from the bottom that still count as "reading the latest". */
const STICK_PX = 48

export interface MessageListProps {
  messages: ChatEntry[]
  partnerTyping: boolean
  /** Own messages pending longer than the ack timeout. */
  failed: ReadonlySet<string>
  onRetry: (clientMsgId: string) => void
  /** Visual viewport height, so opening or closing a phone keyboard keeps the latest message in view. */
  viewportHeight?: number | undefined
}

function OwnStatus({ entry, failed, onRetry }: { entry: Extract<ChatEntry, { from: 'me' }>; failed: boolean; onRetry: (id: string) => void }) {
  if (entry.status === 'rejected') {
    return <p className="bubble-status small">{errorMessage(entry.code ?? 'protocol.invalid')}</p>
  }
  if (entry.status === 'pending' && failed) {
    return (
      <p className="bubble-status small">
        Not delivered.{' '}
        <button type="button" className="text-button inline" onClick={() => onRetry(entry.clientMsgId)}>
          Try again
        </button>
      </p>
    )
  }
  return null
}

/** The conversation. Follows new messages unless the player has scrolled up to read. */
export function MessageList({ messages, partnerTyping, failed, onRetry, viewportHeight }: MessageListProps) {
  const listRef = useRef<HTMLOListElement>(null)
  const atBottom = useRef(true)

  useLayoutEffect(() => {
    const el = listRef.current
    if (el && atBottom.current) el.scrollTop = el.scrollHeight
  }, [messages, partnerTyping, viewportHeight])

  return (
    <ol
      ref={listRef}
      className="messages"
      aria-label="Conversation"
      aria-live="polite"
      onScroll={(e) => {
        const el = e.currentTarget
        atBottom.current = el.scrollHeight - el.scrollTop - el.clientHeight <= STICK_PX
      }}
    >
      {messages.map((m) =>
        m.from === 'partner' ? (
          <li key={`p-${m.id}`} className="bubble partner">
            {m.text}
          </li>
        ) : (
          <li key={`m-${m.clientMsgId}`} className={`own-message ${m.status}${m.status === 'pending' && failed.has(m.clientMsgId) ? ' failed' : ''}`}>
            <span className="bubble own">
              {m.text}
              {m.status === 'pending' ? <span className="visually-hidden"> (sending)</span> : null}
            </span>
            <OwnStatus entry={m} failed={failed.has(m.clientMsgId)} onRetry={onRetry} />
          </li>
        ),
      )}
      {partnerTyping ? (
        <li className="bubble partner typing" aria-label="Partner is typing">
          <span />
          <span />
          <span />
        </li>
      ) : null}
    </ol>
  )
}
