import { errorMessage } from '../../shared/protocol/messages'
import type { GameErrorCode, LocalErrorCode } from './gameReducer'

/** Text for the codes the client makes up itself (not in the protocol). */
export const localErrorMessages: Record<LocalErrorCode, string> = {
  'connection.lost': "The connection dropped and didn't come back in time, so the chat ended.",
  'session.afk': 'Your chat ended because this tab was in the background for too long.',
}

/** The one place the UI turns a game error code into words. Never shows server-sent text. */
export function gameErrorText(code: GameErrorCode): string {
  return Object.hasOwn(localErrorMessages, code) ? localErrorMessages[code as LocalErrorCode] : errorMessage(code)
}
