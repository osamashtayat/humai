# e2e: end-to-end smoke test (OPS-03)

Real browsers play the game against the real Go server with `AI_PROVIDER=fake`, through the built SPA. It proves every
phase works together: landing, searching, chat, early guess, vote, reveal, play again, and a dropped socket.

```bash
cd frontend && npm ci && npm run build      # the tests serve frontend/dist
cd ../e2e && npm ci && npx playwright install chromium
npm test                                    # about a minute; CI runs it on every PR
```

`playwright.config.ts` starts four processes and stops them afterwards:

| Process | Port | Why |
|---|---|---|
| `go run ./cmd/server`, `AI_TARGET_SHARE=0` | 8181 | Players are only paired with each other, so `human.spec.ts` always gets a human round |
| `go run ./cmd/server`, `AI_TARGET_SHARE=1` | 8182 | A lone player gets the scripted fake bot right away (`bot.spec.ts`, `resume.spec.ts`) |
| `vite preview` | 4181, 4182 | Serves `frontend/dist` and proxies `/ws` and `/api` to the server above, as Caddy does in production |

Every browser context sends its own `X-Forwarded-For`, which the servers believe from `127.0.0.1`
(`TRUSTED_PROXIES`). Without it, two players on one machine look like one address and the matchmaker never pairs them.

The rules make a round last at least 45 s before anyone may guess (D11), so each test takes about 50 s. The three tests
run in parallel. Locally, servers already running on those ports are reused. To see a failure, rerun it with
`npx playwright test --trace on` and open the trace with `npx playwright show-trace`.

`resume.spec.ts` drops the socket mid-round and checks that the client resumes and the chat goes on (BE-06).
