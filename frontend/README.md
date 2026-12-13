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
src/mocks/            MSW handlers (dev in the browser, Vitest in Node)
src/test/setup.ts     Vitest setup: jest-dom matchers, MSW server, cleanup
scripts/              protocol type generator, production build check
```

## Stats (FE-05)

`src/features/stats/`: `useStats` is the only request to `GET /api/stats`. It keeps one shared cache, refreshes at
most every 30 s, and keeps the last numbers if a refresh fails. `StatsTeaser` (landing) and `StatsPanel` (reachable
from the reveal) use it. In dev, `?stats=empty` or `?stats=error` switches the mock response.

## Rules the tooling enforces

- **WebSocket only in `src/shared/socket/`** (and `src/mocks/`): ESLint `no-restricted-globals` / `-properties`.
- **No mock code in production.** `msw` and `src/mocks/` may only be imported from mocks, tests and the dev-only branch
  of `main.tsx` (ESLint). The MSW worker script is served by the `msw/vite` plugin to the dev server only.
  `scripts/check-dist.mjs` fails the build if anything from MSW reaches `dist/`.
- **No third-party requests.** No CDN fonts, analytics or trackers. The same check fails the build on any absolute
  URL in `dist/` outside a short allowlist of library strings that are never fetched (React's error-docs link, XML
  namespaces). Fonts get self-hosted in FE-08.
- **Protocol types are generated.** Change `contracts/protocol.schema.json` (a backend task), then run
  `npm run protocol:types`. CI fails on drift.
- **Design tokens** live in `src/shared/ui/tokens.css`. The values are neutral for now, and FE-08 applies
  [docs/design.md](../docs/design.md). Components use the variables, never raw colours or sizes.
