# HUMAI frontend

Vite + React + TypeScript (`strict`). Node 22 (`.nvmrc`).

```bash
npm ci
npm run dev                  # http://localhost:5173 with MSW playing the server (no backend needed)
VITE_MOCKS=off npm run dev   # real Go server: Vite proxies /ws and /api to $HUMAI_BACKEND (default http://localhost:8080)
npm run typecheck
npm run lint                 # includes the guards: WebSocket only in src/shared/socket/, no mock imports in app code
npm test                     # Vitest + Testing Library; MSW intercepts WebSocket and fetch
npm run build && npm run check:dist   # production build; fails if mock code or third-party references got in
npm run protocol:types       # regenerate src/shared/protocol/types.ts from contracts/protocol.schema.json
npm run protocol:check       # CI drift check (passes with a note until BE-01 adds the schema)
```

## Layout (plan §1.2, §1.3)

| Folder | What lives there |
|---|---|
| `src/app/` | `App`, providers, error boundary |
| `src/shared/protocol/` | generated protocol types (never hand-edited) and error-code texts |
| `src/shared/socket/` | `useGameSocket`: the only code that touches `WebSocket` |
| `src/shared/ui/` | `tokens.css` and small components (Button, Bubble, TypingDots, Countdown…) |
| `src/features/<phase>/` | `game` (reducer, `useGame`, `GamePage`), `landing`, `searching`, `chat`, `vote`, `reveal`, `stats` |
| `src/mocks/` | MSW handlers (dev + Vitest); never imported by app code |
| `src/test/` | Vitest setup |

## Mocks never ship

The dev bootstrap in `src/main.tsx` loads MSW (through the `msw/vite` plugin's `virtual:msw`) behind
`import.meta.env.DEV`, so production builds drop it, and the plugin only serves `mockServiceWorker.js` from the dev
server. ESLint stops app code importing `msw` or `src/mocks`, and `npm run check:dist` fails the build in CI if any of
it appears in `dist/`.

## No third-party requests

No CDNs, web fonts from other origins, analytics or trackers. Fonts are self-hosted (FE-08). Production builds carry a
Content-Security-Policy meta tag that only allows the page's own origin, and `check:dist` rejects references to other
origins in the built HTML and CSS.
