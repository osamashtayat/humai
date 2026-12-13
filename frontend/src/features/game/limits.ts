// Client-side copies of the protocol limits (docs/protocol.md), checked before sending so the player sees the problem
// at once. The server enforces the same rules.
import type { ChatMessage } from '../../shared/protocol/types'

export const MAX_TEXT_BYTES = 512
export const MAX_FRAME_BYTES = 1024

const encoder = new TextEncoder()

/** Bytes of UTF-8 after NFC, the unit of the 512-byte limit. */
export function textBytes(text: string): number {
  return encoder.encode(text.normalize('NFC')).length
}

export type TextProblem = 'empty' | 'too_long' | 'not_english'

/** A letter from any script but Latin; the server's `HasNonLatinLetters` (English only, BE-21). */
const NON_LATIN_LETTER = /(?!\p{Script=Latin})\p{L}/u

/**
 * True when `text` has a letter outside the Latin script (Arabic, Cyrillic, Greek, Han…). Accented Latin letters,
 * digits, punctuation, symbols and emoji are fine. Latin-script foreign words pass: they can't be caught reliably.
 */
export function hasNonLatinLetters(text: string): boolean {
  return NON_LATIN_LETTER.test(text)
}

/** Why `text` can't be sent, or null. Escaping can push a frame past 1 KB even when the text fits, so check both. */
export function checkText(text: string, clientMsgId: string): TextProblem | null {
  const normalized = text.normalize('NFC')
  if (normalized.trim() === '') return 'empty'
  if (textBytes(normalized) > MAX_TEXT_BYTES) return 'too_long'
  if (hasNonLatinLetters(normalized)) return 'not_english'
  const frame: ChatMessage = { type: 'chat_message', clientMsgId, text: normalized }
  if (encoder.encode(JSON.stringify(frame)).length > MAX_FRAME_BYTES) return 'too_long'
  return null
}
