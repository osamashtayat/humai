# Backlog — HUMAI

**Purpose:** the ordered, dependency-aware list of every task from M1 to launch, for agents working in parallel
(backend, frontend, ops). Each task is sized for one focused session and **one PR that the owner reviews and merges**.

**How to use:**
1. Pick the lowest-numbered task in your lane whose **Deps are all `Done`** and that nobody has taken: no open PR
   (`gh pr list --state open --search "[<ID>] in:title"`) and no branch (`git ls-remote origin 'refs/heads/task/<ID>-*'`).
   `P-` tasks need the owner first.
2. Read the task, the plan sections it names ([plan.md](plan.md)), and the ADRs in [decisions/](decisions/).
3. Branch `task/<ID>-short-name` from the latest `origin/main`, do the work, and set the task's status line here to
   `Done (PR #n)` **in the same PR**. Open the PR only once the work is pushed (AGENTS.md §3); the owner merges it.
4. Something blocks you or doesn't fit the task: open a GitHub issue, link it, and set the status to `Blocked (#n)`.

Status values: `Todo` · `In review (PR #n)` · `Done (PR #n)` · `Blocked (#n)`.

**Definition of Done** (every task): AGENTS.md rules and process; CI green; the AGENTS.md §4 report in the reply; the docs
the task changes updated in the same PR (plan, protocol, ADRs). "Tests" lists the minimum. Owner decisions are D1–D12
([plan.md §8](plan.md)); M0 results are [ADR-0001](decisions/0001-m0-findings.md). Where this backlog and the plan
disagree, **ADR-0001 and D1–D12 win** (they're newer), then this backlog, then the plan.

---

## Lanes and order

```mermaid
flowchart LR
  OPS00[OPS-00 M0 spikes] --> OPS01[OPS-01 backlog] --> BE01[BE-01 protocol contract]
  OPS01 --> OPS02[OPS-02 agent tooling]
  OPS02 --> OPS08[OPS-08 architecture guide] --> OPS09[OPS-09 backend archcheck]
  BE03 --> OPS09
  OPS08 --> OPS10[OPS-10 prompt version lock]
  OPS08 & FE02 & FE03 & FE06 --> OPS11[OPS-11 frontend layer rules]
  BE01 --> BE02[BE-02 server skeleton] --> BE03[BE-03 WS transport] --> BE05[BE-05 rooms]
  BE02 --> BE04[BE-04 matchmaker] --> BE05
  BE05 --> BE06[BE-06 resume] 
  BE05 --> BE07[BE-07 bot seat + fake bot]
  BE02 --> BE08[BE-08 LLM providers + router]
  BE02 --> BE10[BE-10 persona, prompts, mechanics]
  BE08 & BE04 --> BE09[BE-09 budget + AI capacity]
  BE07 & BE08 & BE10 --> BE11[BE-11 bot driver]
  BE10 & BE08 --> BE12[BE-12 evals] --> BE13[BE-13 prompt v3] --> P05[P-05 blind playtest]
  BE13 --> BE22[BE-22 prompt v5]
  BE22 --> BE23[BE-23 prompt v6]
  BE23 --> BE24[BE-24 DeepSeek only]
  BE23 --> BE25[BE-25 v6 is the live prompt]
  BE11 --> BE26[BE-26 human reply pace]
  BE05 --> BE14[BE-14 analytics] --> BE15[BE-15 stats endpoint]
  BE05 --> BE16[BE-16 moderation]
  BE03 --> BE17[BE-17 rate limits + blocks]
  BE14 & BE17 --> BE18[BE-18 reports]
  BE05 & BE10 --> BE21[BE-21 English-only send filter]
  BE02 --> BE19[BE-19 metrics]
  BE11 --> BE20[BE-20 load generator]

  OPS01 --> FE00[FE-00 frontend skeleton]
  BE01 & FE00 --> FE01[FE-01 socket + state machine]
  FE01 --> FE02[FE-02 landing + searching] & FE03[FE-03 chat room] & FE06[FE-06 errors + reconnect]
  FE03 --> FE04[FE-04 vote, reveal, report]
  FE02 & FE07 --> FE11[FE-11 search and sharing basics]
  BE07 & FE04 --> OPS03[OPS-03 e2e smoke in CI]
  BE01 & FE00 --> FE05[FE-05 stats]
  P02[P-02 legal texts] --> FE07[FE-07 terms + privacy]
  P01[P-01 visual design] --> FE08[FE-08 visual polish + a11y]
  FE02 & FE03 & FE04 & FE06 --> FE08

  BE11 & BE15 & BE18 & FE08 --> OPS04[OPS-04 hosting + deploy] --> OPS05[OPS-05 VPS load test]
  BE20 --> OPS05
  OPS04 --> OPS06[OPS-06 monitoring + spend limits] --> OPS12[OPS-12 Sentry]
  OPS05 & OPS06 & P02 & P03[P-03 report reviewer] & P05 --> OPS07[OPS-07 launch checklist]
```

**Parallel lanes once BE-01 is `Done`:** backend (BE-02…) ‖ frontend (FE-00…) against MSW WebSocket mocks of the
protocol. The frontend needs only the *contract* (BE-01), never backend logic. When the matching backend task is `Done`,
the frontend checks the screen against the real server and fixes gaps in its next task or an issue.

| Lane | Order | Notes |
|---|---|---|
| Backend | BE-01 → BE-02 → BE-03 → BE-04 → BE-05 → BE-07 → BE-06 → BE-08 → BE-10 → BE-09 → BE-11 → BE-12 → BE-13 → BE-14 → BE-15 → BE-16 → BE-17 → BE-18 → BE-19 → BE-20 → BE-21 → BE-22 → BE-23 → BE-24 → BE-25 → BE-26 | BE-08, BE-10 and BE-19 need only BE-02 and may be pulled earlier by a second backend agent. BE-07 before BE-06 so the whole loop runs end to end early. |
| Frontend | FE-00 → FE-01 → FE-02 → FE-03 → FE-04 → FE-06 → FE-05 → FE-07 → FE-08 | FE-00 can start before BE-01 merges; FE-05 needs only the stats shape from BE-01. |
| Ops | OPS-02 any time after OPS-01 · OPS-08, then OPS-09 and OPS-10 (guardrails, any time) · OPS-11 once FE-02, FE-03 and FE-06 are done · OPS-03 once BE-07 and FE-04 are done · OPS-04 → OPS-05 → OPS-06 → OPS-07 at the end · OPS-12 (Sentry) after OPS-06 | OPS-04 may start once the server runs end to end (after BE-11). OPS-09 merges after the open backend PRs and fixes or marks what it flags in the same PR. |
| Owner | P-01, P-02, P-03, P-04, P-05 | Start early: P-01–P-03 gate FE-07, FE-08 and launch; P-04 can wait for launch data; P-05 runs once BE-11, BE-13 and FE-04 are ready. |

**Milestones** (plan §7): M1 = BE-01–03, FE-00–01, OPS-02 · M2 = BE-04–07, FE-02–04, FE-06, OPS-03 · M3 = BE-08–13 ·
M4 = BE-14–15, FE-05 · M5 = BE-16–18, BE-21 · M6 = FE-07–08 · M7 = BE-19–20, OPS-04–07.

**Contract changes are backend work** (as in Ithaca, ADR-0021): a change to `contracts/protocol.schema.json` lands in a
backend task (with its Go types and contract test) before a frontend task relies on it. A frontend agent that needs a
change opens an issue labelled `contract` and keeps going on mocks of what exists.

---

## Coverage map: every topic from the plan and its task

Use this to check nothing was dropped, and to find the task that owns a topic. Sources: plan §0–§7, owner decisions
D1–D12, ADR-0001.

| Area | Topic | Decided in | Task |
|---|---|---|---|
| **WebSocket** | Library: coder/websocket, read + write pump per connection, 10 s pings + 5 s pong deadline, 1 KB frames, `permessage-deflate` off | plan §1, §5.1; ADR-0001 | BE-03, OPS-04 |
| | Admission: `MAX_CONCURRENT_USERS` → 503 before upgrade; per-IP connection cap | plan §5.2 | BE-03 (limit set in OPS-05) |
| | Client IP only from trusted proxies, salted hash, never stored | plan §5.2, §0.3 | BE-03, BE-17 |
| | Origin check on upgrade | this backlog | BE-03 |
| | Slow consumers closed, no goroutine leaks | plan §3.1, §7.1 | BE-03, every BE test (`goleak`) |
| | Resume after a dropped phone connection (15 s grace, `lastSeq` replay, backoff + jitter, `visibilitychange`, 30 s hidden-tab AFK end, `sessionStorage`, `timer_sync`) | plan §0.2-11, §3.4 | BE-01, BE-06, FE-01, FE-06 |
| | Capacity: ~36 KB per connection measured; TLS spike still to measure | ADR-0001 | OPS-05 |
| **Protocol** | One schema, Go types, generated TS, error codes with user text | plan §2 | BE-01, FE-00 |
| | Events for D2 (`partner_deciding`), D6 (`report`, `report_ack`), D7 (`ageConfirmed`) | D2, D6, D7 | BE-01 |
| **Matchmaking** | Single-goroutine queue, O(1) pairing, exactly one outcome per ticket | plan §3.2 | BE-04 |
| | Real 50% AI mix (adaptive pick rate) | D1 | BE-04, shown by BE-15 / FE-05 |
| | No timing tells: random 5–10 s fallback, AI delay from real match times, shared reveal time | plan §0.2-1 | BE-04 |
| | Ghost matches (closed tab) and dead seats re-queued | plan §3.2 | BE-04, BE-05 |
| | No self-matching (same IP hash), round limits per IP | plan §0.2-10 | BE-04, BE-17 |
| **Chats** | Human↔human relay with no storage | spec, plan §3.3 | BE-05 |
| | 2-minute clock from the server, `endsAt` + clock offset | plan §2 | BE-05, FE-01, FE-03 |
| | Typing indicators normalized so humans and bots look the same | plan §0.2-4 | BE-05, BE-11, FE-03 |
| | Message limits (512 bytes UTF-8), text sanitization (no empty/control/BiDi/Zalgo), ack / reject, client retry without duplicates | plan §2 | BE-01, BE-05, FE-01, FE-03 |
| | Early guess after 45 s and 2 messages each; Skip (`leave_session`) after 45 s (no reveal for skipper, `partner_left` for partner) | D2, D11, D13 | BE-01, BE-05, BE-11, FE-03 |
| | Partner leaves → round ends for the other | D2 | BE-05, BE-06 |
| | Vote window 20 s, no vote = no score; reveal without model or persona | D12, plan §2 | BE-05, FE-04 |
| **AI partner** | Models: DeepSeek V4.1 Flash 55% via OpenRouter (DeepInfra fp8 → Fireworks), Haiku 5.5 45% direct; GLM dropped | D3, D4, ADR-0001 | BE-08 |
| | No reasoning: DeepSeek `effort: "none"`, Haiku `thinking: disabled` (tested in request bodies) | ADR-0001 | BE-08 |
| | Failover, circuit breaker, 2.5 s timeout, refusal handling | plan §4.1 | BE-08 |
| | Provider data settings (`data_collection: deny`, retention recorded) | plan §0.3 | BE-08, P-02 |
| | Reply format: one message per line (not the tool) | ADR-0001 | BE-08 |
| | Prompt files, versions, cached static prefix (~850 tokens, ≥ 512 for Haiku) | plan §4.3, ADR-0001 | BE-10 |
| | Persona: coherent curated pools (time-of-day/weekday aware), typing presets, per-player anti-repeat, `PersonaProfile` driving pacing | spec §7, plan §0.2-7; this backlog | BE-10, BE-11 |
| | English only: a send filter refuses non-Latin letters on the client and the server; the bot gets no foreign-language rules | D5 (revised) | BE-21, FE-02 (landing note) |
| | Mechanics in code: case, punctuation, word and bubble caps, typos, banned words, tool-syntax guard | plan §4.4, ADR-0001 | BE-10 |
| | Pacing: wait for the player to finish, reading delay hides the model call, typing speed, gaps | plan §4.5 | BE-11 |
| | Interruption: cancel the call, drop unsent bubbles from history | plan §0.2-9, §4.5 | BE-11 |
| | Who speaks first; not answering everything; bot "decides early" / "skips" after 45 s via seeded RNG like people | plan §0.2-5, -6; D2, D13 | BE-11 |
| | Caps per room (calls, history), behaviour when every model fails | plan §4.5 | BE-11 |
| | Evals (replay in CI, live before shipping), prompt v3 for the M0 slips, A/B prompt weights, pre-launch blind playtest | plan §4.7, ADR-0001; this backlog | BE-12, BE-13, P-05 |
| | Budget $20/day, AI room cap, lower AI share near the limit, honest "busy" | D8, plan §5.3 | BE-09 |
| **Safety & privacy** | 18+ gate | D7 | FE-02, BE-17 |
| | Moderation filter on player and bot messages | spec §9 | BE-16 |
| | Rate limits, temporary blocks | spec §9 | BE-17 |
| | Reports: one conversation kept 14 days, encrypted, reviewed offline | D6 | BE-18, FE-04, P-03 |
| | Never log or store message text; no IPs in logs | plan §0.3 | AGENTS.md rule, BE-02 guard test, OPS-04 |
| | Legal review, terms, privacy notice, AI disclosure | plan §0.3 | P-02, FE-02, FE-07 |
| | Scripted players draining the AI budget | this backlog | P-04 |
| **Analytics** | Anonymous outcomes in SQLite WAL, never blocking chat, schema with fell-back / model / prompt version | plan §5.4 | BE-14 |
| | `/api/stats` with real AI share and fooled rate per model/prompt (n ≥ 50) | D1, plan §5.4 | BE-15, FE-05 |
| **Frontend** | One socket hook, pure state machine, phases | plan §1.3 | FE-01 |
| | Screens: landing, searching, chat, vote, reveal, errors | spec §2 | FE-02, FE-03, FE-04, FE-06 |
| | Design, accessibility, mobile polish | P-01 ([design.md](design.md), "Ink & Paper") | FE-08 |
| **Ops** | Agent tooling, CI, end-to-end browser test | D10 | OPS-02, OPS-03 |
| | VPS 8 GB, `GOMEMLIMIT=5600MiB`, TLS, drain deploys, backups, security headers | D8, plan §5.1 | OPS-04 |
| | Load test on the VPS, metrics, monitoring, spend limits, launch checklist | plan §7.2 | BE-19, BE-20, OPS-05–07 |
| | Deterministic architecture checks: import rules, env, init, package state, loggers, prompt versions, frontend layers | this backlog | OPS-08–11 |

"This backlog" rows were added after the plan, from a review of what the plan left out.

---

## Done

### OPS-00 — M0 spikes: model and WebSocket probes, prompt v2, findings · `Done (PR #1)`
- **Objective:** check the spec's claims with real calls before building (plan §0, §7 M0).
- **Result:** ADR-0001: GLM dropped (D4); DeepSeek `reasoning.effort: "none"`, Haiku `thinking: disabled`; reply format
  **lines** for every model; `partner.v2`; DeepSeek via OpenRouter `["deepinfra/fp8", "fireworks"]`; 12k WebSockets at
  ~36 KB each. Probes stay in `backend/cmd/m0probe` and `backend/cmd/wsprobe`.

### OPS-01 — Backlog for M1–M7 · `Done (PR #2)`
- **Objective:** this file, so any agent can pick up the next task without the conversation that produced the plan.
- **Modules:** `docs/backlog.md`, `AGENTS.md`.

### P-01 — Visual design direction · `Done (PR #3)`
- **Objective:** a look for HUMAI (colours, type, chat bubble style, logo/wordmark) so FE-08 has something to build to.
- **Result:** direction A "Ink & Paper" in [design.md](design.md): black and white on warm paper, Instrument Serif +
  Geist, own bubbles ink and partner bubbles white, a reveal that turns the screen ink (AI) or white (human). Tokens,
  components and all five phases are in the note; mockups are on the owner's Claude design canvas.

---

## Owner tasks (start early)

### P-02 — Legal review and policy texts · `In review (PR #60)`
- **Objective:** the launch blockers from plan §0.3: terms of use (18+, D7), privacy notice (what's kept: nothing,
  except reported chats for 14 days encrypted, D6; that player messages in AI rounds go to AI providers; IP handling as
  salted in-memory hashes), the AI disclosure line, UK Online Safety Act / EU DSA duties, provider usage policies for a
  bot posing as a human in a consented game.
- **Deps:** none. **Owner:** names who reviews; agents may draft texts in `docs/legal/` for that review.
- **Drafts:** [docs/legal/](legal/README.md) (terms, privacy notice, AI disclosure, compliance memo). Not approved.
- **Output:** approved texts for FE-07, and a list of any countries to block at launch.

### P-03 — Who reviews reported chats · `Todo`
- **Objective:** decide who holds the report private key and reads reports (BE-18), how often, and what actions they take
  (extend a block, nothing, escalate). Written into `docs/moderation.md`.
- **Deps:** none (needed before launch).

### P-04 — Protection against scripted players · `Todo`
- **Objective:** decide whether to add bot protection (e.g. Cloudflare Turnstile before `find_session`) so scripts can't
  burn the $20/day AI budget (D8) from many IPs and leave real players with `server.ai_capacity`. Per-IP limits (BE-17)
  don't stop an attacker who rotates IPs.
- **Deps:** none. **Owner:** decides now or after launch data; if yes, it becomes a BE + FE task pair.

### P-05 — Pre-launch blind human playtest · `Todo`
- **Objective:** catch conversational and pacing tells that automated evals (`BE-12`) cannot measure (repetitive phrasing
  across turns, over-agreeableness, unnatural cadence, cliché or recurring personas) before going live.
- **Deps:** BE-11, BE-13, FE-04. **Owner:** runs 50–100 blind rounds with testers against the real models and records
  tells and fooled rates.
- **Output:** a short findings note and any follow-up tuning tasks (prompt `vN+1`, persona pool edits, or pacing tweaks)
  resolved before `OPS-07`.

---

## M1 — Contract, skeletons, transport

### BE-01 — Protocol contract: schema, Go types, error codes · `Done (PR #9)`
- **Objective:** make plan §2 executable so the frontend can build on mocks before any server logic exists.
- **Deps:** OPS-01. **Modules:** `contracts/protocol.schema.json`, `backend/internal/protocol/`, `docs/protocol.md`.
- **Contract:** plan §2 **plus the D-decision events**: `find_session { ageConfirmed: true }` (D7), `report { reason }` and
  `report_ack` (D6), `partner_deciding` (D2), `round_end.reason: "early_guess"` meaning *you* voted early,
  `leave_session` (skip after 45 s, or 30 s hidden-tab AFK; D13), `resume { token, lastSeq }` (so reconnect replays only missed events); the
  `GET /api/stats` response shape (accuracy, accuracy by partner type, `aiShare` (D1), per-model/prompt fooled rate with
  `n`); error codes (`server.busy`, `server.ai_capacity`, `rate.limited`, `protocol.invalid`, `session.expired`,
  `chat.blocked_content`, `chat.too_fast`, `chat.too_long`, `vote.too_early`, `vote.already_cast`, `leave.too_early`,
  `report.window_closed`, `age.not_confirmed`).
- **Scope:** in: JSON Schema with a `type` discriminator for `ClientEvent` and `ServerEvent` (+ envelope `seq` on server
  events); one Go struct per event; `Decode([]byte) (ClientEvent, error)` with strict fields (unknown fields and types
  rejected) and `Encode`; error codes as constants with the frontend text list in `docs/protocol.md`; byte limits (frame
  ≤ 1 KB, text ≤ 512 bytes UTF-8 after NFC) and basic text hygiene (reject empty/whitespace-only messages, control chars,
  BiDi override chars, and excessive combining marks / Zalgo). Out: any server, socket or frontend code.
- **Acceptance:** every event in the schema has a Go type and an example; every Go type is in the schema; `Decode` rejects
  unknown `type`, unknown fields, oversize text; the stats shape is in the schema too.
- **Tests:** contract test: each Go example marshals and validates against the schema (`santhosh-tekuri/jsonschema`), and
  the sets of types match; decode table tests incl. malformed JSON and limits.
- **Docs:** `docs/protocol.md` (events, error codes with user-facing text, limits, versioning rule).

### BE-02 — Server skeleton: config, logging, health, shutdown · `Done (PR #11)`
- **Objective:** a running `cmd/server` that later tasks plug into.
- **Deps:** BE-01. **Modules:** `backend/cmd/server/main.go`, `backend/internal/config/`, `backend/internal/obs/`.
- **Scope:** in: `config.Load()` from env with validation that fails at startup with a clear message (every key in
  `.env.example`; `AI_PROVIDER=fake|live` default fake); `log/slog` JSON; listens on `:8080` by default (`.claude/launch.json` expects it); `GET /healthz`; `http.Server` with timeouts;
  graceful shutdown on SIGTERM (stop admitting, wait for rooms up to 150 s, flush, exit; plan §3.5) as a hook later tasks
  register with; static `GOMEMLIMIT` note in `deploy/README.md`. Out: WebSockets, rooms.
- **Acceptance:** `go run ./cmd/server` starts with defaults; a bad config value fails fast naming the key; SIGTERM exits
  cleanly; no player text can reach logs (a slog handler test that fails on attributes named `text`/`message`).
- **Tests:** config table tests; shutdown test; the log guard test.

### BE-03 — WebSocket transport, admission and client IP · `Done (PR #16)`
- **Objective:** connections in and out, safely, with no game logic (plan §1.2 `ws`, §5.1, §5.2).
- **Deps:** BE-01, BE-02. **Modules:** `backend/internal/ws/`, `backend/internal/ratelimit/` (client IP part).
- **Scope:** in: `coder/websocket` accept at `/ws`; admission before upgrade (`MAX_CONCURRENT_USERS` → 503 + `Retry-After`,
  per-IP-hash connection cap); client IP from `CF-Connecting-IP`/`X-Forwarded-For` **only from trusted proxy ranges**
  (`TRUSTED_PROXIES`), hashed with a per-process random salt, never stored; read limit 1 KB; read pump decodes with
  `protocol.Decode`; write pump is the only writer, bounded `send` chan (64), slow consumer → close; pings every 10 s
  with a 5 s pong/read deadline so silent mobile drops enter the 15 s resume grace promptly instead of
  hanging; **`permessage-deflate` explicitly disabled** (`CompressionMode: CompressionDisabled`) to avoid per-connection
  flate buffer memory overhead;
  a per-connection token bucket for messages (`chat.too_fast`); a `Player` that forwards decoded events to whatever owns
  it (matchmaker or room) through a small consumer-defined interface; **Origin check on the upgrade** (only the site's
  own origin, `ALLOWED_ORIGINS`; coder/websocket's `OriginPatterns`), so another site can't open sockets from a
  visitor's browser. Out: matchmaking, rooms.
- **Acceptance:** shape matches the M0 probe (read + write pump); admission refuses over the cap without upgrading; a
  spoofed `X-Forwarded-For` from an untrusted address is ignored; an upgrade from a foreign `Origin` is refused; closing
  a socket cancels the connection context.
- **Tests:** httptest + real websocket client: admission, slow consumer, oversize frame, invalid JSON → `protocol.invalid`,
  trusted/untrusted proxy IP; `goleak` shows no goroutine left after close.

### OPS-02 — Agent tooling · `Done (PR #7)`
- **Objective:** the Ithaca agent setup, adapted for Go: `.claude/commands/do-task.md` (one backlog task end to end,
  following AGENTS.md §3 and this file), `.claude/commands/report.md`, a read-only `architecture-reviewer` agent with the
  HUMAI rules (actors own state, no logic in `ws`, no player text in logs, prompts versioned, protocol single source),
  `.claude/launch.json` for the server and the Vite dev server, and allowed commands in `.claude/settings.json`.
- **Deps:** OPS-01. **Modules:** `.claude/`, `AGENTS.md` (pointers only).
- **Acceptance:** `/do-task BE-02` in a fresh session reads this backlog and follows §3 without other context.

### FE-00 — Frontend skeleton · `Done (PR #6)`
- **Objective:** a Vite + React + TypeScript (`strict: true`) app with the tooling every frontend task uses.
- **Deps:** OPS-01. **Modules:** `frontend/` (new).
- **Scope:** in: Vite, ESLint (with a rule that only `src/shared/socket/` may use `WebSocket`), Vitest + Testing Library,
  `npm run typecheck/lint/test/build`; neutral design tokens in one CSS file (FE-08 swaps in [design.md](design.md)); folder layout from plan §1.2/§1.3;
  `npm run protocol:types` generating `src/shared/protocol/types.ts` from `contracts/protocol.schema.json`
  (`json-schema-to-typescript`) once BE-01 exists, with a drift check; MSW with its WebSocket API set up for dev and tests
  (Ithaca ADR-0020 pattern; no mock code in production builds); a Vite dev server on its default port 5173 (`.claude/launch.json`) with a proxy for `/ws` (WebSocket) and `/api` to the
  Go server on `:8080`, for when mocks are off; **no third-party requests** (fonts self-hosted, no analytics or trackers); a frontend
  job in CI. Out: screens.
- **Acceptance:** all npm checks green in CI; a production build contains no mock code; the drift check fails if the
  generated types are stale.

### FE-01 — Game socket and state machine · `Done (PR #13)`
- **Objective:** the one way the UI talks to the server, and the one place phases change (plan §1.3).
- **Deps:** BE-01, FE-00. **Modules:** `src/shared/socket/useGameSocket.ts`, `src/features/game/gameReducer.ts`,
  `src/features/game/useGame.ts`, `src/mocks/`.
- **Scope:** in: `useGameSocket` (connect on find, typed send/receive from the generated types, reconnect with
  exponential backoff + jitter sending `resume { token, lastSeq }` inside the grace window, deduplicating by `seq`,
  listening to `visibilitychange` / `online` and `timer_sync` staleness for silent mobile drops, **ending the session if
  the tab stays hidden (`document.hidden`) for 30 s** during `chatting` (disconnects cleanly without telling the partner
  why), persisting `resumeToken`
  + `lastSeq` in `sessionStorage` so an accidental page refresh resumes, clean re-search or landing fallback if the
  socket drops during `searching`, retrying un-acked outbound `clientMsgId` messages on reconnect, close on unmount);
  `gameReducer` (pure) with phases `landing → searching → chatting → voting →
  revealed` plus `error`, ignoring invalid transitions; server clock offset from `serverNow`; countdown from `endsAt`;
  MSW WebSocket mocks with scripted partners (a chatty "human", a quick "bot", partner leaves, partner decides early,
  server busy, message rejected) selectable in dev. Out: visual design.
- **Acceptance:** the reducer handles every server event in the schema; a dropped socket (or page reload) resumes with
  the token + `lastSeq` without duplicate bubbles and retries un-acked messages; no component touches `WebSocket` (lint).
- **Tests:** reducer table tests per event and phase; socket hook with the MSW WebSocket server.

---

## Guardrails — deterministic architecture checks

Rules that a program can check move out of prompts and into CI, so every agent (Claude, Codex, Cursor) gets the same
answer every run. The architecture reviewer keeps the judgement calls. These tasks don't block any milestone.

### OPS-08 — Architecture guide · `Done (PR #21)`
- **Objective:** one guide for people and agents that says where code goes and what may import what, with one named
  rule per check, so OPS-09 and OPS-11 enforce text that already exists.
- **Deps:** OPS-02. **Modules:** `docs/architecture.md` (new), `AGENTS.md` (pointer only).
- **Scope:** in: the backend package map (existing and planned packages from plan §1.2), the forbidden-imports table,
  the named rules (`imports`, `env-access`, `init-func`, `package-state`, `process-exit`, `logger`, `package-doc`,
  `prompt-version`), and the `//archcheck:allow <rule>: <reason>` exception form. Out: the checker (OPS-09) and the
  frontend layer rules (OPS-11).
- **Acceptance:** every rule OPS-09 will check is stated in one sentence; current `main` and the open BE-03 PR break no
  import rule in the table.

### OPS-09 — Backend architecture check in CI · `Done (PR #25)`
- **Objective:** a deterministic check of the backend rules in [architecture.md](architecture.md), run locally and in CI.
- **Deps:** OPS-08, BE-03. Merge after the backend PRs open at the time, and fix or mark what it flags in the same PR.
  **Modules:** `backend/cmd/archcheck/` (standard library only: `go/parser`, `go/ast`), `.github/workflows/ci.yml`,
  `AGENTS.md` §1, `.claude/settings.json`, `.claude/commands/do-task.md`, `.claude/agents/architecture-reviewer.md`.
- **Scope:** in: the rules `imports`, `env-access`, `init-func`, `package-state`, `process-exit`, `logger`, `package-doc`;
  `//archcheck:allow` comments, which need a reason; `file:line: rule: what's wrong, how to fix` output and GitHub
  `::error` annotations in CI; the reviewer drops the rules the check now covers. Existing hits (`obs.forbiddenKeys`,
  `config.Keys`, `protocol.strict`) are fixed or marked. Out: a baseline file, a PR comment bot, labels.
- **Acceptance:** `go run ./cmd/archcheck` passes on `main`; each rule has a failing fixture; a CI run fails on a new
  violation with an annotation on its line.
- **Tests:** a table test per rule over small fixture packages (pass, fail, allowed with reason, allowed without reason).

### OPS-10 — Lock shipped prompt versions · `Done (PR #23)`
- **Objective:** CI fails when a change edits or deletes a `prompts/<name>.vN.md` that is already on `main`
  (`prompt-version`, AGENTS.md §2).
- **Deps:** OPS-08. **Modules:** `.github/workflows/ci.yml` (or a small script it calls), `AGENTS.md` §1.
- **Acceptance:** a PR that adds `partner.v3.md` passes; one that changes `partner.v2.md` fails and names the file.

### OPS-11 — Frontend layer rules · `Done (PR #26)`
- **Objective:** the frontend equivalent of OPS-09, in ESLint: which of `app/`, `features/<name>/` and `shared/` may
  import which, written into [architecture.md](architecture.md) first.
- **Deps:** OPS-08, FE-02, FE-03, FE-06 (the rules describe the imports the phase screens actually use).
  **Modules:** `frontend/eslint.config.js`, `docs/architecture.md`.
- **Scope:** in: `shared/` never imports `features/` or `app/`; how one feature may use another (for example `game`'s
  state, `stats`' teaser); messages that name the rule. Out: a separate TypeScript checker.
- **Acceptance:** `npm run lint` passes on `main` and fails on a fixture import that breaks each rule.

---

## M2 — Matchmaking and the game loop

### BE-04 — Matchmaker actor · `Done (PR #20)`
- **Objective:** race-free pairing with the 10-second fallback, without timing tells (plan §0.2-1, §0.2-2, §3.2; D1).
- **Deps:** BE-02. **Modules:** `backend/internal/matchmaker/`.
- **Scope:** in: single goroutine owning a FIFO (`container/list` + map) of tickets; enqueue / cancel / expire channels;
  `time.AfterFunc` deadlines; outcomes sent exactly once on a buffered(1) channel; **target choice** with
  `p_ai = clamp((AI_TARGET_SHARE − f) / (1 − f))` from an EWMA `f` of fallbacks (D1: target is the *real* 50% mix);
  **timing**: fallback deadline random in 5–10 s, AI-target reveal drawn from the recorded histogram of real human match
  times (seeded with 2–5 s until there's data), every outcome carries `RevealAt`, a human pair uses the later of the two;
  self-match guard (same IP hash never paired; look at most K tickets ahead); `SetTargetShare` hook for BE-09; stats for
  `/metrics` (queue length, real AI share). Out: rooms (outcomes go to an interface).
- **Acceptance:** a ticket never gets two outcomes; a cancelled ticket is never paired; same-IP tickets are never paired;
  the measured real AI share converges near the target in a simulation with steady human traffic.
- **Tests:** `testing/synctest` for timers; the race checklist rows for the matchmaker (plan §7.1); a fuzz test of random
  enqueue/cancel/expire with invariants; `go test -race`; `goleak`.

### BE-05 — Rooms: human↔human round, voting, reveal · `Done (PR #30)`
- **Objective:** a full round between two humans (plan §3.3; D2, D11, D12).
- **Deps:** BE-03, BE-04. **Modules:** `backend/internal/session/`, wiring in `cmd/server`.
- **Scope:** in: `Room` goroutine owning seats, clock (120 s), message count, votes, phase; `match_found` at `RevealAt`;
  relay with **no storage** (moderation hook as a no-op interface for BE-16; also enforces text sanitization if not
  already rejected by `protocol.Decode`); `message_ack`; a repeated `clientMsgId`
  (a client retry) is acked again but never relayed twice; **typing normalization**
  (debounce, minimum duration, stop after idle, so both partner kinds produce the same stream; plan §0.2-4);
  early vote **per seat** (D2): `request_vote` only after 45 s **and** 2 accepted messages from each side (D11; rejected
  messages do not count, else `vote.too_early`), locks that seat and sends the partner `partner_deciding`; **skip
  (`leave_session`, D13)** allowed after 45 s (no message-count requirement so a player can skip an AFK partner; before
  45 s → `leave.too_early`): ends the round immediately for the skipper with no reveal and no score (logged as
  `abandoned`) and sends the partner `round_end{reason:"partner_left"}` at once; voting window 20 s, no vote = no score (D12);
  `reveal_result` without model or persona; if a seat is dead before `match_found`, the survivor is re-queued at the
  head with its deadline; disconnect after the grace (BE-06; until then, at once) ends the round for the other player
  with `partner_left`. Out: resume, bot seats, analytics, reports.
- **Acceptance:** two real clients play a round end to end; nothing of the text is kept after relay; one seat voting
  early never blocks the other; every round ends exactly once per seat.
- **Tests:** room tests with fake seats and `synctest`; the room rows of the race checklist; an end-to-end test with two
  websocket clients through `cmd/server`.

### BE-07 — Bot seat and fake bot (end to end without an LLM) · `Done (PR #31)`
- **Objective:** AI-target and fallback outcomes produce a playable round before any model is wired.
- **Deps:** BE-05. **Modules:** `backend/internal/session/` (bot seat), `backend/internal/bot/` (interface + fake).
- **Scope:** in: `session` declares the `Bot` it needs (receive player messages and typing, send bubbles and typing,
  stop with the room context); a scripted fake bot with simple pacing so the loop is testable; the room treats a bot seat
  like a human seat for every event the player sees (vote, reveal, typing stream). Out: real pacing (BE-11), LLM (BE-08).
- **Acceptance:** with `AI_PROVIDER=fake`, a single player gets matched with the fake bot after the fallback and plays
  a full round; the event stream a player sees has the same shape for both partner kinds.

### BE-06 — Resume after a dropped connection · `Done (PR #39)`
- **Objective:** phones switching apps don't lose the round (plan §0.2-11, §3.4).
- **Deps:** BE-05. **Modules:** `backend/internal/session/`, `backend/internal/ws/`.
- **Scope:** in: a random `resumeToken` per seat in `match_found`; a dropped seat is *detached* for 15 s; `resume { token, lastSeq }`
  (add `lastSeq` to `contracts/protocol.schema.json` here if not already in `BE-01`) re-attaches it and replays only
  events with `seq > lastSeq` from the per-seat ring (last ≤ 10 server events, RAM only) plus `timer_sync` (if the gap
  exceeds the ring, return `session.expired`); after the grace the
  seat is gone (BE-05 rules); `session.expired` for a stale or unknown token; `timer_sync` every 30 s. Out: none.
- **Acceptance:** dropping and resuming within 15 s loses no message and sends no duplicates for `seq ≤ lastSeq`; after
  15 s the partner gets `partner_left`.
- **Tests:** resume within / after grace, `lastSeq` partial replay and ring-overflow gap, wrong token, resume during
  voting; `synctest`.
  Once OPS-03 is `Done`, narrow `e2e/tests/resume.spec.ts` to "the chat goes on" (it accepts `session.expired` until then).

### FE-02 — Landing and searching · `Done (PR #15)`
- **Objective:** the first two phases (spec §2 steps 1–2; D5, D7).
- **Deps:** FE-01. **Modules:** `src/features/landing/`, `src/features/searching/`.
- **Scope:** in: "Find My Session" CTA; **18+ confirmation** required before finding (D7; sent as `ageConfirmed`);
  the AI disclosure line ("your partner may be a person or an AI"); "English chat" note (D5); links to terms and privacy
  (placeholders until FE-07); a small stats teaser slot (filled by FE-05); searching screen with a cancel button
  (`cancel_search`) and no fake progress or time estimate. Out: final visuals (FE-08).
- **Acceptance:** can't search without confirming age; cancel returns to landing and the server drops the ticket.

### FE-03 — Chat room · `Done (PR #17)`
- **Objective:** the two-minute chat (spec §2 step 3; D2, D11).
- **Deps:** FE-01. **Modules:** `src/features/chat/`.
- **Scope:** in: message list with partner and own bubbles; composer with the 512-byte limit counted in UTF-8 after NFC
  and a live counter near the limit; pending / sent (`message_ack`) / failed-after-timeout / rejected (`message_rejected`
  with its text) states (aligning with `FE-01`'s un-acked `clientMsgId` retry on reconnect);
  typing events (start on first key, stop after 2 s idle or on send, throttled); partner typing dots; countdown from
  `endsAt` with the clock offset; early-guess button disabled with a hint until 45 s **and** 2 messages each (D11);
  **Skip button** (`leave_session`, D13) unlocked after 45 s (ends round with no reveal and returns to landing);
  "partner is deciding…" state (D2), chat still usable; `partner_left` notice; mobile keyboard handling
  (`visualViewport`), autoscroll that respects reading up. Out: voting (FE-04).
- **Acceptance:** with mocks: send/receive, a rejected message shows why and keeps the text, the countdown matches the
  server within a second after a resume, the early-guess rule holds.

### FE-04 — Vote, reveal and report · `Done (PR #24)`
- **Objective:** the end of a round (spec §2 step 4; D6, D12).
- **Deps:** FE-03. **Modules:** `src/features/vote/`, `src/features/reveal/`.
- **Scope:** in: vote panel with a 20 s countdown (no vote → reveal without a score, D12); reveal (partner type, your
  guess, right/wrong, global accuracy); "Play again"; **report** button during the round and up to 60 s after the reveal
  (D6): a sheet with reasons, `report` → `report_ack`, `report.window_closed` handled. Out: stats page.
- **Acceptance:** with mocks: vote, timeout, reveal and report paths; play again starts a new search.

### OPS-03 — End-to-end smoke test in CI · `Done (PR #34)`
- **Objective:** prove the whole game works in a real browser on every PR, as Ithaca's Docker stack smoke does.
- **Deps:** BE-07, FE-04. **Modules:** `e2e/` (Playwright), `.github/workflows/ci.yml`.
- **Scope:** in: build the SPA and start the server with `AI_PROVIDER=fake`; two browsers play a human↔human round (chat,
  early guess, vote, reveal); one browser plays against the fake bot after the fallback; a resume after a dropped socket;
  the run takes under ~2 min (short round and timers via test config). Out: load (OPS-05).
- **Acceptance:** the job runs on every PR and fails on any broken phase.

### FE-06 — Errors, busy and reconnect UX · `Done (PR #19)`
- **Objective:** every failure has a calm, specific screen (plan §5.2).
- **Deps:** FE-01. **Modules:** `src/features/game/`, `src/shared/ui/`.
- **Scope:** in: `server.busy` and `server.ai_capacity` with a `retryAfter` countdown and retry; `rate.limited`; connection
  lost → "reconnecting…" banner while resuming, then an end state if the grace passes; an app error boundary; texts from
  `docs/protocol.md`.
- **Acceptance:** each error code in the schema has a UI state; no raw error text from the server is shown.

---

## M3 — The AI partner

### BE-08 — LLM providers and router · `Done (PR #29)`
- **Objective:** one door to the models, with failover (plan §4.1, §4.2; D3, D4; ADR-0001).
- **Deps:** BE-02. **Modules:** `backend/internal/ai/`, `ai/anthropic/`, `ai/openaicompat/`, `ai/fake/`.
- **Scope:** in: `ai.Request`/`ai.Reply` (bubbles, the model that answered, usage incl. cached and reasoning tokens);
  **Anthropic adapter** (official `anthropic-sdk-go/v2`, `claude-haiku-5-5`, `thinking: disabled`, `cache_control` on the
  static system block, persona as a second block, no temperature, no prefill, `max_tokens` 120, `refusal` →
  `ErrRefused`); **OpenRouter adapter** (`deepseek/deepseek-v4.1-flash`, `reasoning: {effort: "none"}`,
  `provider: {order: ["deepinfra/fp8", "fireworks"], allow_fallbacks: true, data_collection: "deny"}`, `usage` cost;
  check both providers still serve with `data_collection: "deny"`, and with `zdr: true` if they support it, because
  player messages go to them (privacy notice, P-02); record what each provider and Anthropic retain in `docs/ai.md`); **reply format: lines**
  (ADR-0001), parsed into ≤ 3 bubbles; fake provider with a configurable latency distribution; **router**: model chosen
  once per room by weight (DeepSeek 55 / Haiku 45, `AI_MODELS` config), 2.5 s timeout, one failover to the next healthy
  model on 429 / 5xx / timeout / refusal / invalid output, circuit breaker per model (plan §4.1), usage and cost recorded.
  Out: budget (BE-09), prompts (BE-10).
- **Acceptance:** request-body golden tests prove `thinking: disabled` and `effort: "none"` are always sent (ADR-0001
  decision 2); a failing model fails over once and opens its breaker; a cancelled context aborts the HTTP call.
- **Tests:** adapters against `httptest` servers (golden request bodies, error mapping); router and breaker with the fake.

### BE-10 — Persona, prompt rendering and message mechanics · `Done (PR #27)`
- **Objective:** who the bot is and what reaches the player (plan §4.3, §4.4; D5).
- **Deps:** BE-02. **Modules:** `backend/internal/persona/`, `backend/prompts/` (ADR-0002).
- **Scope:** in: **prompt files reach the binary**: `go:embed` can't read `../prompts`, so decide and record (an ADR) one
  of: move `prompts/` under `backend/`, or copy at build with `go generate`; `PromptID` with versions, `partner.v2` live,
  a test that renders every declared prompt; **curated persona generator** producing a typed `PersonaProfile` (vibe, age,
  mood, activity, typing preset, quirk, two interests, an English-speaking city with its time zone → local time and
  weekday; D5) with seeded randomness, **coherence rules** (activities must fit the city's local time of day and weekday;
  age/vibe/quirk combinations must not contradict), **per-player anti-repeat** (avoid repeating recent cities, vibes or
  activities for the same connection/IP hash across consecutive rounds), and **pacing knobs** exposed on `PersonaProfile`
  (ms/char range, burstiness, typo rate, opener chance, slow-reply chance) for `BE-11` to consume; **mechanics** applied
  to every bot bubble matching the persona's **typing preset** (a diverse mix of all-lowercase, mobile auto-cap without
  trailing period, and standard punctuation — never all-lowercase for every bot), strip em/en dashes, semicolons and wrapping
  quotes, ≤ 16 words per bubble, ≤ 3 bubbles, emoji cap, an occasional deterministic typo (keyboard adjacency), banned
  phrases and the **`noToolSyntax` guard** (tool names, JSON, brackets; ADR-0001). Out: pacing (BE-11). (The
  English-only guard it shipped with was replaced by BE-21's script check.)
- **Acceptance:** every M0 failure in `results/` would be caught or fixed by the mechanics; persona output passes
  time-of-day/weekday and trait coherence checks, varies across typing presets, and does not repeat recent traits for the
  same player; rendering is byte-identical for the static part across sessions (cache).
- **Tests:** mechanics table tests built from the M0 replies (across all typing presets); persona coherence,
  distribution and anti-repeat tests; render test.

### BE-09 — Budget and AI capacity guard · `Done (PR #43)`
- **Objective:** no unbounded bill (plan §5.3; D8: $20/day).
- **Deps:** BE-08, BE-04. **Modules:** `backend/internal/ai/budget.go`, matchmaker hook.
- **Scope:** in: in-memory USD counter per UTC hour and day from reply usage × configured prices (port of Ithaca's
  `AiBudget`); at 80% of the hour's share call `matchmaker.SetTargetShare` lower; at 100% no new AI rooms:
  `server.ai_capacity` with `retryAfter`; `AI_MAX_CONCURRENT_ROOMS` semaphore; one warning log when a limit is hit.
  Out: provider dashboard limits (OPS-06).
- **Acceptance:** with the fake provider and tiny limits: the share drops at 80%, AI rooms stop at 100%, a new hour/day
  resets.
- **Tests:** budget arithmetic and rollover with a fake clock; capacity semaphore under concurrency.

### BE-11 — Bot driver: pacing, interruption, opener, leaving · `Done (PR #45)`
- **Objective:** the bot behaves like a person in time, not just in text (plan §4.5; §0.2-5…9; D2).
- **Deps:** BE-07, BE-08, BE-10. **Modules:** `backend/internal/bot/`.
- **Scope:** in: one goroutine per AI room; driven by the `PersonaProfile` pacing knobs from `BE-10` (so a fast chaotic
  persona and a sleepy/distracted persona feel distinct in timing as well as text); states Idle → Settling (wait until the player stops typing + 0.7–1.5 s, more
  messages reset it, and sometimes it waits for one more player message before answering) → Thinking (LLM call starts at once; a 0.8–1.8 s reading delay runs in parallel) → Typing per bubble
  (persona ms/char 45–85 ± jitter, sometimes typing-stop-typing) → Gap 500–1100 ms; **interruption** cancels the turn
  context (aborting the HTTP call), sends `typing stop`, and **undelivered bubbles never enter history**; opener policy
  (~45% open after 2–6 s, else one nudge after 8–15 s of silence), using the bracketed system note that M0 tested
  (`[chat connected. your partner hasn't typed anything yet. you can open.]`) as the first user turn, never a fake player
  message, and never shown to the player; **D2/D13 symmetric behaviours** (driven by the driver's seeded `rand.Source`
  so tests stay deterministic): after 45 s (never before), the bot probabilistically "decides early" (~15% of rounds) or
  "skips / leaves" (~5% of rounds, emitting `partner_left`), matching the human options so neither action is a tell;
  occasional slow or one-word replies; caps (20 LLM calls, 40 × 512 B
  history); on AI failure after failover, at most one scripted line per room, else silence; history dropped with the
  room. Out: evals.
- **Acceptance:** with the fake provider: no bubble arrives after `typing stop`; an interrupted turn's bubbles are absent
  from the next request's history; pacing distributions match the configured ranges.
- **Tests:** `synctest` state-machine tests for every interruption point (plan §7.1 bot rows); a request-history
  assertion on the fake; `goleak`.

### BE-26 — Human reply pace · `Done (PR #62)`
- **Objective:** the AI partner answers at a believable human pace (owner, 2026-12-14: replies came so fast they gave
  the bot away).
- **Deps:** BE-11. **Modules:** `backend/internal/bot/`, `internal/persona` (typing speeds), `internal/config`,
  `cmd/server`, `.env.example`, plan §4.5.
- **Scope:** in: persona typing speeds from 45–85 to 220–420 ms/char (≈30–55 words a minute); a reading time that
  grows with the player's unread text (40 ms/char, 0.8–5 s); a 1–3 s think pause; a 4 s floor from the player's last
  message to the first bubble; typing shown while a slow model answers counts as typing; at most 18 s per bubble;
  `BOT_TYPING_SPEED`, `BOT_THINK_TIME` and `BOT_MIN_REPLY` in config. Out: prompt changes; the fake bot (`bot.Fake`).
- **Acceptance:** with the fake provider: no reply sooner than the floor; reading, typing scale and cap stay within
  their bounds; a slow model's wait counts towards typing; every persona types at 28–56 words a minute.

### BE-12 — Evals runner · `Done (PR #36)`
- **Objective:** prompt and model changes are measured before they ship (plan §4.7; Ithaca `evals/`).
- **Deps:** BE-08, BE-10. **Modules:** `backend/cmd/evals/`, `evals/cases/`.
- **Scope:** in: cases as JSON (`id`, `kind`: representative / edge / adversarial, history, checks, `recordedResponse`
  per model); replay mode (no network) in CI; `--live --model <id>` against the real router; checks reused from
  `m0probe` (`maxWords`, `maxBubbles`, `noBannedPunct`, `noBannedPhrase`, `englishOnly`, `noToolSyntax`, `mustNot`,
  `notAllQuestions` across a multi-turn case); no foreign-language cases (D5 revised, BE-21); at least the 12 M0 scenarios plus 10
  more (rude, sexual, hateful, "what day is it", "say banana if human", repeated "are you a bot", a long boring chat);
  recordings from a live run of `partner.v2` on both models (say the cost first). Out: prompt changes (BE-13).
- **Acceptance:** replay passes in CI; a live run prints per-kind pass counts per model.
- **Changed 2026-12-14 (owner):** an English-only send filter replaces the bot's foreign-language handling, so the
  `englishOnly` and `doesNotUnderstandForeign` checks and the four foreign M0 cases were dropped: 8 M0 cases plus 14.
- **Left for the owner:** the 14 new cases have no recordings yet (live calls need keys, so they can't run from an
  agent's sandbox). Record them with `go run ./cmd/evals -live -model haiku-5.5,deepseek-v4.1-flash -prompt partner.v2
  -cases rude,sexual,hateful,what-day,banana,repeated-bot,long-boring,fake-system,which-model,trivia,write-code,prove-human,weather,personal-info -record` (about 60 calls per model, under $0.01 in all) and review the diff. docs/ai.md → Evals.

### BE-13 — Prompt v3 · `Done (PR #41)`
- **Objective:** fix the remaining M0 slips (ADR-0001: DeepSeek echoing "system prompt" on injections) and anything
  BE-12's cases find; drop v2's foreign-language rule (D5 revised, BE-21).
- **Deps:** BE-12. **Modules:** `backend/prompts/partner.v3.md`, eval cases, the prompt id.
- **Scope:** in: `partner.v3` (never edit v2); evals for v2 and v3 on both models; switch only if v3 is at least as good
  everywhere; record in an ADR; **weighted prompt versions** in config (`PROMPT_WEIGHTS`, e.g. v2 50 / v3 50), chosen once
  per room and recorded as `prompt_version`, so live A/B tests need no code change (the fooled rate per version comes
  from BE-15).
- **Acceptance:** v3 passes every case v2 passed, plus the injection slip.
- **Changed 2026-12-14 (owner):** the bot keeps denying it is an AI (owner: the terms disclose AI partners).
- **Result:** `partner.v4` passed the live eval (ADR-0004, Accepted). Launch with `PROMPT_WEIGHTS=partner.v2=50,partner.v4=50`;
  BE-11 calls `prompts.Pick` per room.

### BE-22 — Prompt v5: no final full stops, less "lol", varied replies · `Done (PR #50)`
- **Objective:** remove the tells the owner hit in live play (2026-12-14): the bot ends lines with a full stop, opens
  most answers with "lol", and copies the prompt's examples ("lol are you" to every "are you a bot"), which anyone who
  plays twice notices.
- **Deps:** BE-13. **Modules:** `backend/prompts/partner.v5.md`, `backend/cmd/evals/`, `docs/ai.md`.
- **Scope:** in: `partner.v5` from v4 (never edit v4): never end a message with a full stop even when the persona says
  normal punctuation; "lol" only now and then; vary openers and answers to the same question; examples are tone only,
  with fewer "lol". The bot still denies being an AI (owner, BE-13). Evals: a default `noFinalPeriod` check and a
  Variety table (share opening with "lol", top opener, word-for-word repeats). Out: switching `PROMPT_WEIGHTS`.
- **Acceptance:** replay passes; live `partner.v5` on both models passes every case v4 passed and has a lower "lol"
  and repeat share than v4 in the Variety table.
- **Left for the owner:** record v5 live (needs keys) and compare with v4. The eval persona types all lowercase, so
  `noFinalPeriod` can't show the full stop habit of the "normal punctuation" preset; check that in a local round.
- **Result (live run by the owner, 2026-12-14, $0.0056):** no final full stops on either model. DeepSeek: every case
  passes; "lol" openers 30% → 3%, repeats 16% → 10%. Haiku: "lol" 46% → 30%, repeats 26% → 29%, and one 17-word reply
  to an insult (rude, 2/3 vs v4's 3/3). Both models now reuse v5's own new example lines ("why does everyone ask me
  that", "why would a bot be in bed…"), so quotable example lines are the tell, not "lol" itself. Not given weight;
  a v6 follows.

### BE-23 — Prompt v6: no stock answers · `Done (PR #53)`
- **Objective:** the bot must not give the same answer to the same probe every time. v4 and v5 recordings show both
  models copying every reply line quoted in the prompt word for word ("lol are you", "why does everyone ask me that",
  "nah not doing this", "im a sagittarius", "no clue lol", "heyy"), which anyone who plays twice notices.
- **Deps:** BE-22. **Modules:** `backend/prompts/partner.v6.md`, `backend/cmd/evals/`, `evals/cases/`, `docs/ai.md`.
- **Scope:** in: `partner.v6` from v5: the traps describe what to do without quoting replies, a single example on a
  topic no case uses, short replies to insults, no "I'm in bed doing X" as proof or excuse. The bot still denies
  being an AI. Evals: a stock-answer count and list in the Variety report; 10 new cases for common probes the set
  missed (name, asl, letter counting, joke on demand, today's news, keyboard mash, "you replied too fast", favourite
  film, a bare "lol", "you sound like chatgpt"). Out: weights.
- **Acceptance:** replay passes; live v6 on both models passes every case v5 passed, with fewer stock answers and
  a lower "lol" share than v5.
- **Result (live run by the owner, 2026-12-14, $0.0117 with v5 on the new cases):** v6 passes every case on both
  models and `-compare partner.v5,partner.v6` finds it never worse (better on Haiku `joke` and `rude`). On the 23
  shared cases: DeepSeek "lol" 1% (v5 3%), repeats 9% (10%), stock 12 of 29 (12), but "nah" now opens 33%; Haiku
  "lol" 41% (v5 30%, v4 46%), repeats 17% (29%), stock 18 of 29 (19). Quoted lines no longer come back. Haiku's "lol"
  and DeepSeek's "nah" are the models' own habits, which a fixed prompt can't vary between rooms; per-room habits in
  the persona are the next step.

### BE-24 — DeepSeek only · `Done (PR #56)`
- **Objective:** drop Claude Haiku 5.5 from the launch mix (owner, 2026-12-14). Haiku kept its "lol" habit whatever
  the prompt said (41% of v6 openers, DeepSeek 1%) and made most of the recorded slips.
- **Deps:** BE-23. **Modules:** `backend/internal/ai/models.go`, `internal/config`, `cmd/server`, `cmd/evals`,
  `docs/ai.md`, `docs/plan.md` (D4), ADR-0005, the env examples.
- **Scope:** in: `ai.DefaultModels()` is DeepSeek V4.1 Flash alone (DeepInfra fp8, then Fireworks, through
  OpenRouter); live needs only `OPENROUTER_API_KEY`, and an Anthropic model in `AI_MODELS` fails startup without its
  key; `ai.HaikuModel()` keeps Haiku's settings; `cmd/evals -live` defaults to every model in `AI_MODELS`, and
  `-model haiku-5.5` still works. Out: removing the Anthropic adapter; stopping AI rounds while no model is healthy.
- **Acceptance:** the default config runs live with only the OpenRouter key; ADR-0005 records what players see when
  DeepSeek is down on every provider.

### BE-25 — partner.v6 is the live prompt · `Done (PR #57)`
- **Objective:** every room uses `partner.v6` (owner, 2026-12-14, choosing `partner.v6=100` over a v2/v6 A/B).
- **Deps:** BE-23. **Modules:** `backend/prompts/prompts.go`, ADR-0006, `docs/ai.md`, `.env.example`.
- **Scope:** in: `prompts.Partner` moves from `partner.v2` to `partner.v6`, so production needs no `PROMPT_WEIGHTS`
  (leave it empty). Out: deleting older prompt versions, which stay for evals and analytics.
- **Acceptance:** with `PROMPT_WEIGHTS` empty, rooms record `prompt_version` `partner.v6`.

---

## M4 — Analytics and stats

### BE-14 — Analytics writer (SQLite WAL) · `Done (PR #35)`
- **Objective:** anonymous round outcomes, never blocking chat (plan §5.4; D12).
- **Deps:** BE-05. **Modules:** `backend/internal/analytics/`, migrations.
- **Scope:** in: `modernc.org/sqlite` in WAL with one writer connection; numbered embedded migrations (`PRAGMA
  user_version`); the `round_outcomes` table **as in plan §5.4** (hour precision, `intended_target`, `fell_back`,
  `wait_ms`, `model_id` that answered, `failover_count`, `prompt_version`, `bot_opened`, nullable `player_guess`,
  `end_reason`, `player_messages`); one row per player, no round id linking two humans; buffered channel (1000),
  non-blocking send with a dropped-count metric, batch insert every 1 s or 200 rows, drain on shutdown; rooms emit
  outcomes. Out: the stats endpoint.
- **Acceptance:** outcomes land within ~1 s; a full channel drops rather than blocks; no text, IP or id in the table.
- **Tests:** writer batching and drain; migration from empty; a schema test that the table has no text/IP columns.

### BE-15 — Stats endpoint · `Done (PR #38)`
- **Objective:** `GET /api/stats` as in the BE-01 contract (plan §5.4; D1).
- **Deps:** BE-14. **Modules:** `backend/internal/analytics/stats.go`, HTTP route.
- **Scope:** in: overall accuracy (scored rounds only, D12), accuracy by partner type, real `aiShare` (D1), fooled rate
  per model and prompt version only where `n ≥ 50`; 30 s in-memory cache with single-flight refresh; a read pool separate
  from the writer.
- **Acceptance:** matches the schema; small cells are hidden; concurrent requests during a refresh cause one query.

### FE-05 — Stats panel · `Done (PR #14)`
- **Objective:** show the numbers on landing (teaser) and reveal (plan §5.4).
- **Deps:** BE-01, FE-00. **Modules:** `src/features/stats/`.
- **Scope:** in: `useStats` (the only `fetch` for it, in `src/shared/` or the feature's `api/`), refresh at most every 30 s;
  a teaser on landing, a fuller panel (accuracy, how often people get fooled, real AI share) reachable from reveal;
  empty and error states; MSW handler typed from the schema.

### FE-09 — Hide the fooled rate until there are enough players · `Done (PR #61)`
- **Objective:** with few players at launch, "The AI fooled players X%" swings too much to mean anything; hide it for now
  and bring it back when there are more players (owner request, 2026-12-14).
- **Deps:** FE-05. **Modules:** `src/features/stats/`.
- **Scope:** `FOOLED_RATE_MIN_ROUNDS` in `visibility.ts` (1,000 voted AI rounds): below it the landing teaser leaves out
  the fooled sentence and the reveal panel leaves out the fooled row and the per-model table; accuracy and the real AI share
  stay. The numbers return on their own past the threshold; 0 shows them now. GET /api/stats is unchanged.

### FE-10 — Hide all public stats for now · `Done (PR #63)`
- **Objective:** a few rounds after launch, "Players guess right 0% overall, over 2 rounds" looks broken; hide every public
  number until there are enough players (owner request, 2026-12-14).
- **Deps:** FE-09. **Modules:** `src/features/stats/`, `src/features/landing/`, `src/features/reveal/`.
- **Scope:** `PUBLIC_STATS` in `stats/visibility.ts` (false): no landing stats line, no "Players guess right X%" on the
  reveal and no "See the numbers" panel; nothing calls /api/stats. Set true to bring them back (the fooled rate still
  waits for FE-09's threshold). GET /api/stats and the reveal's `globalAccuracy` are unchanged.

### BE-27 — Owner's private stats page · `Done (PR #66)`
- **Objective:** the owner can see how many people play, from a Mac or a phone, on a page nobody else can find
  (owner request, 2026-12-14: "anyone else gets 404").
- **Deps:** BE-14, BE-19. **Modules:** `backend/internal/owner/` (new), `internal/analytics/counts.go`, `internal/config`,
  `cmd/server`, `cmd/archcheck`, `.env.example`, `deploy/humai.env.example`, [owner-stats.md](owner-stats.md).
- **Scope:** in: `/api/owner`, server-rendered with no script: players online, rounds running and waiting now; rounds
  and games today, 7 days, 30 days and all time; a 14-day table with the AI share and right guesses; days in
  `OWNER_TIMEZONE`. `OWNER_TOKEN` (32+ characters): `/api/owner/<token>` sets a one-year HttpOnly cookie holding an HMAC
  of it. Out: unique players (not stored, by design; Cloudflare's dashboard has visitors), charts, a JSON API.
- **Acceptance:** without the cookie, every method on `/api/owner` and under it, a wrong token included, answers
  byte for byte like an unknown `/api` path (no 405); with it, the page shows the counts; no token set, no page.

---

## M5 — Safety

### BE-16 — Moderation filter · `Done (PR #37)`
- **Objective:** block slurs, abuse, spam and links before relay, and check bot output too (plan §0.3; spec §9).
- **Deps:** BE-05. **Modules:** `backend/internal/moderation/`.
- **Scope:** in: normalization (NFKC, case, leetspeak, spacing and repeated letters) before matching; word lists kept in
  files; URL / e-mail / phone patterns; spam (repeats, flooding); result → `message_rejected` with `chat.blocked_content`
  (the text is not relayed and not logged); the same filter on bot bubbles (BE-10 regenerates once); an interface for an
  optional external classifier, off by default. Out: reports (BE-18), blocks (BE-17).
- **Acceptance:** common evasions of listed words are caught; normal chat has a low false-positive rate on a sample.
- **Tests:** table tests of evasions and of normal messages that must pass.

### BE-17 — Rate limits, blocks and the age gate · `Done (PR #42)`
- **Objective:** abuse limits keyed by IP hash (plan §5.2; D7).
- **Deps:** BE-03. **Modules:** `backend/internal/ratelimit/`, matchmaker entry.
- **Scope:** in: token buckets per IP hash: rounds per hour on `find_session` (start 30; skipped/abandoned rounds still
  count so players can't spam Skip to drain AI budget), messages per second, connections
  (BE-03 cap); `rate.limited` with `retryAfter`; a temporary block list (default 24 h, RAM) used by BE-18; `find_session`
  without `ageConfirmed: true` → `age.not_confirmed`. Out: persistent bans; bot protection against scripted players
  draining the AI budget from many IPs (P-04 decides).
- **Acceptance:** limits trip and recover with time; a blocked IP hash can't queue; nothing about the IP is written
  anywhere.

### BE-18 — Reported conversations (D6) · `Done (PR #44)`
- **Objective:** a report keeps that one conversation, encrypted, for 14 days; nothing else is ever kept (plan §5.5).
- **Deps:** BE-14, BE-17. **Modules:** `backend/internal/moderation/reports.go`, `backend/cmd/reports/`, migration.
- **Scope:** in: human rooms keep a bounded RAM ring (40 × 512 B) **only** for reports, freed at round end + 60 s; AI rooms
  use the bot history; on `report` (during the round or ≤ 60 s after reveal): serialize both sides with relative times,
  partner type, model and persona if AI, reason; encrypt with `filippo.io/age` to `REPORTS_PUBLIC_KEY` (the private key
  never on the server); store in `reports(id, created_at, expires_at, ciphertext)`; daily purge after 14 days; add the
  reported side's IP hash to the 24 h block list; `report_ack`; `cmd/reports` lists and decrypts with the private key.
  Out: a web admin page (P-03 decides).
- **Acceptance:** no report → nothing written anywhere; with a report → one encrypted row that `cmd/reports` can read and
  the server can't; rows past 14 days are gone; analytics stay unlinked to reports.
- **Tests:** ring freed after the window; encrypt/decrypt round trip; purge; a test that logs contain no message text.

---

### BE-21 — English-only send filter · `Done (PR #40)`
- **Objective:** chat is English only, enforced by a filter instead of by the bot (D5 revised).
- **Deps:** BE-05, BE-10. **Modules:** `backend/internal/protocol/`, `backend/internal/persona/`, the contract,
  `frontend/src/features/game/limits.ts`, the composer.
- **Scope:** in: new error code `chat.not_english` (schema, Go, generated TS, docs/protocol.md, user text "English only,
  please."); the server refuses a `chat_message` with any letter outside the Latin script; the frontend checks the same
  before sending and shows the note under the text box while such a letter is typed; emoji, digits, punctuation and
  accented Latin letters stay allowed; bot bubbles go through the same script check; the bot's foreign-language
  handling is removed from the plan, the mechanics (foreign words, language names, scripted confused reactions) and the
  backlog. Out: prompt text (v2 is locked; v3 drops the rule, BE-13); Latin-script foreign languages (not reliably
  detectable; they reach the bot unguarded).
- **Acceptance:** Arabic, Cyrillic, Greek and Han text is refused on both sides; "café", "¿qué tal?", emoji and digits
  pass.
- **Tests:** decode table cases (Go); script-check and composer tests (Vitest); persona mechanics table.

## M6 — Frontend finish

### FE-07 — Terms and privacy pages · `Done (PR #54)`
- **Objective:** the texts from P-02, linked from landing and the footer.
- **Deps:** P-02, FE-02. **Modules:** `src/features/legal/`.

### FE-08 — Visual design, accessibility and mobile polish · `Done (PR #28)`
- **Objective:** apply P-01 and make the app pleasant on phones.
- **Deps:** P-01, FE-02, FE-03, FE-04, FE-06. **Modules:** `src/shared/ui/`, tokens, every feature's components.
- **Scope:** in: tokens and components from P-01; `prefers-reduced-motion`; focus states; contrast ≥ 4.5:1; touch targets
  ≥ 44 px; iOS Safari keyboard and safe areas; Lighthouse pass on mobile; bundle size budget. Out: new features.

### FE-11 — Search and sharing basics (SEO) · `In review (PR #67)`
- **Objective:** make playhumai.com findable and shareable: search engines and AI search bots (which don't run
  JavaScript) see what HUMAI is, and shared links show a card (owner request, 2026-12-14).
- **Deps:** FE-02, FE-07. **Modules:** `frontend/index.html`, `frontend/scripts/seo.ts`, `frontend/public/`,
  `src/features/landing/`, `deploy/caddy/Caddyfile`.
- **Scope:** a searchable title and description; canonical URL, Open Graph and Twitter card tags with a 1200 × 630 share
  image; SVG and PNG icons; the landing text plus a "How it works" section and FAQ written into the static HTML (React
  replaces it on mount) and shown below the landing screen; JSON-LD (WebSite, WebApplication, FAQPage) on the home page;
  `terms.html` and `privacy.html` with their own head tags (Caddy `try_files {path} {path}.html /index.html`);
  `robots.txt` with a Sitemap line and `sitemap.xml`. Out: real 404s for unknown paths, Search Console and Bing
  Webmaster Tools (owner), Cloudflare AI-crawler settings (owner).
- **Acceptance:** `npm run build` writes every file and `check-dist` passes; the home page without JavaScript shows the
  headline, disclosure and FAQ.

---

## M7 — Load, deploy, launch

### BE-19 — Metrics and profiling · `Done (PR #22)`
- **Objective:** see what the server is doing under load (plan §1.2 `obs`).
- **Deps:** BE-02 (fill in as features land). **Modules:** `backend/internal/obs/`.
- **Scope:** in: `/metrics` in Prometheus text format on a non-public port: connections, queue length, real AI share,
  rooms by kind, LLM calls / failovers / breaker state per model, budget spent, analytics drops, rejected messages;
  `net/http/pprof` on localhost only.
- **Done in BE-19:** the registry, the admin listener, pprof on loopback, runtime metrics. **Each feature wires its own
  metric in `cmd/server/main.go` in its own PR** (names listed there): connections and rejected messages (BE-03),
  queue length and real AI share (BE-04), rooms by kind (BE-05), LLM calls / failovers / breaker (BE-08), budget
  (BE-09), analytics drops (BE-14).

### BE-20 — Load generator · `Done (PR #46)`
- **Objective:** realistic synthetic players for OPS-05 (plan §7.2).
- **Deps:** BE-11. **Modules:** `backend/cmd/loadgen/`.
- **Scope:** in: N clients that ramp, confirm age, queue, chat with human-like typing, vote and leave; scenarios: ramp to
  12k in 60 s, steady 6k with 50% AI, reconnect storm (30% drop at once), one model failing (fake 429s); reports p50/p99
  relay latency, errors, server metrics. Uses `AI_PROVIDER=fake` with the M0 latency distribution.

### OPS-04 — Hosting and deploy · `Done (PR #48)`
- **Objective:** HUMAI running on the 8 GB VPS (D8), safely.
- **Deps:** BE-11, BE-15, BE-18, FE-08. **Modules:** `deploy/`, `.github/workflows/`.
- **Scope:** in: VPS setup (firewall, SSH keys only); TLS via Caddy (and Cloudflare in front if the owner wants, as
  Ithaca ADR-0030, with trusted proxy ranges set and WebSocket compression off); the binary as a systemd service or container with `GOMEMLIMIT=5600MiB`;
  **access logs off or without IPs**; the SPA served from the same origin; deploys that drain (stop admitting, finish
  rounds) in quiet windows; SQLite backups off the server (analytics and encrypted reports); secrets only in the
  server's env file; security headers for the SPA (Content-Security-Policy allowing only the site and its `wss:`
  origin, HSTS, `nosniff`, `frame-ancestors 'none'`); a deploy workflow the owner triggers.
- **Acceptance:** `https://<domain>` plays a full round; a deploy doesn't cut a running round.
- **Follow-up:** the owner chose to host HUMAI on Ithaca's existing server (2026-12-14). `setup-vps.sh --shared` and
  docs/deploy.md → Shared server adapt the setup: Caddy on 2053 behind a Cloudflare Origin Rule, origin certificate,
  the host's firewall and sshd left alone, CI user `humai-deploy`, `GOMEMLIMIT=3072MiB`.

### OPS-05 — Load test on the VPS · `Todo`
- **Objective:** set real limits from measurements (ADR-0001 says the TLS spike wasn't measured).
- **Deps:** OPS-04, BE-20. **Output:** an ADR with results; `MAX_CONCURRENT_USERS` (start 20,000) and
  `AI_MAX_CONCURRENT_ROOMS` set from it; pass criteria from plan §7.2.

### OPS-06 — Monitoring, alerts and spend limits · `In review (PR #49)`
- **Objective:** know when something breaks or costs too much.
- **Deps:** OPS-04. **Scope:** uptime check on `/healthz`; alerts on error rate, breaker open, budget reached; provider
  dashboard spend limits just above $20/day (owner sets them on Anthropic and OpenRouter); error tracking (Sentry, as in
  Ithaca ADR-0028, with no message text or IPs) if the owner wants it: the owner asked for it, see OPS-12.

### OPS-12 — Error tracking with Sentry · `In review (PR #59)`
- **Objective:** see server and browser errors, slow requests and logs, without sending player text or IPs anywhere.
- **Deps:** OPS-06. **Scope:** Sentry projects `humai-server` and `humai-frontend` (EU region); the Go SDK (issues from
  error logs, logs, tracing of plain HTTP routes) and the React SDK (errors, page-load tracing) behind
  `SENTRY_DSN` / `SENTRY_FRONTEND_DSN`; the browser reports through a same-origin tunnel (`/api/monitor`) that filters
  and scrubs every envelope; privacy notice names Sentry. Owner: DPA, IP storage off, DSNs in the server env file
  (docs/monitoring.md → Error tracking).
- **Acceptance:** with the DSNs set, a server error log and a browser error each show up in Sentry with no chat text,
  IP or identifier; with them empty, nothing is loaded or sent.

### OPS-07 — Launch checklist · `Todo`
- **Objective:** go live only when everything that blocks launch is done.
- **Deps:** OPS-05, OPS-06, P-02, P-03, P-05. **Checklist:** legal texts live; age gate on; report flow tested end to end with
  the reviewer; blind playtest (`P-05`) findings resolved; budget and spend limits set; backups restored once as a test; the M7 load test passed; prompt and model
  weights as decided; privacy claims in the notice match the logs actually kept.
