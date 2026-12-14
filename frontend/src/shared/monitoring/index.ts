// Error tracking for the browser (OPS-12). Nothing is loaded unless GET /api/monitor says the server has a frontend
// Sentry project configured; then the SDK is fetched as a separate chunk. Events go to our own /api/monitor (a
// tunnel), never to a third party, so the CSP stays 'self'. See docs/monitoring.md for what is sent.

export interface MonitorConfig {
  dsn: string
  tunnel: string
  environment: string
  release: string
  tracesSampleRate: number
}

type Report = (error: unknown, componentStack?: string) => void

const MAX_PENDING = 10

let state: 'idle' | 'starting' | 'on' | 'off' = 'idle'
let report: Report | null = null
let pending: [unknown, string | undefined][] = []

function isConfig(v: unknown): v is MonitorConfig {
  if (typeof v !== 'object' || v === null) return false
  const c = v as Record<string, unknown>
  return (
    typeof c.dsn === 'string' &&
    typeof c.tunnel === 'string' &&
    c.tunnel.startsWith('/') &&
    typeof c.environment === 'string' &&
    typeof c.release === 'string' &&
    typeof c.tracesSampleRate === 'number'
  )
}

/**
 * Starts error tracking once. Resolves to whether it is on. Never throws: monitoring must not break the game.
 * `load` is the SDK chunk; tests pass a fake.
 */
export async function startMonitoring(
  fetchImpl: typeof fetch = fetch,
  load: () => Promise<{ start: (c: MonitorConfig) => Report }> = () => import('./sentry'),
): Promise<boolean> {
  if (state !== 'idle') return state === 'on'
  state = 'starting'
  try {
    const res = await fetchImpl('/api/monitor', { headers: { Accept: 'application/json' } })
    const config: unknown = res.ok ? await res.json() : null
    if (!isConfig(config)) return off()
    report = (await load()).start(config)
    state = 'on'
    for (const [error, stack] of pending) report(error, stack)
    pending = []
    return true
  } catch {
    return off()
  }
}

function off(): false {
  state = 'off'
  pending = []
  return false
}

/** Reports an error caught by a React error boundary. Queued while monitoring starts; dropped when it's off. */
export function reportError(error: unknown, componentStack?: string): void {
  if (report) report(error, componentStack)
  else if (state !== 'off' && pending.length < MAX_PENDING) pending.push([error, componentStack])
}

/** Tests only: back to the initial state. */
export function resetMonitoringForTests(): void {
  state = 'idle'
  report = null
  pending = []
}
