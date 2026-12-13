import { useEffect, useState } from 'react'

/** The client clock, re-read every `intervalMs` while mounted, for countdowns. Pass `null` to stop ticking. */
export function useNow(intervalMs: number | null = 250, now: () => number = Date.now): number {
  const [value, setValue] = useState(now)
  useEffect(() => {
    if (intervalMs === null) return
    const t = setInterval(() => setValue(now()), intervalMs)
    return () => clearInterval(t)
  }, [intervalMs, now])
  return value
}
