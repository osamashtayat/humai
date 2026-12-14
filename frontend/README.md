# HUMAI frontend

Vite + React + TypeScript (`strict`). Plan §1.2/§1.3 describe the shape; [docs/backlog.md](../docs/backlog.md) the tasks.

## Commands

```bash
npm ci
npm run dev              # http://localhost:5173 with MSW mocks for /ws and /api
VITE_MOCKS=off npm run dev   # no mocks: /ws and /api go to the Go server (HUMAI_BACKEND_URL, default http://localhost:8080)
npm run typecheck
npm run lint
npm test
npm run build            # also runs scripts/check-dist.mjs
npm run protocol:types   # regenerate src/shared/protocol/types.ts from contracts/protocol.schema.json
npm run protocol:check   # CI drift check (skips until BE-01 adds the schema)
```

## Layout

```
src/app/              App shell, providers, error boundary
src/shared/protocol/  generated types (never hand-edited)
src/shared/socket/    useGameSocket: the ONLY code that touches WebSocket
src/shared/ui/        tokens.css and shared components
src/features/<name>/  one folder per phase or feature (game, landing, searching, chat, vote, reveal, stats)
src/mocks/            MSW handlers: game.ts is a scripted game server (dev in the browser, Vitest in Node)
src/test/setup.ts     Vitest setup: jest-dom matchers, MSW server (no handlers; tests add theirs), cleanup
scripts/              protocol type generator, production build check
```

## The game loop (FE-01)

- `src/features/game/gameReducer.ts` is pure and the only place phases change (`landing → searching → chatting →
  voting → revealed`, plus `error`). Invalid transitions return the same state; `useGame` logs them in dev.
- `src/shared/socket/gameConnection.ts` owns the socket: resume with `{ token, lastSeq }` inside the 15 s grace
  (backoff with jitter, `visibilitychange` / `online` / silent-drop watchdog), dedup by `seq`, re-sending un-acked
  messages, token + `lastSeq` in `sessionStorage`. `useGameSocket` wraps it for React.
- `src/features/game/useGame.ts` joins the two and exposes the intents (`find`, `sendMessage`, `requestVote`, `leave`,
  `guess`, `report`…). It ends the session after 30 s in a hidden tab during the chat (D13), and keeps the round's
  timing (never message text) in `sessionStorage` so a reload resumes.
- **Mock partners in dev:** `npm run dev` then open `/?mock=<scenario>` (remembered): `human` (default, chatty), `bot`
  (quick), `partner_leaves`, `partner_decides`, `busy`, `rejects`. The mock plays real timings (45 s, 2 min, 20 s).

## Stats (FE-05)

`src/features/stats/`: `useStats` is the only request to `GET /api/stats`. It keeps one shared cache, refreshes at
most every 30 s, and keeps the last numbers if a refresh fails. `StatsTeaser` (landing) and `StatsPanel` (reachable
from the reveal) use it. In dev, `?stats=empty` or `?stats=error` switches the mock response.

## Error tracking (OPS-12)

`src/shared/monitoring/`: in production `main.tsx` calls `startMonitoring()`, which asks `GET /api/monitor`. On 404
(the default) nothing more happens. Otherwise it loads the Sentry SDK as its own chunk (`assets/sentry-*.js`) and sends
events to the same-origin tunnel, never to Sentry directly. `scrub.ts` removes the user, headers, query strings,
console breadcrumbs and quoted text; the server scrubs again. The error boundary reports render crashes through
`reportError`. What is sent: [docs/monitoring.md](../docs/monitoring.md#error-tracking-sentry).

## Rules the tooling enforces

- **WebSocket only in `src/shared/socket/`** (and `src/mocks/`): ESLint `no-restricted-globals` / `-properties`.
- **No mock code in production.** `msw` and `src/mocks/` may only be imported from mocks, tests and the dev-only branch
  of `main.tsx` (ESLint). The MSW worker script is served by the `msw/vite` plugin to the dev server only.
  `scripts/check-dist.mjs` fails the build if anything from MSW reaches `dist/`.
- **No third-party requests.** No CDN fonts, analytics or trackers. The same check fails the build on any absolute
  URL in `dist/` outside a short allowlist of library strings that are never fetched (React's error-docs link, XML
  namespaces, a Sentry docs link in a console warning). Fonts are self-hosted from `@fontsource` (Latin subset, `src/shared/ui/fonts.css`).
- **Size budget.** The same check fails the build over 100 KB of gzipped JS, 15 KB of gzipped CSS or 160 KB of woff2
  fonts. The lazily loaded Sentry chunk is counted apart, against 64 KB gzipped.
- **Protocol types are generated.** Change `contracts/protocol.schema.json` (a backend task), then run
  `npm run protocol:types`. CI fails on drift.
- **Design tokens** live in `src/shared/ui/tokens.css`, with the values from [docs/design.md](../docs/design.md).
  Components use the variables, never raw colours or sizes. All motion stops under `prefers-reduced-motion`.
