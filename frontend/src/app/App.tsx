import { StatsTeaser } from '../features/stats'

// Placeholder shell. FE-01/FE-02 replace the body with <GamePage> (plan §1.3); the teaser moves into <Landing>.
export function App() {
  return (
    <main className="app">
      <h1 className="wordmark">HUMAI</h1>
      <p className="muted">Two minutes. One stranger. Human or AI?</p>
      <StatsTeaser />
    </main>
  )
}
