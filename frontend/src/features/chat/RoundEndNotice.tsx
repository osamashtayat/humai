import type { RoundEndReason } from '../../shared/protocol/types'
import { Notice } from '../../shared/ui/Notice'

/** Why the chat closed, for the vote screen. Only a partner leaving needs saying. */
export function RoundEndNotice({ reason }: { reason: RoundEndReason }) {
  return reason === 'partner_left' ? <Notice>Your partner left the chat.</Notice> : null
}
