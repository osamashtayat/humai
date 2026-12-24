# HUMAI

**Human or AI?** Two minutes of anonymous text chat with a stranger, then one guess: was that a person or a bot?

Half the rounds pair you with another player. The other half pair you with an AI that writes like someone on their
phone: short bubbles, typos, a human typing pace, the occasional ignored question. When the clock runs out you vote,
and the reveal shows who you were really talking to.

Its home is [playhumai.com](https://playhumai.com). It is English only and for players 18 and over.

## How a round plays

1. **Landing.** Confirm you're 18+ and agree to the terms. Then press Play.
2. **Searching.** The matchmaker pairs you with a waiting player or with the AI. The wait you see doesn't give it
   away: AI matches arrive after a delay drawn from real human match times.
3. **Chat (2 minutes).** Anonymous text, with typing indicators. After 45 seconds, and once each side has sent two
   messages, you can guess early or skip.
4. **Vote.** Human or AI, within 20 seconds.
5. **Reveal.** You see the answer. Either player can report the conversation for up to 60 seconds after.

The real mix is kept at 50% AI (decision D1), even when few people are online, so "always guess AI" doesn't win.
The bot copies human habits too: it sometimes decides early, sometimes skips, and opens the chat or waits at random,
so none of those is a tell.

## How it works

One Go binary, one SQLite file and one server, behind Cloudflare and Caddy. The React app is static and served from
the same origin.

```
browser ──WebSocket──▶ ws (admission, rate limits, read/write pumps)
                          │
                          ▼
                       session.Lobby ──▶ matchmaker (one goroutine owns the queue)
                          │                    │ human pair, or AI fallback
                          ▼                    ▼
                       session.Room (one goroutine per room: clock, seats, votes, reveal)
                          │ AI seat
                          ▼
                       bot.Driver (pacing, interruption, opener, early decide / leave)
                          │
                          ▼
                       ai.Router (weights, circuit breaker, failover, daily budget)
                          └─▶ OpenRouter (DeepSeek V4.1 Flash, zero data retention) · Anthropic · fake
Round ends ──▶ analytics.Writer ──▶ SQLite (WAL): anonymous outcomes, no message text
```

- **Concurrency by actors.** Each piece of shared state has exactly one owning goroutine; others talk to it over
  channels.
- **Contract first.** The WebSocket protocol is one JSON Schema, [contracts/protocol.schema.json](contracts/protocol.schema.json).
  Go types match it, TypeScript types are generated from it, and CI fails if they drift.
- **Prompts are versioned files** in [backend/prompts/](backend/prompts/). A shipped version is never edited; a change
  is a new `vN+1`, and evals replay in CI.
- **Mobile-safe.** A dropped socket resumes within a 15 second grace, with no lost or doubled messages.
- **Bounded cost.** A daily AI budget (default $20) and a cap on concurrent AI rooms. Past the budget the AI share
  drops instead of the bill growing.

The full design is [docs/plan.md](docs/plan.md). Where each piece of code goes, and the import rules that CI enforces,
is [docs/architecture.md](docs/architecture.md).

## Privacy and safety

- **Player messages are never logged or stored.** The one exception is a reported conversation, which is encrypted to
  the reviewer's key and deleted after 14 days (D6).
- **No IP addresses in logs.** IPs are kept only as salted hashes in memory, for rate limits and to stop people
  matching themselves.
- **In AI rounds**, your messages go to the model provider through OpenRouter with data collection denied. The
  providers and what they keep are in [docs/ai.md](docs/ai.md).
- **Moderation.** A text filter blocks slurs, links, contact details and spam on both sides; reports block a player for
  24 hours. Details in [docs/moderation.md](docs/moderation.md).
- **Error tracking** (Sentry) scrubs every event of message text, IPs and headers, and the browser reports through the
  server so the page makes no third-party requests.

## Run it locally

You need Go (version in [backend/go.mod](backend/go.mod)) and Node 22. No API keys: by default the bot is a scripted fake
and nothing costs money.

```bash
# Terminal 1: the game server on :8080
cd backend
go run ./cmd/server

# Terminal 2: the app on http://localhost:5173, talking to that server
cd frontend
npm ci
VITE_MOCKS=off npm run dev
```

Start the server with `AI_TARGET_SHARE=1` to get the bot every round. Two windows on one machine are never paired
with each other (the self-match guard sees one IP); [e2e/README.md](e2e/README.md) shows how the tests fake two players.
Plain `npm run dev` (without `VITE_MOCKS=off`) runs the app on its own against a mock server in the browser.

To play the real AI, copy `.env.example` to `.env`, set `AI_PROVIDER=live` and `OPENROUTER_API_KEY`. That costs
money, though a round costs a small fraction of a cent. Every setting is listed with its default in
[.env.example](.env.example).

## Checks

These are what CI runs on every pull request.

```bash
# backend/
gofmt -l .              # must print nothing
go vet ./...
go test -race ./...     # also runs the architecture check (go run ./cmd/archcheck)
go run ./cmd/evals      # replay the prompt evals, no network

# frontend/
npm run protocol:check && npm run typecheck && npm run lint && npm test && npm run build

# e2e/ (after npm run build in frontend/): real browsers play three rounds against two fake-AI servers
npm ci && npx playwright install chromium && npm test
```

Other tools in `backend/cmd/`: `loadgen` (load tests, [docs/loadtest.md](docs/loadtest.md)), `reports` (the offline
reviewer's CLI for reported chats), and the M0 probes `m0probe` and `wsprobe`.

## Repository

| Path | What's there |
|---|---|
| [backend/](backend/) | Go module: `cmd/` programs, `internal/` one package per concern, `prompts/` versioned prompts |
| [frontend/](frontend/) | Vite + React + TypeScript app, one folder per game phase ([frontend/README.md](frontend/README.md)) |
| [contracts/](contracts/) | The WebSocket protocol schema, explained in [docs/protocol.md](docs/protocol.md) |
| [evals/](evals/) | Recorded conversations the bot's replies are checked against |
| [e2e/](e2e/) | Playwright end-to-end smoke test ([e2e/README.md](e2e/README.md)) |
| [deploy/](deploy/) | Caddy, systemd units, release and backup scripts, monitoring ([docs/deploy.md](docs/deploy.md)) |
| [docs/](docs/) | Plan, architecture, backlog, design, legal texts, and the decision records in [docs/decisions/](docs/decisions/) |
| [results/](results/) | Raw results from the M0 model and WebSocket spikes |

## Status

The game is built end to end: matchmaking, rooms, resume, the AI partner, analytics, moderation, reports, the full
frontend, hosting and monitoring. What's left before launch is in [docs/backlog.md](docs/backlog.md): the load test
on the server, the launch checklist, and a few owner tasks (who reviews reports, protection against scripted players,
a blind playtest).

## Contributing

Every change is a pull request that the owner reviews and merges. Tasks, their order and their acceptance criteria are
in [docs/backlog.md](docs/backlog.md). Coding agents (and people) start with [AGENTS.md](AGENTS.md): commands, the rules
that already apply, branch and PR naming, and the end-of-task report.
