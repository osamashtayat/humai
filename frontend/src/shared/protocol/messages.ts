// The player-facing text for every protocol error code, copied from the table in docs/protocol.md ("Error codes").
// messages.test.ts fails if the two drift apart. The UI shows these, never anything the server sends as text.
import type { ErrorCode } from './types'

export const errorMessages: Record<ErrorCode, string> = {
  'server.busy': 'Lots of people are playing right now. Try again in a moment.',
  'server.ai_capacity': "We're busy right now. Try again in a minute.",
  'rate.limited': "You're going a bit fast. Take a short break and try again.",
  'protocol.invalid': 'Something went wrong. Please refresh the page.',
  'session.expired': 'Your chat ended while you were away.',
  'chat.blocked_content': "That message can't be sent.",
  'chat.too_fast': 'Slow down a little.',
  'chat.too_long': 'That message is too long.',
  'chat.not_english': 'English only, please.',
  'vote.too_early': 'You can guess after 45 seconds and two messages each.',
  'vote.already_cast': "You've already voted.",
  'leave.too_early': 'You can skip after 45 seconds.',
  'report.window_closed': "It's too late to report this chat.",
  'age.not_confirmed': "Please confirm you're 18 or older to play.",
}

/** Text for a code; a code this build doesn't know gets the generic line rather than anything raw. */
export function errorMessage(code: string): string {
  return Object.hasOwn(errorMessages, code) ? errorMessages[code as ErrorCode] : errorMessages['protocol.invalid']
}
