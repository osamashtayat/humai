import { ErrorBoundary } from '../shared/ui/ErrorBoundary'
import { GamePage } from './GamePage'

export function App() {
  return (
    <div className="app">
      <ErrorBoundary>
        <GamePage />
      </ErrorBoundary>
    </div>
  )
}
