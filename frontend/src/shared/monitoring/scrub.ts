import type { Breadcrumb, Event } from '@sentry/react'

// Privacy filters for browser events (OPS-12). The server's tunnel (backend/internal/obs/tunnel.go) applies the same
// rules again before anything reaches Sentry; these keep the data out of the request in the first place.

const QUOTED = /"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|`[^`]*`/g

/** Replaces every quoted string: `JSON.parse` errors and the like quote the input, which could be chat text. */
export function redactQuoted(s: string): string {
  return s.replace(QUOTED, '"[redacted]"')
}

/** Drops the query string and fragment (and any credentials) of an absolute or relative URL. */
export function stripQuery(url: string): string {
  const cut = url.search(/[?#]/)
  const bare = cut === -1 ? url : url.slice(0, cut)
  return bare.replace(/^([a-z][a-z0-9+.-]*:\/\/)[^/@]*@/i, '$1')
}

/** beforeBreadcrumb: no console breadcrumbs (they could print anything), and no text or query strings in the rest. */
export function scrubBreadcrumb(b: Breadcrumb): Breadcrumb | null {
  if (b.category === 'console') return null
  const out: Breadcrumb = { ...b }
  if (out.message) out.message = redactQuoted(out.message)
  if (out.data) {
    const data: Record<string, unknown> = {}
    for (const k of ['method', 'status_code'] as const) if (k in out.data) data[k] = out.data[k]
    for (const k of ['url', 'from', 'to'] as const) {
      const v = out.data[k]
      if (typeof v === 'string') data[k] = stripQuery(v)
    }
    out.data = data
  }
  return out
}

/** beforeSend / beforeSendTransaction: no user, no headers but User-Agent, no query strings, no quoted text. */
export function scrubEvent<E extends Event>(event: E): E {
  delete event.user
  delete event.extra
  if (event.request) {
    const ua = event.request.headers?.['User-Agent']
    event.request = {
      ...(event.request.url ? { url: stripQuery(event.request.url) } : {}),
      ...(ua ? { headers: { 'User-Agent': ua } } : {}),
    }
  }
  if (event.message) event.message = redactQuoted(event.message)
  for (const ex of event.exception?.values ?? []) if (ex.value) ex.value = redactQuoted(ex.value)
  if (event.breadcrumbs) {
    event.breadcrumbs = event.breadcrumbs.map(scrubBreadcrumb).filter((b): b is Breadcrumb => b !== null)
  }
  if (event.transaction) event.transaction = stripQuery(event.transaction)
  return event
}
