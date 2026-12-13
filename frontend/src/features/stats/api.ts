// The only request for GET /api/stats (BE-15). Same origin: the Vite proxy in dev, Caddy in production.
import type { StatsResponse } from '../../shared/protocol/types'

export const STATS_URL = '/api/stats'

export class StatsError extends Error {}

function isRate(v: unknown): boolean {
  return (
    typeof v === 'object' &&
    v !== null &&
    'rate' in v &&
    'n' in v &&
    (v.rate === null || typeof v.rate === 'number') &&
    typeof v.n === 'number'
  )
}

/** A cheap shape check, so a broken or old server response shows the error state instead of crashing a screen. */
export function isStatsResponse(v: unknown): v is StatsResponse {
  if (typeof v !== 'object' || v === null) return false
  const s = v as Record<string, unknown>
  const byPartner = s.accuracyByPartner as Record<string, unknown> | null | undefined
  return (
    typeof s.updatedAt === 'number' &&
    isRate(s.accuracy) &&
    isRate(s.aiShare) &&
    typeof byPartner === 'object' &&
    byPartner !== null &&
    isRate(byPartner.human) &&
    isRate(byPartner.ai) &&
    Array.isArray(s.models)
  )
}

export async function fetchStats(signal?: AbortSignal): Promise<StatsResponse> {
  const res = await fetch(STATS_URL, { signal: signal ?? null, headers: { Accept: 'application/json' } })
  if (!res.ok) throw new StatsError(`stats: HTTP ${res.status}`)
  const body: unknown = await res.json()
  if (!isStatsResponse(body)) throw new StatsError('stats: unexpected response shape')
  return body
}
