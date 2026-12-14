# Architecture guide

The rules for where code goes and what may depend on what. This guide is for people and coding agents alike. Read the
section for the part you're changing before you edit it. [plan.md](plan.md) §1 explains the design. This guide says what a
change must keep true. A check enforces each rule that has a name in `code font`: `go run ./cmd/archcheck` from `backend/` (also part of
`go test ./...` and CI) for the backend, the prompt-version script for prompts, and ESLint for the frontend (OPS-11).
The [architecture reviewer](../.claude/agents/architecture-reviewer.md) and the owner check the rest.

## Backend

### Package map

One module, `backend/`. `cmd/<name>/` holds the programs and `internal/<name>/` holds one package per concern. Packages
marked *planned* don't exist yet. The task that creates one follows this map, or changes this guide in the same PR if
the map is wrong.

| Package | Owns | Task |
|---|---|---|
| `cmd/server` | Wiring only: config → logger → dependencies → `http.Server` → graceful shutdown | BE-02 |
| `cmd/m0probe`, `cmd/wsprobe` | M0 spike tools; kept for re-runs, not part of the server | OPS-00 |
| `cmd/reports` | The offline reviewer's CLI for reported conversations: `keygen`, `list`, `show` (decrypts with the private key) | BE-18 |
| `cmd/evals` | Eval runner: replays recorded replies in CI, `-live` against one model; cases in `evals/cases/` | BE-12 |
| `cmd/loadgen` | The load generator: synthetic players, the plan §7.2 scenarios and pass checks; how to run it in [loadtest.md](loadtest.md) | BE-20 |
| `internal/config` | Environment → typed `Config`, validated at startup | BE-02 |
| `internal/obs` | The guarded JSON logger, `/metrics` and pprof, and error tracking: the Sentry client with its scrubbing and the browser's `/api/monitor` tunnel | BE-02, BE-19, OPS-12 |
| `internal/protocol` | Wire types, strict decode, encode, error codes; matches `contracts/protocol.schema.json` | BE-01 |
| `internal/ratelimit` | Token buckets, client IP from trusted proxies, IP hashing; `Limits`: rounds per hour and the temporary block list per IP hash | BE-03, BE-17 |
| `internal/ws` | Upgrade, admission, read and write pumps, the per-connection `Player` handle | BE-03 |
| `internal/matchmaker` | The queue actor, pairing, fallback timing | BE-04 |
| `internal/session` | The lobby (matchmaker sink and first owner of every connection) and rooms: seats, clock, votes, reveal; resume (*planned*, BE-06) | BE-05, BE-06 |
| `internal/bot` | Plays the AI seat through `session.Bot`: the scripted `Fake` (BE-07); the LLM driver `Driver` with pacing, interruption, opener and leaving (BE-11), built per round by `Factory` | BE-07, BE-11 |
| `internal/persona` | Persona tuples, prompt rendering, message mechanics (*planned*) | BE-10 |
| `internal/ai` | `Request`, `Reply`, `Provider`, the router and breaker; budget (*planned*, BE-09). See [ai.md](ai.md) | BE-08, BE-09 |
| `internal/ai/openaicompat`, `internal/ai/anthropic`, `internal/ai/fake` | One provider adapter each | BE-08 |
| `internal/analytics` | Round outcomes (`Outcome`), the SQLite WAL database and migrations, the batching `Writer`, and `Stats` behind `GET /api/stats` (30 s cache, single-flight refresh) | BE-14, BE-15 |
| `internal/owner` | The owner's private stats page at `/api/owner` (404 for anyone without the owner's cookie): live counters and round counts. See [owner-stats.md](owner-stats.md) | BE-27 |
| `internal/moderation` | The chat text filter (`Filter`): normalization, the embedded word list, link, contact and spam rules, an optional classifier hook; reported conversations (`Report`, `ReportStore`: age encryption, the `reports` table, the 14-day purge). See [moderation.md](moderation.md) | BE-16, BE-18 |

### Imports

Imports point from the outside of the system (transport) toward its leaves. Anything not forbidden below is allowed.
Prefer a small interface declared by the consumer over a new import (plan §1.2).

| Package | Never imports | Why |
|---|---|---|
| `protocol`, `config`, `obs`, `ratelimit` | Any other `internal/` package | They are leaves that everything else may use. |
| `ws` | `matchmaker`, `session`, `bot`, `persona`, `ai/...`, `analytics`, `moderation` | No game logic in `ws`: it hands decoded events to the `Owner` it was given. |
| `ai` | Its adapters, `bot`, `session`, `matchmaker`, `ws` | The router only knows the `Provider` interface. The wiring registers the adapters. |
| `bot` | `ws`, `matchmaker`, `analytics`, the `ai/...` adapters | The bot talks to its room through channels and to the LLM only through the router. |
| `analytics` | `ws`, `matchmaker`, `session`, `bot`, `ai/...` | It receives finished round outcomes as values. |
| `owner` | `ws`, `matchmaker`, `session`, `bot`, `ai/...`, `moderation` | It reads counts: the database's, and live ones through a function main gives it. |
| Every package outside `cmd/` | `ai/openaicompat`, `ai/anthropic`, `ai/fake` | `ai.Router` is the only caller of providers. Only the wiring builds the adapters. Tests may use `ai/fake`. |

The rule is `imports`. Test files follow the same table, except that any test may import `ai/fake`.

### Rules for every package

- `env-access`: Only `internal/config` and a `cmd/*/main.go` read the environment. Everything else gets its settings
  from `config.Config` through its constructor.
- `init-func`: No `init()` functions. Build what you need in a constructor or in `main`.
- `package-state`: No package-level variables under `internal/`, except sentinel errors (`var ErrX = errors.New(...)`),
  interface checks (`var _ I = (*T)(nil)`), `regexp.MustCompile` and `//go:embed`. State belongs to the goroutine that
  owns it (plan §3.1). A read-only table goes in a function, a `switch`, or a constant.
- `process-exit`: Only `cmd/*/main.go` calls `os.Exit`, `log.Fatal` or `log.Panic`. Everywhere else, return an error.
- `logger`: Only `internal/obs` builds a logger, and `cmd/*` gets it from there. Elsewhere, take a `*slog.Logger` in the
  constructor. Don't call `slog.New`, `slog.SetDefault` or the top-level `slog.Info` family, and don't import the standard
  `log` package under `internal/`. The logger from `obs.NewLogger` is the one that redacts player text.
  `slog.New(slog.DiscardHandler)` is allowed as a default, because it logs nothing.
- `package-doc`: Every package has a doc comment (`// Package x ...` or, in `cmd/`, `// Command x ...`) that says what it
  owns. Read it before you edit the package. This replaces per-package READMEs.

These rules hold by convention, so a check would only give advice: actors own their state, `context.Context` comes first
on anything that blocks, errors are values wrapped with `%w`, and no player text goes into an error string. The
architecture reviewer checks them.

### Exceptions

If a rule has to give way, mark the line with a comment that names the rule and gives the reason:

```go
//archcheck:allow package-state: read-only lookup table built once
var forbiddenKeys = map[string]bool{...}
```

The comment goes on the line itself or the line above (for a `var ( ... )` block, above the `var`). The check rejects
an allow comment with no reason (`allow-reason`) and one that no longer excuses anything (`allow-unused`). The reviewer
and the owner see every new exception in the diff. There's no baseline file: the codebase is small, so fix existing
violations or mark them.

## Prompts

- `prompt-version`: A `backend/prompts/<name>.vN.md` file that is on `main` is never changed or deleted. A change is a new
  `vN+1`. CI enforces this with `.github/scripts/check-prompt-versions.sh`, which you can also run locally.
- Player text is only ever a user message. It is never formatted into a prompt or template (plan §4.3).

## Frontend

Read [plan.md](plan.md) §1.2 and §1.3, and [frontend/README.md](../frontend/README.md). ESLint already enforces these
rules:

- Only `src/shared/socket/` (and the mocks) touch `WebSocket`.
- MSW is imported only in `src/mocks/` and tests.
- `src/shared/protocol/` is generated from the contract and never hand-edited (`npm run protocol:check`).

### Layers

`src/` has three layers. `app/` composes the screens. `features/<name>/` holds one phase or feature, such as `game`,
`landing`, `chat` or `stats`. `shared/` holds what every feature uses: protocol types, the socket and UI primitives.
Imports point toward `shared/`. ESLint enforces these rules (`npm run lint`), and `scripts/layers.test.ts` keeps each
rule tested:

- `shared-layer`: `shared/` never imports `features/` or `app/`.
- `feature-layer`: a feature never imports `app/`. `app/` may import anything.
- `feature-imports`: a feature uses another feature only through that feature's `index.ts`
  (`import { StatsTeaser } from '../stats'`). The exception is `game/`, the state machine every phase reads, which
  may be imported by path (`../game/gameReducer`). `game/` itself never imports a phase feature. To share something,
  export it from the owning feature's `index.ts`, or move it to `shared/` if several features need it.

Tests are exempt from these rules, so they can reach a feature's internals and the mocks.
