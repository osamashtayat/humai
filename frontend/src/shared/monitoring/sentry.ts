import * as Sentry from '@sentry/react'
import type { MonitorConfig } from './index'
import { redactQuoted, scrubBreadcrumb, scrubEvent } from './scrub'

// Loaded on demand by ./index.ts, in its own chunk, only when the server says error tracking is on.

/** Starts the Sentry SDK with OPS-12's privacy settings and returns the function that reports a caught error. */
export function start(config: MonitorConfig): (error: unknown, componentStack?: string) => void {
  Sentry.init({
    dsn: config.dsn,
    // Same origin: the browser never connects to Sentry. The server forwards (and scrubs again).
    tunnel: config.tunnel,
    environment: config.environment,
    release: config.release,
    // SDK 11 replaced sendDefaultPii with this. Nothing about the player: no user fields, cookies, bodies or query
    // strings; of the headers only User-Agent (for the browser and OS on an issue).
    dataCollection: {
      userInfo: false,
      cookies: false,
      httpHeaders: { request: { allow: ['User-Agent'] }, response: false },
      httpBodies: [],
      urlQueryParams: false,
    },
    integrations: [
      // Errors (default integrations) plus page-load and fetch timing. No Session Replay: it records the screen,
      // chat included. No console capture.
      Sentry.browserTracingIntegration(),
    ],
    tracesSampleRate: config.tracesSampleRate,
    // Trace headers only to our own API, never elsewhere.
    tracePropagationTargets: [/^\/api\//],
    beforeBreadcrumb: (b) => scrubBreadcrumb(b),
    beforeSend: (e) => scrubEvent(e),
    beforeSendTransaction: (e) => scrubEvent(e),
    beforeSendLog: (log) => ({ ...log, message: redactQuoted(String(log.message)) }),
  })
  return (error, componentStack) => {
    // Never props or state: they can hold player text. The component stack is component names only.
    Sentry.captureReactException(error, { componentStack: componentStack ?? '' })
  }
}
