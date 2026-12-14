import { formatCount, formatRate, fooledRate } from './format'
import { useStats } from './useStats'
import { showFooledRate } from './visibility'
import type { Rate } from '../../shared/protocol/types'

function Row({ label, rate, note }: { label: string; rate: Rate; note?: string }) {
  const value = formatRate(rate)
  return (
    <div className="stats-row">
      <dt>{label}</dt>
      <dd>
        {value ?? '–'}
        <span className="muted"> {value ? `${formatCount(rate.n)} rounds` : 'no rounds yet'}</span>
        {note ? <span className="muted"> · {note}</span> : null}
      </dd>
    </div>
  )
}

/** The fuller numbers, reachable from the reveal (FE-04 links it): accuracy, how often the AI fools people, the real AI share (D1). */
export function StatsPanel() {
  const { status, data, retry } = useStats()

  if (!data) {
    if (status === 'loading') {
      return (
        <section className="stats-panel" aria-label="Stats" aria-busy="true">
          <p className="muted">Loading stats…</p>
        </section>
      )
    }
    return (
      <section className="stats-panel" aria-label="Stats">
        <p>Stats aren't available right now.</p>
        <button type="button" onClick={retry}>
          Try again
        </button>
      </section>
    )
  }

  if (data.accuracy.n === 0 && data.aiShare.n === 0) {
    return (
      <section className="stats-panel" aria-label="Stats">
        <p className="muted">No rounds played yet. The numbers appear once people have played.</p>
      </section>
    )
  }

  const showFooled = showFooledRate(data.accuracyByPartner.ai)

  return (
    <section className="stats-panel" aria-label="Stats">
      <dl>
        <Row label="Players guess right" rate={data.accuracy} />
        <Row label="…when the partner was human" rate={data.accuracyByPartner.human} />
        <Row label="…when the partner was AI" rate={data.accuracyByPartner.ai} />
        {showFooled ? <Row label="The AI fooled players" rate={fooledRate(data.accuracyByPartner.ai)} /> : null}
        <Row label="Partners who were AI" rate={data.aiShare} note="the real mix, about half by design" />
      </dl>
      {showFooled && data.models.length > 0 ? (
        <table className="stats-models">
          <caption>How often each AI model fooled players</caption>
          <thead>
            <tr>
              <th scope="col">Model</th>
              <th scope="col">Prompt</th>
              <th scope="col">Fooled</th>
              <th scope="col">Rounds</th>
            </tr>
          </thead>
          <tbody>
            {data.models.map((m) => (
              <tr key={`${m.model}/${m.promptVersion}`}>
                <td>{m.model}</td>
                <td>{m.promptVersion}</td>
                <td>{formatRate(m.fooledRate)}</td>
                <td>{formatCount(m.n)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
      {status === 'error' ? <p className="muted">Couldn't refresh; showing the last numbers.</p> : null}
    </section>
  )
}
