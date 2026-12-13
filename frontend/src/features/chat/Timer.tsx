import { formatClock } from './format'

/** The round clock (design.md §3): a bar across the top edge plus `m:ss left`. */
export function Timer({ remainingMs, totalMs }: { remainingMs: number; totalMs: number }) {
  const fraction = totalMs > 0 ? Math.min(1, Math.max(0, remainingMs / totalMs)) : 0
  return (
    <>
      <div className="timer-bar" aria-hidden="true">
        <div className="timer-bar-fill" style={{ transform: `scaleX(${fraction})` }} />
      </div>
      <p className={remainingMs < 15_000 ? 'timer timer-low' : 'timer'}>
        <span className="timer-digits">{formatClock(remainingMs)}</span> left
      </p>
    </>
  )
}
