import { Component, type ErrorInfo, type ReactNode } from 'react'
import { reportError } from '../monitoring'
import { Wordmark } from './Wordmark'
import './ui.css'

interface Props {
  children: ReactNode
  onReload?: () => void
}

/** Last resort for a render crash: a calm screen with a refresh, never a stack trace or the error's text. */
export class ErrorBoundary extends Component<Props, { failed: boolean }> {
  override state = { failed: false }

  static getDerivedStateFromError(): { failed: boolean } {
    return { failed: true }
  }

  override componentDidCatch(error: unknown, info: ErrorInfo): void {
    // The error's name and component stack only: never props or state, which can hold player text.
    if (import.meta.env.DEV) console.error('[app] render error', error instanceof Error ? error.name : 'unknown', info.componentStack)
    reportError(error, info.componentStack ?? undefined) // Sentry when it's on (OPS-12); scrubbed of quoted text
  }

  override render() {
    if (!this.state.failed) return this.props.children
    const reload = this.props.onReload ?? (() => location.reload())
    return (
      <main className="screen error-screen">
        <header>
          <Wordmark />
        </header>
        <h1 className="screen-title">Something went wrong.</h1>
        <p>Please refresh the page.</p>
        <div className="screen-footer">
          <button type="button" className="primary-button" onClick={reload}>
            Refresh
          </button>
        </div>
      </main>
    )
  }
}
