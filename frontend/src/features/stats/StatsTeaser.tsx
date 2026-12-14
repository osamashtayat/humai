import { formatCount, formatRate, fooledRate } from './format'
import { useStats } from './useStats'
import { showFooledRate } from './visibility'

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
  const ai = data.accuracyByPartner.ai
  const fooled = showFooledRate(ai) ? formatRate(fooledRate(ai)) : null
  const accuracy = formatRate(data.accuracy)
  if (!accuracy) {
    return <p className="stats-teaser muted">No rounds played yet. Be one of the first.</p>
  }
  return (
    <p className="stats-teaser muted">
      {fooled ? (
        <>
          The AI fooled players <strong>{fooled}</strong> of the time.{' '}
        </>
      ) : null}
      Players guess right {accuracy} overall, over {formatCount(data.accuracy.n)} rounds.
    </p>
  )
}
