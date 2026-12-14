import type { Rate } from '../../shared/protocol/types'

/**
 * Master switch for every public number (FE-10): the landing stats line, the reveal's "Players guess right X%" line and
 * its "See the numbers" panel. Off at launch because a handful of rounds makes the numbers meaningless. Set true to bring
 * them all back; the fooled rate then still waits for FOOLED_RATE_MIN_ROUNDS. GET /api/stats is unchanged either way.
 */
export const PUBLIC_STATS: boolean = false

/**
 * The "AI fooled players X%" numbers (landing teaser, reveal panel row and per-model table) stay hidden until this many
 * AI rounds have a vote: with few players the rate swings too much to mean anything (FE-09). They come back on their own
 * once enough people have played. Set 0 to show them now. GET /api/stats is unchanged either way.
 */
export const FOOLED_RATE_MIN_ROUNDS: number = 1000

/** Whether the fooled rate has enough voted AI rounds behind it to show. */
export function showFooledRate(aiAccuracy: Rate): boolean {
  return aiAccuracy.n >= FOOLED_RATE_MIN_ROUNDS
}
