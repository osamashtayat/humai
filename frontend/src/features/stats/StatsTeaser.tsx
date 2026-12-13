import { formatCount, formatRate, fooledRate } from './format'
import { useStats } from './useStats'

/** One line for the landing page. Quiet on errors: the game works without it. */
export function StatsTeaser() {
  const { status, data } = useStats()
  if (!data) {
    return status === 'loading' ? (
      <p className="stats-teaser muted" aria-busy="true">
        Loading stats…
      </p>
    ) : null
  }
  const fooled = formatRate(fooledRate(data.accuracyByPartner.ai))
  const accuracy = formatRate(data.accuracy)
  if (!fooled || !accuracy) {
    return <p className="stats-teaser muted">No rounds played yet. Be one of the first.</p>
  }
  return (
    <p className="stats-teaser muted">
      The AI fooled players <strong>{fooled}</strong> of the time. Players guess right {accuracy} overall, over{' '}
      {formatCount(data.accuracy.n)} rounds.
    </p>
  )
}
