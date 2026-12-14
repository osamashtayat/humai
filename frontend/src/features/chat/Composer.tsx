import { type FormEvent, useEffect, useRef, useState } from 'react'
import type { TypingState } from '../../shared/protocol/types'
import { errorMessages } from '../../shared/protocol/messages'
import { MAX_TEXT_BYTES, type TextProblem, hasNonLatinLetters, textBytes } from '../game/limits'

/** Typing stops this long after the last key (plan §2). */
export const TYPING_IDLE_MS = 2_000
/** The byte counter appears once this share of the limit is used (design.md §3). */
const COUNTER_FROM = 0.8

export interface ComposerProps {
  onSend: (text: string) => TextProblem | null
  onTyping: (state: TypingState) => void
  disabled?: boolean
}

/**
 * Text box and send button: the 512-byte limit counted in UTF-8 after NFC, the English-only note (BE-21) as soon as a
 * non-Latin letter is typed, and throttled typing events.
 */
export function Composer({ onSend, onTyping, disabled = false }: ComposerProps) {
  const [text, setText] = useState('')
  const [problem, setProblem] = useState<TextProblem | null>(null)
  const inputRef = useRef<HTMLInputElement>(null)
  const typing = useRef(false)
  const idle = useRef<ReturnType<typeof setTimeout> | null>(null)
  // The latest callback, so the unmount cleanup below can stop typing without re-running on every render.
  const onTypingRef = useRef(onTyping)
  useEffect(() => {
    onTypingRef.current = onTyping
  })

  const stopTyping = () => {
    if (idle.current !== null) clearTimeout(idle.current)
    idle.current = null
    if (typing.current) {
      typing.current = false
      onTypingRef.current('stop')
    }
  }

  // On unmount only clear the timer: the round is over, and the server resets typing at round end itself.
  useEffect(
    () => () => {
      if (idle.current !== null) clearTimeout(idle.current)
    },
    [],
  )

  const bytes = textBytes(text)
  const over = bytes > MAX_TEXT_BYTES
  const notEnglish = problem === 'not_english' || hasNonLatinLetters(text)

  const change = (value: string) => {
    setText(value)
    setProblem(null)
    if (value === '') {
      stopTyping()
      return
    }
    // One `start` per burst of typing; `stop` after 2 s without a key.
    if (!typing.current) {
      typing.current = true
      onTyping('start')
    }
    if (idle.current !== null) clearTimeout(idle.current)
    idle.current = setTimeout(stopTyping, TYPING_IDLE_MS)
  }

  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (disabled) return
    const result = onSend(text)
    if (result) {
      setProblem(result)
      inputRef.current?.focus({ preventScroll: true })
      return
    }
    stopTyping()
    setText('')
    // Keep the soft keyboard open on phones instead of losing focus when the send button turns disabled.
    inputRef.current?.focus({ preventScroll: true })
  }

  return (
    <form className="composer" onSubmit={submit}>
      <div className="composer-row">
        <label className="visually-hidden" htmlFor="composer-input">
          Message
        </label>
        <input
          ref={inputRef}
          id="composer-input"
          className="composer-input"
          type="text"
          autoComplete="off"
          enterKeyHint="send"
          value={text}
          disabled={disabled}
          aria-invalid={over || problem === 'too_long' || notEnglish}
          onChange={(e) => change(e.target.value)}
        />
        <button
          type="submit"
          className="send-button"
          aria-label="Send"
          disabled={disabled || text.trim() === ''}
          // Keep focus in the input on pointer press so tapping Send doesn't bounce the phone keyboard shut.
          onMouseDown={(e) => e.preventDefault()}
        >
          <svg width="20" height="20" viewBox="0 0 20 20" aria-hidden="true" fill="none" stroke="currentColor" strokeWidth="2">
            <path d="M10 16V4M4 10l6-6 6 6" />
          </svg>
        </button>
      </div>
      {bytes >= MAX_TEXT_BYTES * COUNTER_FROM ? (
        <p className="small byte-counter" aria-live="polite">
          {bytes} / {MAX_TEXT_BYTES}
        </p>
      ) : null}
      {problem === 'too_long' || over ? (
        <p className="small composer-problem" role="alert">
          {errorMessages['chat.too_long']}
        </p>
      ) : notEnglish ? (
        <p className="small composer-problem" role="alert">
          {errorMessages['chat.not_english']}
        </p>
      ) : null}
    </form>
  )
}
