# HUMAI — Instructions for Coding Agents

HUMAI (HumanOrAI) is a two-minute anonymous text chat where players guess whether their partner is a human or an AI.
Go backend (WebSockets, in-memory matchmaking, LLM router, SQLite analytics) and a React + TypeScript frontend.
This file is the single source of truth for every agent (Claude, Codex, Cursor…); details live in `docs/`.

| Read | When |
|---|---|
| [docs/plan.md](docs/plan.md) | Always, once: architecture, protocol, matchmaking, AI design, owner decisions D1–D12 (§8) |
| [docs/architecture.md](docs/architecture.md) | Before editing code: where it goes, what may import what, the named rules the checks enforce |
| [docs/backlog.md](docs/backlog.md) | Before any task: your task's entry (scope, deps, acceptance) and the lane order |
| [docs/deploy.md](docs/deploy.md) | Hosting, deploys, backups, geoblock and the no-IPs-in-logs rule ([deploy/](deploy/), OPS-04) |
| [docs/decisions/](docs/decisions/) | Why things are the way they are (ADRs); ADR-0001 = M0 results |
| [.claude/](.claude/) | Claude Code: `/do-task <ID>` (one task end to end, §3), `/report` (§4), the read-only `architecture-reviewer` agent, `launch.json` (server :8080, Vite :5173), allowed commands |

Status: **M0 (spikes) done; M1 next.** Every remaining task is in [docs/backlog.md](docs/backlog.md).

## 1. Commands

From `backend/`:

```bash
gofmt -l .                       # must print nothing
go vet ./...
go test -race ./...
go run ./cmd/archcheck           # architecture rules in docs/architecture.md (also run by go test)
go run ./cmd/server              # game server on :8080 (AI_PROVIDER=fake by default; keys in .env.example)
go run ./cmd/evals               # eval replay over evals/cases (no network); -live -model <id> costs money
go run ./cmd/m0probe -fake       # model probe, no network
go run ./cmd/reports list -db humai.db   # reported conversations (D6); `show` needs the reviewer's private key
go run ./cmd/m0probe             # live: needs ANTHROPIC_API_KEY / OPENROUTER_API_KEY in ../.env (costs money)
go run ./cmd/wsprobe server      # WebSocket capacity probe (then `client` in another terminal)
go run ./cmd/loadgen -scenario steady   # load test against a running server (OPS-05); see docs/loadtest.md
```

From `frontend/` (Node 22; details in [frontend/README.md](frontend/README.md)):

```bash
npm ci
npm run protocol:check           # generated protocol types match contracts/ (skips until BE-01)
npm run typecheck
npm run lint                     # layer rules (docs/architecture.md), WebSocket only in src/shared/socket/, MSW only in mocks/tests
npm test
npm run build                    # fails on mock code or third-party URLs in dist/
npm run dev                      # MSW mocks on; VITE_MOCKS=off proxies /ws and /api to the Go server
```

From `e2e/` (after `npm run build` in `frontend/`; details in [e2e/README.md](e2e/README.md)):

```bash
npm ci && npx playwright install chromium
npm test                         # starts two fake-AI servers and two SPA previews, plays three rounds (~1 min)
```

From the repository root:

```bash
.github/scripts/check-prompt-versions.sh   # fails if a prompts/<name>.vN.md already on main was changed or deleted
deploy/scripts/check-config.sh             # Caddyfile, deploy scripts and systemd units (needs caddy, shellcheck)
```

CI (`.github/workflows/ci.yml`) runs the backend checks (format, vet, architecture, race tests, fake probe run), the frontend
checks, the end-to-end smoke test and the prompt-version check above on every PR and push to `main`.

## 2. Rules that already apply

- Idiomatic Go (plan §1.2): explicit wiring in `main.go`, small consumer-defined interfaces, `context.Context`
  everywhere, errors as values, `log/slog`. No DI containers, no repository layers, no .NET-style class hierarchies.
- **Never log or store player message text** (D6 is the only exception: an encrypted reported conversation).
- Prompts are versioned files `backend/prompts/<name>.vN.md`. Never edit a version that has been used for a recorded result
  or shipped: add `vN+1`. Player text is only ever a user message, never pasted into a prompt.
- Secrets only in `.env` (git-ignored) or the environment; `.env.example` lists the keys with empty values. Never read,
  print or commit `.env`.
- Live model runs cost money: say roughly how much before running one.

## 3. Process: every change is a pull request the owner reviews

1. **Pick a task** as [docs/backlog.md](docs/backlog.md) → How to use says (lowest in your lane, deps `Done`, not taken).
   **One task = one branch** `task/<ID>-short-name` from the latest `origin/main`. Never commit to `main` directly.
2. Do the work, run §1, set the task's status line in the backlog in the same change, commit, push the branch.
3. **Open the PR only when the work is pushed** (no claim-only commits or empty draft PRs). Title `[<ID>] <what>`.
   The body describes the problem and how it was solved; it doesn't list changed files.
   No tool-generated footer (such as "Generated with Claude Code") at the end of the body.
4. **The owner reviews and merges.** Agents don't merge their own PRs. Fix review comments on the same branch.
5. CI must be green before review. Never force-push `main`.
6. Problems outside the task (bugs, decisions the owner must make) become GitHub issues, linked from the PR.

## 4. End-of-task report

After a task, end the reply with: Summary (2–4 sentences) · Files created / changed / deleted · Commands run with
results · Decisions made that weren't specified · Open questions / TODOs.
