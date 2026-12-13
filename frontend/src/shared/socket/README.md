# src/shared/socket

The only code allowed to use `WebSocket` (ESLint `no-restricted-globals`). `gameConnection.ts` is the connection
(resume, backoff, dedup, retries); `useGameSocket.ts` is the React hook the rest of the app uses.
