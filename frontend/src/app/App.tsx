import { ErrorBoundary } from '../shared/ui/ErrorBoundary'
import { LegalPage, type LegalDoc } from '../features/legal'
import { GamePage } from './GamePage'

// No router: two static pages and the game. Caddy (and vite preview) serve index.html on every path.
const legalPaths: Record<string, LegalDoc> = { '/terms': 'terms', '/privacy': 'privacy' }

export function App({ path = window.location.pathname }: { path?: string }) {
  const legal = legalPaths[path.replace(/\/+$/, '')]
  return (
    <div className="app">
      <ErrorBoundary>{legal ? <LegalPage doc={legal} /> : <GamePage />}</ErrorBoundary>
    </div>
  )
}
