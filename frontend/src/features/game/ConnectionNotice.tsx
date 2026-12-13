import { Notice } from '../../shared/ui/Notice'
import type { GameState } from './gameReducer'

/** "Reconnecting…" while the socket resumes inside the grace window (FE-01); the end state comes from the reducer. */
export function ConnectionNotice({ connection }: Pick<GameState, 'connection'>) {
  return connection === 'reconnecting' ? <Notice>Reconnecting…</Notice> : null
}
