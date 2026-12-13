import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { App } from './app/App';
import './shared/ui/tokens.css';

// Dev only: MSW plays the server unless VITE_MOCKS=off, in which case Vite proxies /ws and /api to the Go server.
// The import.meta.env.DEV guard is what keeps every byte of mock code out of production builds
// (`npm run check:dist` verifies it).
async function enableMocking(): Promise<void> {
  if (!import.meta.env.DEV || import.meta.env.VITE_MOCKS === 'off') return;
  const { network } = await import('virtual:msw');
  const { handlers } = await import('./mocks/handlers');
  network.configure({ handlers });
  await network.enable();
}

await enableMocking();

const root = document.getElementById('root');
if (!root) throw new Error('missing #root element');
createRoot(root).render(
  <StrictMode>
    <App />
  </StrictMode>,
);
