import type { Rate } from '../../shared/protocol/types'

const percent = new Intl.NumberFormat('en', { style: 'percent', maximumFractionDigits: 0 })
const count = new Intl.NumberFormat('en')

/** "61%", or null when there's no data for it yet. */
export function formatRate(rate: Rate | number | null): string | null {
  const value = typeof rate === 'object' && rate !== null ? rate.rate : rate
  return value === null ? null : percent.format(value)
}

export function formatCount(n: number): string {
  return count.format(n)
}

/**
 * How often players took the AI for a human: the share of voted AI rounds guessed wrong. Same definition as the
 * per-model `fooledRate` in docs/protocol.md (votes only, D12).
 */
export function fooledRate(aiAccuracy: Rate): Rate {
  return { rate: aiAccuracy.rate === null ? null : 1 - aiAccuracy.rate, n: aiAccuracy.n }
}
