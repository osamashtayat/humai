import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './app/App'
import { startMonitoring } from './shared/monitoring'
import './shared/ui/fonts.css'
import './shared/ui/tokens.css'

// Dev only: MSW answers /ws and /api unless VITE_MOCKS=off. `import.meta.env.DEV` is false in production builds,
// so Vite drops this branch and the mocks with it (scripts/check-dist.mjs verifies that).
async function startMocks(): Promise<void> {
  if (import.meta.env.DEV && import.meta.env.VITE_MOCKS !== 'off') {
    const { worker } = await import('./mocks/browser')
    await worker.start({ onUnhandledFrame: 'bypass' })
  }
}

const root = document.getElementById('root')
if (!root) throw new Error('#root is missing from index.html')

// Production only: error tracking if the server has it configured (OPS-12). Not awaited: the game never waits on it.
if (import.meta.env.PROD) void startMonitoring()

void startMocks().then(() => {
  createRoot(root).render(
    <StrictMode>
      <App />
    </StrictMode>,
  )
})
