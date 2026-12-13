// GET /api/stats for dev and tests, typed from the schema. Dev picks a variant with `?stats=empty|error`.
import { HttpResponse, http } from 'msw'
import type { StatsResponse } from '../shared/protocol/types'

export const statsVariants = ['full', 'empty', 'error'] as const
export type StatsVariant = (typeof statsVariants)[number]

/** The schema's example. */
export const sampleStats: StatsResponse = {
  updatedAt: 1797184800000,
  accuracy: { rate: 0.61, n: 1240 },
  accuracyByPartner: { human: { rate: 0.66, n: 610 }, ai: { rate: 0.56, n: 630 } },
  aiShare: { rate: 0.5, n: 1415 },
  models: [
    { model: 'deepseek-v4.1-flash', promptVersion: 'partner.v2', fooledRate: 0.46, n: 341 },
    { model: 'claude-haiku-5-5', promptVersion: 'partner.v2', fooledRate: 0.41, n: 289 },
  ],
}

export const emptyStats: StatsResponse = {
  updatedAt: 1797184800000,
  accuracy: { rate: null, n: 0 },
  accuracyByPartner: { human: { rate: null, n: 0 }, ai: { rate: null, n: 0 } },
  aiShare: { rate: null, n: 0 },
  models: [],
}

export function statsHandler(variant: StatsVariant = 'full') {
  return http.get('*/api/stats', () => {
    if (variant === 'error') return new HttpResponse(null, { status: 503 })
    return HttpResponse.json<StatsResponse>(variant === 'empty' ? emptyStats : sampleStats)
  })
}

export function statsVariantFromLocation(): StatsVariant {
  const v = new URLSearchParams(location.search).get('stats')
  return (statsVariants as readonly string[]).includes(v ?? '') ? (v as StatsVariant) : 'full'
}
