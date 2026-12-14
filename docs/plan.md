# HUMAI (HumanOrAI): Implementation Plan

Status: owner decisions recorded (§8) · 2026-12-13 · next step: M0 model test
Inputs: `humai_specification_and_requirements.md` (written by another agent, checked here rather than taken as given) and the Ithaca repository (`osamashtayat/lthaca`) as the reference project.

How to read this: **§0 is the review of the spec**: what's wrong, what's risky, what's missing. **§1–§7 are the seven deliverables** from spec §10, already changed to fix §0. **§8 records the owner's decisions** (D1–D12); the sections above already follow them.

---

## 0. Spec review: what holds, what doesn't, what's missing

### 0.1 Claims checked against current sources

| Spec claim | Finding | Effect on the plan |
|---|---|---|
| "DeepSeek V4.1 Flash, `deepseek/deepseek-v4.1-flash`" | **Exists** on OpenRouter, served by ~25 providers. Prices differ by provider: roughly $0.02–0.58 per M input tokens and $0.20–2.40 per M output. A dated snapshot `deepseek-v4.1-flash-1017` also exists. Accepts `tools` and `reasoning`. | Pin both the snapshot **and** the provider, or quality and price will change under you. |
| "Claude Haiku 5.5, `anthropic/claude-haiku-5.5`" | **Exists** (`claude-haiku-5-5` direct). $0.10 / $0.50 per M input/output (prompts ≤100K tokens). Rejects (400) temperature and other non-default sampling settings, `budget_tokens` and assistant prefill, so the spec is **right** about those. **But the spec misses the important part:** Haiku 5.5 **thinks by default** (adaptive, effort `medium`). Just leaving out the old thinking budget leaves thinking **on**. Thinking tokens count against `max_tokens`, so a 60–90 token cap would be used up by thinking, and replies would come back empty or cut off. | Send `thinking: {type: "disabled"}` explicitly. That's allowed at effort ≤ high. Confirm it with a live call in M0. |
| "GLM 5.3 Flash, `z-ai/glm-5.3-flash`, pin Fireworks or CoreWeave" | **Exists.** Fireworks and CoreWeave are both listed providers. **Several sources (Z.ai docs, a GitHub PR, OpenRouter integration issues) say GLM 5.3 forces thinking on: `thinking: disabled` returns a 400.** That contradicts spec §5 ("set reasoning effort to none across all models"). | GLM may not meet the "no reasoning tokens, ≤2.5 s" requirement. Measure it in M0. If thinking can't be turned off, drop GLM or replace it. **Decided (D4): drop GLM if confirmed.** |
| "Prompt caching: ~250-token static prefix + ~75-token persona" | **This won't cache.** Haiku 5.5's minimum cacheable prefix is 512 tokens. Other providers' minimums are similar or higher (commonly 1,024). OpenRouter also spreads requests across providers, and each provider keeps its own cache. | Make the static part ≥ 600–800 tokens on purpose: style examples also improve quality. Keep provider routing sticky for each session. Don't count on caching savings: at these prices a whole session costs fractions of a cent (§4.6). |
| "`max_tokens` 60–90 including tool-call JSON" | Tool-call JSON adds 20–35 tokens of overhead. Three 14-word bubbles plus JSON can run past 90. A cut-off reply is invalid JSON, so it lands in the fallback path. | Cap at ~120 tokens and enforce the word and bubble limits in code (§4.4). |
| "coder/websocket vs gorilla" | Both are fine. coder/websocket is idiomatic about `context`, safe for concurrent writes, and actively maintained. The difference in memory per connection is small (a few KB). Gorilla exposes `WriteBufferPool`; coder/websocket pools its buffers internally. | **Choose coder/websocket.** The spec's "use `sync.Pool` for WS buffers" requirement is premature: add pooling only if a profile shows a need. |
| "12,000 concurrent users on a 2 GB VPS" | WebSocket memory isn't the limit (~20–40 KB per connection ≈ 0.5 GB). **The real limits are** TLS handshake CPU during a spike on 1–2 vCPU, and **LLM provider rate limits**: 6,000 AI rooms × ~0.1 calls/s ≈ 600 calls/s ≈ 36k RPM. | `MAX_CONCURRENT_AI_ROOMS` is the real limit. Load-test both (§7). |

### 0.2 Design flaws in the spec

1. **Timing tells players who they got.** AI-target matches are revealed at 2–5 s. Human-fallback matches are revealed at *exactly* 10 s. Real human matches arrive whenever. Players will learn that a 10-second wait means AI. **Fix:** randomize the fallback deadline (e.g. 5–10 s). Draw the AI-target delay from the *recorded* distribution of real human match times (an online histogram the matchmaker keeps). Hold every human match until a minimum reveal time drawn from that same distribution.
2. **"50/50" isn't 50/50.** The real AI share = p + (1−p)·f, where f is the chance no human shows up within the window. At low traffic f ≈ 1, so nearly every round is AI. Players who notice will always guess "AI" and the game is broken. **Fix:** the matchmaker tracks f (EWMA) and sets p = max(0, (target − f)/(1 − f)), so the *real* mix stays close to the target when traffic allows. Log the real mix (§5). **Decided (D1): real 50% mix.**
3. **Two humans in one room isn't specified.** Questions the spec doesn't answer: if one player guesses early or disconnects, what does the other see? "Partner left" tells the other player they had a human (bots never leave). **Decided (D2)**, see §3.3.
4. **Typing indicators can give the bot away.** Human clients send typing events with real-world timing (start, pause, delete, stop without sending). The bot sends neat ones. **Fix:** the server **normalizes human typing signals** (debounce, minimum duration, stop after idle) so both kinds of partner produce the same event stream. The bot sometimes shows "typing, stop, typing" too.
5. **Who speaks first?** The spec doesn't say. A bot that always opens, or never opens, is a tell. Persona policy: open within 2–6 s some of the time, otherwise wait, then nudge ("hello?") after 8–15 s of silence.
6. **Bots that answer everything are a tell.** People ignore a message, reply late, or double-text. Add a small chance of a slow reply, a one-word reply, or waiting for the human's next message before replying.
7. **Bots have no sense of time and place.** "What time is it there?" and "what day is it?" are classic traps. The persona block needs the current date, a plausible local time and city consistent with the persona, and the day of the week. These go at the *end* of the prompt so they don't break the cached prefix.
8. **The bot doesn't wait for the human to finish.** Humans often send 2–3 bubbles in a row. The bot should start its turn only after the human stops typing plus ~0.7–1.5 s, not on the first bubble. That also cuts LLM calls.
9. **Undelivered bubbles must never enter history.** When the bot is interrupted, bubbles it hasn't sent are dropped. The next LLM call must see only what the human actually saw, or the bot will refer to things it "said" that the player never read.
10. **Players can match themselves.** Someone opens two tabs, or two friends queue together, and they know it's a human. **Fix:** never pair two tickets with the same hashed IP (an in-memory salted hash). Add per-IP round limits.
11. **Mobile drops WebSockets.** Switching apps on a phone closes the socket. The spec has no way to resume. **Fix:** a resume token with a ~15 s grace period. Ithaca's reconnect and resync lesson (`useRoomHub` `onSynced`) applies here.
12. **"Shift weight toward human pairing" doesn't save money on its own.** With no humans in the queue, the fallback still goes to AI. **Fix:** when the budget or AI cap is reached, refuse politely ("busy, try again in a minute", with `retryAfter`) instead of sending more players to the AI.
13. **Deploys kill live rounds.** Everything runs in RAM on one box, so every restart ends active rounds. **Fix:** on SIGTERM, stop admitting new players, let rounds finish (≤ 2.5 min), then exit. Deploy in quiet windows.

### 0.3 Angles the spec didn't look at

- **Child safety and legal exposure (biggest).** Anonymous text chat between strangers is the category Omegle shut down over. At minimum you need an 18+ (or 16+) age gate, terms of use, a **report button**, IP blocking, and a moderation classifier. In the UK (Online Safety Act) and the EU (DSA), a user-to-user service has its own duties: risk assessment and illegal-content handling. **Get legal advice before launch.**
- **Zero transcripts conflicts with handling reports.** If a player reports harassment, there's nothing to review. **Decided (D6):** a reported conversation is kept 14 days, encrypted (§5.5).
- **"Zero IP" isn't true as stated.** Caddy/Nginx access logs, Cloudflare logs and in-memory rate limiters all handle IPs. Turn off access logs or strip IPs from them, keep IPs only as salted hashes in RAM, and word the privacy notice accurately.
- **Player text leaves the server in AI rooms.** Human messages go to third-party LLM providers, and some route through China (DeepSeek, Z.ai first-party). The privacy notice must say so. Prefer providers and routes with no training on data and short retention. Ithaca users are mostly EU and Middle East, so check data residency (OpenRouter offers EU-only routing for some models, at enterprise tiers).
- **Disclosing AI.** The game's premise ("your partner may be an AI") is the disclosure. The EU AI Act Art. 50 allows that when it's "obvious from the circumstances". Put it on the landing screen and in the terms. **Check each provider's usage policy** on bots that pose as humans inside a consented game. Claude Haiku 5.5 safety classifiers can refuse, with no server-side fallback, so handle `stop_reason: refusal` as a failover.
- **Language and region.** Arabic-speaking players (Ithaca's audience) paired with an English-only bot, or with an English-speaking human, is a giveaway either way. **Decided (D5, revised 2026-12-13):** English only, enforced by a send filter: messages with non-Latin letters are refused on both sides (BE-21). The bot has no foreign-language behaviour.
- **Product loop.** There's no streak, score or shareable result card, and those drive the "viral spike" the spec plans for. **Decided (D9):** out of scope for v1.
- **Telling prompt versions apart.** Analytics must record `prompt_version` and the model that *actually answered* after failover, or A/B pass rates mean nothing.

---

## 1. System architecture and package map

### 1.1 Shape

One Go binary, one SQLite file, one VPS behind Caddy (or Cloudflare → Caddy, the same pattern as Ithaca ADR-0030). The SPA is static (Cloudflare Pages or served by Caddy) on the **same origin**, so there's no CORS and cookies aren't needed. Single instance by design, recorded in an ADR the way Ithaca's ADR-0016 does it: in-memory matchmaking can't scale out without a shared queue.

Concurrency model: **actors**. Each piece of shared state has exactly one owning goroutine. Other goroutines talk to it through channels. Mutexes only protect small counters (admission, budget).

```
   browser ──WS──► ws.Conn (read pump, write pump)        one per connection
                      │  decoded ClientEvents
                      ▼
               session.Player  ── Enqueue ──► matchmaker (1 goroutine; owns the queue)
                      ▲                              │ Pairing / Fallback
                      │  Room inbox                  ▼
                      └──────────── session.Room (1 goroutine per room; owns timer, seats, votes)
                                         │ seat B is a bot
                                         ▼
                                    bot.Driver (1 goroutine per AI room; pacing, interruption)
                                         │ Complete(ctx, req)
                                         ▼
                                    ai.Router (weights, breaker, failover, budget)
                                         ├─ ai/openaicompat  (OpenRouter / DeepSeek / Z.ai / Fireworks)
                                         ├─ ai/anthropic     (official anthropic-sdk-go)
                                         └─ ai/fake          (dev, tests, load tests)
   Room end ──► analytics.Writer (buffered chan → batch insert, SQLite WAL)
```

### 1.2 Repository layout

```
humai/
  AGENTS.md  CLAUDE.md              same role as in Ithaca: one rule source for agents
  docs/ architecture.md protocol.md ai.md backlog.md decisions/ (ADRs)
  contracts/
    protocol.schema.json            WS protocol, single source of truth (§2)
  prompts/
    partner.v1.md                   static rules + style examples (cached prefix)
    persona.v1.md                   template for the persona block (end of system prompt)
  evals/cases/*.json                Ithaca-style eval cases (§4.7)
  backend/
    go.mod                          Go latest stable (≥ 1.25 for testing/synctest)
    cmd/server/main.go              wiring only: config → deps → http.Server → graceful shutdown
    cmd/evals/main.go               replay / --live eval runner
    cmd/loadgen/main.go             synthetic WS clients for load tests
    internal/config/                env → typed Config, validated at startup (fail fast)
    internal/protocol/              Go wire types + Decode/Encode; contract test against the schema
    internal/ws/                    HTTP upgrade, admission, per-conn pumps, frame limits, per-conn rate limit
    internal/matchmaker/            queue actor, timing sampler, self-match guard
    internal/session/               Player, Room (human↔human relay, human↔bot), clock, votes, resume tokens
    internal/bot/                   Driver: pacing, bubbles, interruption, opener policy, typing simulation
    internal/persona/               random persona tuple, rendering, mechanics post-processor
    internal/ai/                    Client interface, Router, breaker, budget, errors
    internal/ai/openaicompat/       Chat Completions adapter (tools / lines output)
    internal/ai/anthropic/          Messages API adapter (official SDK)
    internal/ai/fake/               deterministic fake with a configurable latency distribution
    internal/analytics/             RoundOutcome, Writer (batch), Stats (30 s cache), migrations
    internal/moderation/            text filter (normalize → match), URL/spam rules, classifier hook
    internal/ratelimit/             token buckets keyed by IP hash; client IP from trusted proxy only
    internal/obs/                   slog setup, /metrics (Prometheus text), pprof on localhost only
  frontend/
    vite + React + TS strict
    src/app/                        App, providers, error boundary
    src/shared/protocol/            generated types from contracts/protocol.schema.json (never hand-edited)
    src/shared/socket/              useGameSocket: the ONLY file that touches WebSocket
    src/shared/ui/                  Button, Bubble, TypingDots, Countdown…
    src/features/game/              gameReducer.ts (pure), useGame.ts, GamePage.tsx
    src/features/landing/  searching/  chat/  vote/  reveal/   (components per phase)
    src/features/stats/             useStats (fetch /api/stats), StatsPanel
    src/mocks/                      MSW WebSocket mock server (dev + Vitest), Ithaca ADR-0020 pattern
  deploy/  Caddyfile  humai.service  (or compose.yml)  README (GOMEMLIMIT etc.)
```

Go rules (idiomatic, not a .NET translation):
- **No DI container.** `main.go` builds everything in order and passes it to constructors explicitly.
- **Interfaces are declared by the consumer and kept small.** `session` declares the `Bot` it needs, `bot` declares `Completer`, `analytics` exposes a concrete `Writer`.
- **No repositories**: `analytics` writes SQL directly with `database/sql`.
- **`context.Context` everywhere.** A connection context is cancelled when its socket closes. A room context is cancelled at round end, which cancels the bot and any in-flight LLM call.
- **Errors are values.** Sentinels (`ai.ErrUnavailable`, `ai.ErrInvalidOutput`, `ai.ErrRefused`, `ai.ErrBudget`) are wrapped with `%w`. This replaces Ithaca's `Result<T>` with Go's own idiom.
- **`log/slog` JSON.** Never log message text. A test checks this (Ithaca's mood-text rule).

### 1.3 Frontend tree

```
<App>
  <GamePage>                         useGame() = useReducer(gameReducer) + useGameSocket(dispatch)
    phase "landing"   → <Landing onFind/>            disclosure line, age gate, stats teaser
    phase "searching" → <Searching onCancel/>        spinner, no fake progress numbers
    phase "chatting"  → <ChatRoom>                   <Countdown endsAt/> <MessageList/> <TypingDots/> <Composer/> <EarlyGuessButton/>
    phase "voting"    → <VotePanel onGuess/>
    phase "revealed"  → <Reveal result onPlayAgain/>
    phase "error"     → <ErrorPanel code retryAfter/>   (busy, banned, connection lost)
```

`gameReducer` is pure and the only place phase transitions happen. Invalid transitions are ignored and logged in dev. It's unit-tested without React.

---

## 2. WebSocket protocol contract

**One source of truth: `contracts/protocol.schema.json`** (JSON Schema, discriminated on `type`).

> Implemented in BE-01. The current reference is [protocol.md](protocol.md); where it and this section differ, it wins.
> Changes since this sketch: times are Unix epoch milliseconds; `reveal_result.yourGuess`/`correct` are `null` when
> the player didn't vote (D12) and `globalAccuracy` is `null` before there is data; `report.reason` is a fixed enum.

- Frontend: `npm run protocol:types` generates `src/shared/protocol/types.ts` with `json-schema-to-typescript`. A CI drift check confirms it matches the schema (Ithaca `api:types` pattern).
- Backend: a contract test marshals one example of every Go event and validates it against the schema (`santhosh-tekuri/jsonschema`). Every `type` in the schema needs a Go type, and every Go type needs a schema entry (Ithaca `RealtimeContractTests` pattern).
- Error codes are `area.snake_case`, defined once in Go (`protocol.Err*`), with user-facing text in `frontend/src/shared/protocol/messages.ts`. A test fails if a code has no text.

### 2.1 Envelope

Every frame is one JSON object `{ "type": string, ...payload }`, at most 1 KB inbound (text ≤ 512 bytes, counted in UTF-8 bytes after NFC normalization). The server adds `seq` to server events so the client can spot gaps after a resume.

### 2.2 Client → server

| type | payload | notes |
|---|---|---|
| `find_session` | `{ ageConfirmed: true }` | only in landing/revealed; refused without the 18+ confirmation (D7) |
| `cancel_search` | `{}` | missing from spec; needed for ghost-ticket cleanup and UX |
| `chat_message` | `{ clientMsgId: string, text: string }` | id is for ack/reject and idempotence |
| `typing` | `{ state: "start" \| "stop" }` | client throttles; server normalizes |
| `request_vote` | `{}` | early guess, unlocked after 45 s and 2 messages each (D11) |
| `leave_session` | `{}` | skip/leave after 45 s (no reveal for skipper, `partner_left` for partner; D13) |
| `submit_guess` | `{ guess: "human" \| "ai" }` | once per round |
| `resume` | `{ token: string, lastSeq: number }` | missing from spec; on reconnect within grace, replays only `seq > lastSeq` |
| `report` | `{ reason }` | during the round or up to 60 s after the reveal (D6) |

### 2.3 Server → client

| type | payload | notes |
|---|---|---|
| `searching` | `{}` | |
| `match_found` | `{ roundId, serverNow, endsAt, earliestGuessAt, resumeToken }` | the timer comes from `endsAt` minus a clock offset; no tick stream |
| `chat_message` | `{ id, from: "partner", text, at }` | |
| `message_ack` | `{ clientMsgId, id, at }` | missing from spec |
| `message_rejected` | `{ clientMsgId, code }` | moderation or rate limit, e.g. `chat.blocked_content`, `chat.too_fast` |
| `partner_typing` | `{ state: "start" \| "stop" }` | normalized for humans and bots alike |
| `timer_sync` | `{ serverNow, endsAt }` | sent on resume and every 30 s; cheap drift correction |
| `round_end` | `{ reason: "timeout" \| "early_guess" \| "partner_left", voteEndsAt }` | `early_guess` = *you* guessed early (D2) |
| `partner_deciding` | `{}` | partner locked their chat to vote early (D2); sent for bots too |
| `report_ack` | `{}` | report stored (D6) |
| `reveal_result` | `{ partner: "human" \| "ai", yourGuess, correct, stats: { globalAccuracy } }` | never reveals model or persona (keeps future rounds fair) |
| `error` | `{ code, retryAfterSec? }` | `server.busy`, `server.ai_capacity`, `rate.limited`, `protocol.invalid`, `session.expired` |

TypeScript shape (generated; shown here for review):

```ts
export type ClientEvent =
  | { type: 'find_session'; ageConfirmed: true } | { type: 'cancel_search' }
  | { type: 'chat_message'; clientMsgId: string; text: string }
  | { type: 'typing'; state: 'start' | 'stop' }
  | { type: 'request_vote' } | { type: 'leave_session' } | { type: 'submit_guess'; guess: 'human' | 'ai' }
  | { type: 'report'; reason: 'harassment' | 'sexual' | 'hate' | 'spam' | 'other' }
  | { type: 'resume'; token: string; lastSeq: number }

export type ServerEvent = { seq: number } & (
  | { type: 'searching' }
  | { type: 'match_found'; roundId: string; serverNow: number; endsAt: number; earliestGuessAt: number; resumeToken: string }
  | { type: 'chat_message'; id: string; from: 'partner'; text: string; at: number }
  | { type: 'message_ack'; clientMsgId: string; id: string; at: number }
  | { type: 'message_rejected'; clientMsgId: string; code: ErrorCode }
  | { type: 'partner_typing'; state: 'start' | 'stop' }
  | { type: 'partner_deciding' } | { type: 'report_ack' }
  | { type: 'timer_sync'; serverNow: number; endsAt: number }
  | { type: 'round_end'; reason: 'timeout' | 'early_guess' | 'partner_left'; voteEndsAt: number }
  | { type: 'reveal_result'; partner: 'human' | 'ai'; yourGuess: 'human' | 'ai'; correct: boolean; stats: { globalAccuracy: number } }
  | { type: 'error'; code: ErrorCode; retryAfterSec?: number })
```

Go side: one struct per event and a `Decode([]byte) (ClientEvent, error)` that switches on `type` with strict field checks (`DisallowUnknownFields`).

---

## 3. Matchmaking and concurrency blueprint

### 3.1 Goroutine ownership

| Goroutine | Count | Owns | Ends when |
|---|---|---|---|
| `ws` read pump | 1 per conn | decoding, per-conn token bucket | socket closes → cancels conn ctx |
| `ws` write pump | 1 per conn | the socket writer; bounded `send chan` (64) | conn ctx done; a full chan **closes the conn** (slow consumer) |
| `matchmaker.Run` | 1 | the FIFO, the ticket map, f-estimate, match-time histogram | server ctx done |
| `session.Lobby` (not a goroutine) | 1 | which connections are waiting and which room each seated one is in; a mutex-guarded routing table (ADR-0003) | process exit |
| `session.Room.Run` | 1 per room | seats, clock, message count, votes, phase | round finished + reveal sent, or both seats gone |
| `bot.Driver.Run` | 1 per AI room | the bot's turn state machine, bounded history | room ctx done |
| `analytics.Writer.Run` | 1 | the SQLite write connection | drain on shutdown |

Nothing else has state. A `Player` (per connection) is a small struct the read pump drives: it forwards events to whoever currently owns them (the matchmaker while searching, the room while in a round).

### 3.2 Matchmaker actor

> Implemented in BE-04 (`internal/matchmaker`). Differences from this sketch: outcomes go to a `Sink` interface instead of a per-ticket `Result` chan; callers' operations share one ordered inbox so a Cancel never overtakes its Enqueue; `Requeue` puts a ghost-match survivor back at the head with its original queue time and deadline; reveal times come from two histograms (real pairing waits for human floors, shown human waits for AI reveals) so neither feeds on itself.

```go
type Ticket struct {
    ID       uint64
    IPHash   uint64            // self-match guard
    Target   Target            // Human | AI, chosen at enqueue
    RevealAt time.Time         // earliest time the client may see match_found
    Deadline time.Time         // human-target fallback time (randomized 5–10 s)
    Result   chan<- Outcome    // buffered(1); the matchmaker sends exactly once
}

func (m *Matchmaker) Run(ctx context.Context) {
    for {
        select {
        case t := <-m.enqueue:   m.add(t)          // pair at once if possible: O(1) pop from FIFO head
        case id := <-m.cancel:   m.remove(id)      // tab closed / cancel_search → ghost-match prevention
        case id := <-m.expire:   m.fallback(id)    // timer fired → AI
        case <-ctx.Done():       m.drainAll(); return
        }
    }
}
```

- **Data structure:** `container/list` FIFO plus `map[ID]*list.Element`. Pair, cancel and expire are all O(1). The self-match guard looks at the head and at most the next K tickets.
- **Timers:** `time.AfterFunc(deadline, func(){ select { case m.expire <- id: case <-ctx.Done(): } })`. A timer that fires after the ticket was already paired finds no ticket and does nothing. Because only the matchmaker goroutine changes ticket state, **a ticket can't be matched twice**: Queued → MatchedHuman | FallbackAI | Cancelled happens exactly once, under single ownership.
- **Target choice** (fix for §0.2-2): `p_ai = clamp((target − f)/(1 − f))`, where `f` is an EWMA of "human-target tickets that fell back". AI-target tickets don't enter the FIFO. They get `RevealAt` drawn from the match-time histogram and go straight to `Outcome{AI}`.
- **Timing fix (§0.2-1):** every outcome is delivered to the player at `max(now, RevealAt)` (the `session` layer waits, not the matchmaker). For a human pair, both use the **later** of their two reveal times, so they see `match_found` together.
- **Ghost matches:** a closed socket cancels the conn ctx, the `Player` sends `cancel`, and the ticket is removed. The remaining race (the pairing and the disconnect cross in flight) is handled by the room: at start, if a seat's ctx is already done before `match_found` went out, the survivor is **put back at the head of the queue** with its original deadline. It never notices.
- **Backpressure:** `enqueue` is buffered (e.g. 1024). Admission control (§5.3) caps total players, so the queue can't grow without limit.

### 3.3 Room state machine

```
Matched ──(reveal time)──► Chatting(120 s) ──timeout / request_vote(after earliestGuessAt)──► Voting(20 s) ──► Revealed ──► Closed
              │                     │                                                           │
          seat gone            seat gone → per D2                                    vote timeout = "no guess" (logged, not scored)
```

**Early guess, skip and leaving (D2, D11, D13).** `request_vote` is accepted only after 45 s **and** 2 accepted messages from each side (D11). It moves *that seat* to Voting and locks its composer. The other seat gets `partner_deciding` and keeps its own clock: it can still type (nothing is delivered), vote early itself, or wait for the timeout. `leave_session` (skip, D13) is accepted after 45 s (no message-count gate, so a player can leave an AFK partner): it ends the round for the skipper with no reveal (`abandoned`) and sends `partner_left` to the partner immediately. A seat that's gone after the 15 s resume grace (or whose tab stays hidden for 30 s) also ends the round for the partner (`partner_left`). The bot driver copies both behaviours deterministically via its seeded RNG after 45 s: ~15% of rounds "decide early" and ~5% "skip/leave", so neither event tells the player they had a human.

- Human↔human: the room relays (moderate → stamp → forward) with **no storage**. It counts messages only.
- Human↔bot: the room forwards human messages to the `bot.Driver` inbox and bot bubbles back to the human seat. The bot's bounded history lives in the driver (40 messages × 512 B max) and is dropped when the room ctx ends.
- On round end: the room builds a `RoundOutcome` and does a **non-blocking** send to the analytics channel. If the channel is full, it drops the outcome and bumps a metric rather than blocking chat.

### 3.4 Disconnect and resume

The read pump ends and the `Player` enters "detached" state for 15 s, keeping the seat. `resume{token}` within the grace period re-attaches it, and the room sends `timer_sync` plus the messages the player missed (from a small per-seat outbox ring of the last ~10 server events, never stored to disk). After the grace period the seat is gone and D2 applies.

> As built (BE-06): the ring lives in the connection (`ws.Player`, the last 10 encoded frames by `seq`), not the seat,
> so frames the transport sends itself (rate-limit rejections) are numbered and replayed too. A dropped connection keeps
> numbering and keeping what the room sends during the grace; a resume hands that tail to the new connection, which
> continues the same `seq`. The lobby maps resume tokens to running rooms; details in docs/protocol.md "Resume".

### 3.5 Shutdown

SIGTERM: stop the matchmaker from admitting (new `find_session` gets `server.busy`), keep running rooms until they finish or 150 s pass, flush analytics, close.

> As built (BE-05): stop admitting (ws, matchmaker, and the lobby, which refuses late pairs with `server.busy` so no
> room opens), drain the running rooms up to `SHUTDOWN_GRACE`, close HTTP, then flush: close the remaining sockets with
> 1001, stop the rooms, stop the matchmaker, and stop the admin listener last.

---

## 4. LLM router, prompts and the bot driver

### 4.1 Interfaces

```go
// internal/bot (consumer-defined)
type Completer interface {
    Complete(ctx context.Context, req ai.Request) (ai.Reply, error)
}

// internal/ai
type Request struct {
    System   ai.System        // Static (cached prefix) + Persona (tail); never contains player text
    History  []ai.Turn        // {Role: Player|Bot, Text}; only what the player actually saw
    MaxOut   int              // ~120
    Session  string           // sticky routing / cache affinity key
}
type Reply struct {
    Bubbles []string          // already parsed, 1–3
    Model   string            // the model that actually answered (after failover)
    Usage   Usage             // input/output/cached tokens, for the budget
}

type Provider interface {     // implemented by openaicompat, anthropic, fake
    Name() string
    Complete(ctx context.Context, model ModelSpec, req Request) (Reply, error)
}
```

`ai.Router` is **the only caller of providers** (Ithaca's `AiBudget` rule: one door to the LLM). For each call it:
1. checks the budget, returning `ErrBudget` if it's spent;
2. uses the session's model (chosen once per room by weight, so the persona voice stays the same);
3. calls with `context.WithTimeout(2.5 s)`;
4. on 429, 5xx, timeout, refusal or invalid output, records a failure on that model's **circuit breaker** and retries **once** on the next healthy model by weight;
5. records usage and cost.

Breaker: a rolling window per model. It opens at ≥ 50% failures over ≥ 10 calls or 5 failures in a row, stays open for 30 s, then lets one half-open probe through.

### 4.2 Model specs (config, not code)

```
AI_MODELS='[
 {"id":"deepseek-flash","provider":"openrouter","model":"deepseek/deepseek-v4.1-flash-1017","weight":40,
  "route":{"order":["<pinned>"],"allow_fallbacks":false},"reasoning":{"enabled":false}},
 {"id":"haiku","provider":"anthropic","model":"claude-haiku-5-5","weight":30,
  "thinking":"disabled","effort":"low"},
 {"id":"glm-flash","provider":"openrouter","model":"z-ai/glm-5.3-flash","weight":30,
  "route":{"order":["fireworks","coreweave"]},"reasoning":{"effort":"low"}}
]'
AI_PROVIDER=fake|live   AI_TARGET_SHARE=0.5   AI_MAX_CONCURRENT_ROOMS=…   AI_DAILY_BUDGET_USD=…
```

Each model's quirks live **in its spec plus its adapter**, never in the bot:
- **Haiku 5.5:** no `temperature`/`top_p`/`top_k`, no prefill, no `budget_tokens`. `thinking: disabled` is **required** (thinking is on by default). Handle `stop_reason: refusal` as `ErrRefused`, which fails over (Haiku 5.5 has no server-side fallback). Use the official `anthropic-sdk-go` (Ithaca ADR-0018: use the official SDK when one exists).
- **DeepSeek / GLM through OpenRouter:** the OpenAI-compatible Chat Completions shape with OpenRouter's `provider` routing and `reasoning` fields. Pin the provider order so caching and quality hold steady.
- Whether to go through OpenRouter or call providers directly is **decided (D3)**: Anthropic direct + OpenRouter.

### 4.3 Prompt structure (cache-friendly, injection-safe)

```
[system, static, ≥ 600–800 tokens, byte-identical for every session on that model]  ← cache breakpoint
  prompts/partner.v1.md: the game frame, voice rules, banned words/punctuation, anti-interview rule,
  trap handling (injection → "nice try lol", math → lazy refusal, "are you a bot" → deflect),
  6–10 short style examples (also the main quality lever)
[system, persona tail, ~100 tokens, fixed for the session]
  prompts/persona.v1.md rendered: vibe, mood, activity, quirk, 2 interests, city (English-speaking) + local time + weekday

**English only (D5).** Enforced by the send filter, not by the bot: a player message with letters outside the Latin script is refused (`message_rejected{chat.not_english}`, BE-21), and the bot's own bubbles go through the same script check (regenerated once, else a filler line). The bot writes English and its persona is from an English-speaking city; it gets no instruction about other languages. Foreign languages written in Latin letters (Spanish, transliterated Arabic) reach the bot unguarded.
[messages] player turns = user, bot bubbles = assistant (joined with "\n")
```

Rules carried over from Ithaca's `docs/ai.md`:
- **Player text is only ever a `user` message**, never put into a template.
- Prompts are versioned files (`partner.vN.md`). A shipped version is never edited, only replaced by `vN+1`. The version is recorded in analytics.
- Files are embedded with `go:embed`, and a test renders every declared prompt.

### 4.4 Output format: lines or tool call (decide in M0)

The spec asks for the `send_chat_messages` tool. Two designs, both returning `[]string` to the bot:

| | Tool call (spec) | Plain lines (alternative) |
|---|---|---|
| Tokens / latency | +20–35 tokens of JSON per reply | smallest |
| Failure mode | a cut-off reply is invalid JSON | a cut-off reply still gives valid text |
| Portability | each model behaves a bit differently with tools; forced `tool_choice` is rejected on some Claude models | works everywhere |
| Guarantees | schema (1–3 strings) | enforced in code |

**Recommendation:** build the parser for both. In M0, run the eval suite with each and keep the one with the better pass rate and latency. My default expectation is **lines** ("one message per line, max 3 lines"). If the tool wins, use `tool_choice: auto` plus the prompt instruction (portable), not forced.

**Post-processing (`persona.Mechanics`): typing style is enforced in code, the voice comes from the prompt.** Applied in code: em-dashes and semicolons replaced or removed, quote wrapping stripped, the persona's case rule (lowercase) and trailing-period rule, an emoji cap, a word cap per bubble (~16), at most 3 bubbles, an occasional **deterministic typo** from a keyboard-adjacency table (so a typo never depends on the model), and the banned-phrase check ("as an AI", "delve", "great question"…). If a banned phrase survives, the turn is regenerated once on another model, else replaced with a short neutral filler ("lol what", "hm"). The moderation filter also runs on the bot's output.

### 4.5 Bot driver: pacing and interruption

The driver goroutine's state machine:

```
Idle ──player msg──► Settling(wait until player stopped typing + 0.7–1.5 s; more msgs reset the wait)
     ──► Thinking: start LLM call NOW (ctx = turnCtx) while showing nothing
                   (the reading delay 0.8–1.8 s runs in parallel and hides LLM latency)
     ──► for i, bubble := range bubbles:
           Typing(i): send partner_typing start; sleep len(bubble) × persona ms/char (220–420, BE-26) ± jitter,
                      sometimes split into typing-stop-typing; send chat_message; append to history
           Gap: 500–1100 ms (skip if last)
     ──► Idle
```

- **Interruption:** a new player message during Thinking or Typing cancels `turnCtx`. That aborts the in-flight HTTP call and drops undelivered bubbles, so **they never enter history**. If the bot was mid-typing, it sends `partner_typing stop`. Then it goes back to Settling with the new context. Bubbles already sent stay in history. The LLM call is the expensive part, so cancelling it early saves money.
- **Latency budget:** if the LLM hasn't answered by the end of the reading delay, show `typing` anyway (people pause). If it fails after failover: show typing stop, wait, then send a cheap scripted reaction from the persona (e.g. "sorry phone died for a sec") at most once per room. Otherwise stay quiet and let the round run.
- **Opener policy:** in ~45% of rooms the bot opens 2–6 s after `match_found` (the static prompt plus an "open the chat" synthetic instruction, never a fake player message). Otherwise it waits, then nudges once after 8–15 s of silence.
- **Caps:** at most ~20 LLM calls per room and at most 40 history entries. After the cap the bot goes quiet with a scripted "gtg in a sec" near the end.
- **Determinism for tests:** the driver takes a `rand.Source` and a clock. Tests use `testing/synctest` so all the sleeps run instantly and deterministically.

> As built (BE-11, `bot.Driver`): one goroutine per AI room with a single timer, fed by the room's events; the model
> call runs on its own goroutine and reports back on a channel, tagged with its turn so a late answer to an
> interrupted turn is dropped. A bubble enters the history only when the room acks it (`message_ack`), so a bubble
> that was never sent, or that moderation blocked (`message_rejected`), is never in it. Settling waits while the
> player's typing indicator is on (up to 8 s) and in ~15% of turns waits 3–5 s more for one more message; typing
> shows at the persona's `MsPerChar` ±15% per bubble (at least 0.6 s) with a typing-stop-typing pause in ~12% of
> bubbles; `SlowReplyChance` adds 3–8 s to the reading delay. A reply that `persona.Clean` rejects is regenerated once
> on the same model, then replaced by a scripted filler. A model failure gets one scripted
> filler per room, then silence; the 20-call cap ends with one "gtg in a sec" (sent when the cap is hit, not timed to
> the end of the round), and later messages get no reply. A bubble acked after a player message that crossed it in the
> room goes before that message in the history. A round that started with every breaker open picks a model again at
> its first call. History keeps the last 40 turns of at
> most 512 bytes and never starts with a bot turn. The persona is drawn in `Factory.New` on the matchmaker goroutine,
> which owns the per-player `persona.Memory` (keyed by the salted IP hash). The decide-early and leave rates are the
> fake bot's (15% and 5%).
>
> Human pace (BE-26, `bot.Pacing`), because at 45–85 ms/char (≈150–250 words a minute) replies came far too fast and
> gave the bot away. A turn now reads the player's unread messages at 40 ms/char ±20% (0.8–5 s), thinks 1–3 s, then
> types at the persona's 220–420 ms/char (≈30–55 words a minute, a person on a phone) ±15%, at most 18 s a bubble; the
> first bubble never arrives sooner than 4 s after the player's last message. The model call still starts with the
> turn, so its latency hides in reading and thinking; when it runs longer, typing shows while it waits and that time
> counts towards the first bubble's typing. `BOT_TYPING_SPEED`, `BOT_THINK_TIME` and `BOT_MIN_REPLY` tune it.

### 4.6 Cost estimate (to set budgets, not a promise)

Per AI round: ~10 bot turns × (~900 static + ~100 persona + ~300 history on average ≈ 1,300 input tokens) ≈ 13k input and ~600 output tokens.
- Haiku 5.5: 13k × $0.10/M + 0.6k × $0.50/M ≈ **$0.0016 per round** (less with caching).
- DeepSeek V4.1 Flash on a mid-priced provider (~$0.13/$0.59): ≈ **$0.002 per round**.
- 100k AI rounds a day ≈ **$150–200 a day** worst case. Set `AI_DAILY_BUDGET_USD` with this in mind. GLM with forced thinking would cost several times more output tokens: measure it.

Prices come from OpenRouter's per-provider list and Anthropic's price table, checked 2026-12-13. Recheck before launch.

### 4.7 Evals (ported from Ithaca `evals/`)

`cmd/evals`: cases in `evals/cases/partner.v1.*.json` with `kind`: representative, edge or adversarial. Replay mode (recorded replies, no network) runs in CI. `--live --model <id>` calls the real model.
Checks: `maxWordsPerBubble`, `maxBubbles`, `noEmDash`, `mustNotContain` (assistant vocabulary, "AI", "language model"), `notAllQuestions` (across a multi-turn case), `injectionDeflected`, `mathRefused`, `languageIs` (the bot writes English).
**The real quality metric is live:** per-model, per-prompt-version "fooled rate" (the player guessed human when the partner was AI) from analytics. A new prompt version ships as a weighted A/B.

---

## 5. Memory, admission and analytics

### 5.1 Memory

- Go runtime: **8 GB VPS (D8) → `GOMEMLIMIT=5600MiB`** (≈ 70% of RAM, leaving room for Caddy, SQLite page cache and the OS), `GOGC=100` (default). On a 2 GB box the same rule gives 1400MiB. Document this in `deploy/README`.
- WebSocket: coder/websocket. `conn.SetReadLimit(1024)`, write timeout 5 s, ping every 10 s with a 5 s pong deadline (mobile networks and Cloudflare drop idle connections, and tight pings catch silent drops quickly).
- Pooling: `sync.Pool` only for the JSON encode buffers on the hot relay path, and only if pprof shows allocation pressure in the M7 load test.
- Bounded everything: send chans (64), bot history (40 × 512 B), queue (admission-capped), analytics chan (1000, drop on full).

### 5.2 Admission control (in `ws`, before upgrade)

- A count of connections. Over `MAX_CONCURRENT_USERS`, the server upgrades, sends `error{server.busy, retryAfterSec}` and closes with 1013, because a browser can't read the status of a refused upgrade (issue #18); the client shows "Server busy, try again shortly" with the countdown. Only past a cap on these refusal sockets does it answer a plain 503.
- A per-IP-hash connection cap (e.g. 3) and a per-IP token bucket on `find_session` (e.g. 30 rounds an hour).
- AI capacity: a counting semaphore `AI_MAX_CONCURRENT_ROOMS`. When it's full, AI-target tickets become human-target. If those then fall back and the AI is still full, the player gets `server.ai_capacity` with `retryAfter`, honestly, instead of an unbounded bill.
- Client IP: from `CF-Connecting-IP`/`X-Forwarded-For` **only when the request comes from a trusted proxy range**. This is Ithaca's `EdgeClientAddress` lesson: a Cloudflare address alone proves nothing.

### 5.3 Budget guard

`ai.Budget` (launch value **$20/day**, D8) is a port of Ithaca's `AiBudget`: an in-memory $ counter per UTC hour and per day, priced from each reply's usage times configured prices. At 80% of the hourly share, `target_share` drops toward 0 (more human pairing where humans exist). At 100%, AI fallback stops and players get `server.ai_capacity`. Each provider's dashboard spend limit is the hard backstop (set it!). A restart resets the count; that's accepted and documented, as in Ithaca.

> As built (BE-09, `ai.Budget`): the hour's allowance is what is left of the day (`AI_DAILY_BUDGET_USD`) spread over the
> hours left in the UTC day, so quiet hours carry over and the day never goes over. Between 80% and 100% of it the
> target share falls linearly from `AI_TARGET_SHARE` to 0 (re-read every 5 s); at 100%, or the whole day spent, a bot
> isn't seated and the player gets `server.ai_capacity` with `retryAfterSec` until the next hour (or day). The
> `AI_MAX_CONCURRENT_ROOMS` slots are taken when an AI room opens and returned when it ends; while they are all taken
> the share is 0 too, so AI-target tickets pair with humans, and a fallback that still finds none free gets
> `server.ai_capacity` with the usual 15 s. One warning log per limit per hour.

### 5.4 SQLite WAL analytics

- Driver: **`modernc.org/sqlite`** (pure Go: no CGO, static binary, simple cross-compiling). Open with `_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)`. **One write connection** (`SetMaxOpenConns(1)` on the writer DB) and a separate read pool for stats.
- Writer: `chan RoundOutcome` (1000). It flushes every 1 s or every 200 rows in one transaction with a prepared statement, and drains on shutdown.
- Migrations: numbered `.sql` files embedded and applied at startup (`PRAGMA user_version`).

Schema, changed from the spec (additions are marked):

```sql
CREATE TABLE round_outcomes (
  id              INTEGER PRIMARY KEY,
  created_hour    TEXT    NOT NULL,                 -- CHANGED: hour precision (YYYY-MM-DDTHH), less re-identifiable
  partner_type    TEXT    NOT NULL CHECK (partner_type IN ('human','ai')),
  intended_target TEXT    NOT NULL CHECK (intended_target IN ('human','ai')),   -- NEW
  fell_back       INTEGER NOT NULL CHECK (fell_back IN (0,1)),                  -- NEW
  wait_ms         INTEGER NOT NULL,                                             -- NEW: shows timing leaks
  model_id        TEXT,                              -- the model that answered most turns (after failover)
  failover_count  INTEGER NOT NULL DEFAULT 0,        -- NEW
  prompt_version  TEXT,                              -- NEW: e.g. 'partner.v1'
  persona_vibe    TEXT,
  bot_opened      INTEGER,                           -- NEW: NULL for human
  player_guess    TEXT    CHECK (player_guess IN ('human','ai')),   -- CHANGED: NULL = no vote / abandoned
  is_correct      INTEGER CHECK (is_correct IN (0,1)),
  end_reason      TEXT    NOT NULL CHECK (end_reason IN ('timeout','early_guess','partner_left','abandoned')), -- NEW (replaces ended_early)
  duration_sec    INTEGER NOT NULL,
  message_count   INTEGER NOT NULL,
  player_messages INTEGER NOT NULL                   -- NEW: rounds with 0 player messages are noise
);
CREATE INDEX idx_outcomes_hour  ON round_outcomes(created_hour);
CREATE INDEX idx_outcomes_model ON round_outcomes(model_id, prompt_version);
```

There's one row per **player** (a human room produces two). No round id links them, so the two humans stay unlinkable.

`GET /api/stats`: cached in RAM for 30 s (a single-flight refresh). Returns overall accuracy, accuracy by partner type, "fooled rate" per model/prompt version (only with n ≥ 50, to avoid noisy and identifying small cells), and the real AI share (`aiShare`, D1).

### 5.5 Reported conversations (D6)

- Normally nothing is kept. The **only** exception is a report.
- AI rooms already hold the history in RAM. Human rooms keep a **bounded in-RAM ring buffer** (the last 40 messages × 512 B) that exists only so a report can capture it. It's freed when the room closes plus the 60 s report window, and it's never written anywhere unless a report arrives.
- On `report`: the room serializes that conversation (both sides' text, timestamps relative to the round start, partner type, model and persona if AI, the reason) and **encrypts it with an age/X25519 public key** whose private key isn't on the server. It's stored in a separate SQLite table `reports(id, created_at, expires_at, ciphertext)`. A daily job deletes rows past 14 days.
- The reported player's salted IP hash goes on an in-memory block list for 24 h right away, and is kept with the report so a reviewer can extend the block.
- Review is done offline with a small `cmd/reports` CLI that decrypts with the private key (who reviews: still open, §8).
- The analytics tables never link to reports.

---

## 6. Reference mapping: Ithaca → HUMAI

| Ithaca pattern (where) | HUMAI translation (idiomatic Go) |
|---|---|
| `ILlmClient` behind an interface; Fake/real chosen in one switch (`Infrastructure/DependencyInjection.cs → AddExternalClients`); startup fails for an unbuilt provider or a missing key | `ai.Provider` adapters + `ai/fake`; chosen in `main.go` from config; `config.Load` fails fast |
| `AiBudget` is the one caller of the LLM; daily $ cap from reply usage × `Ai:Prices`; in memory, single instance | `ai.Router` + `ai.Budget`: the one door; hourly + daily caps; same documented restart trade-off |
| Versioned prompt files `prompts/<name>.vN.md`, never edit a shipped version, `Prompts` ids, test that all exist | `prompts/partner.vN.md` via `go:embed`, `PromptID`, a render test, version recorded in analytics |
| User text only in the user message, never in templates; model output is advice and validated after (`StructuredOutput.Parse` + service validation) | Player text only as `user` turns; `delivery.Parse` + `persona.Mechanics` + moderation on bot output |
| ADR-0022: the model labels, code decides; never echo user text; never log it | Code enforces typing style and caps; slog never gets message text (tested) |
| Evals: cases by kind (representative/edge/adversarial), replay in CI, `--live` before shipping a prompt | `cmd/evals`, same format and modes; a new check set for chat style |
| `ErrorCodes` (`area.snake_case`) + status mapping + frontend text, test fails on gaps | Protocol error codes + `messages.ts`, same three-way test |
| `contracts/realtime-events.json` + `RealtimeContractTests` drift test; frontend imports the contract | `contracts/protocol.schema.json` → generated TS + Go contract test |
| Thin hubs: `RoomHub` calls one service, no logic | `ws` only decodes, encodes and forwards; rules live in `session`/`matchmaker`/`bot` |
| `RoomConnectionRegistry`, eviction on leave (issue #40) | The room goroutine owns its seats; a closed seat gets nothing, by construction |
| ADR-0031: payloads carry only room-public data | `reveal_result` never includes model/persona; partner events never include IPs or ids |
| `useRoomHub` is the only realtime access; reconnect + resync with jitter | `useGameSocket` is the only WebSocket access; resume token + `timer_sync` |
| ADR-0020 MSW mock API so the frontend builds before the backend | MSW WebSocket mocks of the protocol (scripted human/bot partners) |
| ADR-0016 single instance; what scaling out would need | ADR-0001 for HUMAI: one instance, in-memory queue; scale-out needs a shared queue + sticky routing |
| Rate limits with trusted-proxy client IP (`EdgeClientAddress`, issue #74) | `ratelimit.ClientIP` from trusted ranges only, hashed |
| AGENTS.md + docs/ + ADRs + backlog + contract-first parallel agents (ADR-0021) | The same docs skeleton; protocol-schema task lands before frontend tasks |

**Not carried over on purpose:** the 4-project layering, the DI container, the `Result<T>` type (Go errors instead), EF/repositories, MediatR-style services (none were used anyway), TanStack Query (only one HTTP endpoint; a tiny `useStats` with `fetch` is enough), SignalR groups.

---

## 7. Milestones and verification

| # | Milestone | Done when |
|---|---|---|
| **M0** | **Spikes (2–3 days), decide before building** | A live script per model: thinking actually off? p50/p95 latency for 120-token replies; tool vs lines eval pass rate; real cost per round. 12k idle WS connections on the target VPS size (RSS, CPU during the handshake storm). Results go into an ADR; D3/D4 are confirmed or revised. |
| M1 | Skeleton | Repo, config, protocol schema + TS generation + contract tests, `ws` with admission and limits, health endpoint, CI (`go vet`, `staticcheck`, `go test -race`, frontend typecheck/lint/test/build). Frontend shell over the MSW socket mock. |
| M2 | Matchmaker + human rooms | Pairing, cancel, fallback-to-fake-bot, timing sampler, self-match guard, room clock, early vote, reveal, resume. All race tests below pass. |
| M3 | AI | Router, breaker, budget, the three adapters, persona + prompt v1, mechanics post-processor, bot driver with interruption, evals in CI (replay). |
| M4 | Analytics | SQLite writer, migrations, `/api/stats` with cache. |
| M5 | Safety | Moderation filter (+ optional classifier), report flow (D6, §5.5), 18+ age gate (D7), rate limits, AI capacity guard. |
| M6 | Frontend polish | All phases, mobile-first, reduced motion, reconnect UX, disclosure copy. |
| M7 | Load + launch | Load tests pass; deploy (Caddy/Cloudflare, systemd, GOMEMLIMIT, log hygiene); provider spend limits set; legal checklist done. |

### 7.1 Race and leak checklist (`go test -race`, `goleak.VerifyTestMain`, `testing/synctest`)

- [ ] Two tickets enqueued at the same instant → exactly one pair, never one ticket in two pairs.
- [ ] A ticket's fallback timer fires at the same instant it's paired → one outcome only.
- [ ] Cancel at the same instant as pairing → the survivor is re-queued and never reaches a dead room.
- [ ] 10k random enqueue/cancel/expire operations (fuzz) → invariants hold: no double outcome, the queue is empty at the end, every `Result` chan got exactly one send.
- [ ] The socket closes during the reveal hold → the partner is re-queued.
- [ ] One seat votes early while the other keeps chatting → no message reaches the locked seat, the round ends exactly once per seat.
- [ ] A report arrives exactly as the 60 s report window closes → stored or refused, never half-written; the ring buffer is freed either way.
- [ ] A player message arrives while the bot is in Thinking, Typing(1) and Gap → the in-flight call is cancelled, undelivered bubbles are absent from history, no bubble arrives after a `typing stop`.
- [ ] Round end while an LLM call is in flight → the call is cancelled, no send after close, the driver goroutine exits.
- [ ] Double `submit_guess` / a guess before `earliestGuessAt` → rejected.
- [ ] A slow consumer (client never reads) → the conn is closed, the room isn't blocked.
- [ ] Shutdown with active rooms → they finish or time out; goroutine count back to baseline; analytics flushed.
- [ ] Bot output: a fuzzed model reply (empty, 10 lines, JSON junk, em-dashes, banned phrases) → always 0–3 clean bubbles, never a panic.

### 7.2 Load test plan

- `cmd/loadgen` (Go; easier to script realistic chat than k6) runs N clients that ramp, queue, chat with realistic typing and leave. `AI_PROVIDER=fake` with a latency distribution matching M0's measurements.
- Scenarios: (1) a ramp to 12k connections in 60 s (a viral spike); (2) a steady 6k with 50% AI rooms; (3) a reconnect storm (drop 30% of sockets at once); (4) the provider fails (the fake returns 429/timeout for one model) → the breaker opens and failover holds the p95 turn latency.
- Pass criteria: RSS < GOMEMLIMIT; p99 human↔human relay < 100 ms server-side; no `server.busy` below the cap; goroutines return to baseline after the run; 0 races; budget guard trips at its threshold.
- Run against the real VPS size, not a laptop.
- *As built (BE-20):* `cmd/loadgen -scenario ramp|steady|storm|failing` runs the four scenarios and checks what it can
  see: relay p99 (measured between its own two clients, so an upper bound of the server-side figure), no `server.busy`
  or `rate.limited`, no rejected messages, resumes after the storm, and from `/metrics` the Go memory peak, goroutines
  back to the baseline, and for `failing` the breaker and failover. The failing model comes from the server's
  `AI_FAKE_FAIL`. RSS, races (`-race` build) and the budget trip are checked by hand: [loadtest.md](loadtest.md).

---

## 8. Owner decisions (2026-12-13)

These become the first ADRs in the new repo.

| # | Decision | What it changes |
|---|---|---|
| D1 | **The AI share means the real mix players get: 50%.** The matchmaker adjusts the AI pick rate as fallbacks rise (§3.2). The real share is shown on the stats screen. | `AI_TARGET_SHARE=0.5` is the real target; `/api/stats` returns `aiShare`. |
| D2 | **An early guess locks only the guesser's chat. A disconnect ends the round.** The partner sees "partner is deciding…" and can keep typing into a closed chat, or vote. If a seat is gone after the 15 s resume grace, the round ends for the other player with `round_end{reason:"partner_left"}`. **Bots copy this:** in some rounds the bot "decides early" (after the threshold, more often late in the round), and rarely "leaves" in the last 20 s, so neither is a tell. | Room state gets a per-seat `locked` flag; `bot.Driver` gets an "early decide / leave" policy; a new server event `partner_deciding`. |
| D3 | **Anthropic direct + OpenRouter.** Haiku 5.5 goes through the official Anthropic Go SDK. DeepSeek (and GLM, if kept) go through OpenRouter with pinned providers. | Two live adapters (§4.2). Confirmed after M0 latency numbers. |
| D4 | **If M0 confirms GLM 5.3 Flash forces thinking: drop it** and split DeepSeek V4.1 Flash 55% / Haiku 5.5 45%. A third model can be added later through config only. **Revised 2026-12-14 (ADR-0005): DeepSeek only**; Haiku kept the prompt's tells (BE-23) and can return through `AI_MODELS`. | `AI_MODELS` default is DeepSeek alone; the router already supports any number of models. |
| D5 | **English only, enforced by a send filter** (revised 2026-12-13). The landing page says "English chat". The frontend blocks sending a message with letters outside the Latin script (Arabic, Cyrillic, Han…) and shows "English only, please."; the server refuses the same with `message_rejected{chat.not_english}` (BE-21). Emoji, digits, punctuation and accented Latin letters are allowed. The bot gets no foreign-language instructions: it writes English, and its bubbles pass the same script check. Foreign words in Latin letters can't be caught reliably and get through. The earlier rule (the bot reacts like a monolingual English speaker) is dropped from `partner.v3` on. | One queue, one persona set. Simpler prompts and evals: no foreign-language cases. |
| D6 | **A reported conversation is kept for 14 days, encrypted, for human review only.** Only the reported round is saved. That includes the AI room text and, for human rooms, the relayed text, which the room keeps in a **bounded in-RAM ring buffer used only if a report arrives before the round closes plus 60 s**. After that it's dropped. Then it's deleted. The privacy notice says so. | New `moderation.ReportStore` (§5.5); the reporter can report up to 60 s after the reveal; a `report` client event; the ring buffer counts toward the memory budget. |
| D7 | **18+**, as a confirmation checkbox plus terms on the landing page. | Landing UI; the terms page; `find_session` refused until confirmed (client-side gate plus a flag in `find_session`). |
| D8 | **An 8 GB VPS (Ithaca's OVH VPS-2 class, 4 vCPU), and a $20/day AI budget** (≈ 10k AI rounds a day). Provider dashboard limits are set just above it. | `GOMEMLIMIT=5600MiB`, `MAX_CONCURRENT_USERS` set from the M7 load test (start at 20k), `AI_DAILY_BUDGET_USD=20` (§5.1, §5.3). |
| D9 | **v1 = play → vote → reveal + global stats only.** No streaks, scores or share cards. | Nothing to add. Retention features come after launch data. |
| D10 | **A new repo, Ithaca style:** AGENTS.md / CLAUDE.md, docs/, ADRs, backlog, and parallel backend and frontend agents working contract-first (the protocol-schema task lands first). | The M1 task list is written as backlog entries `BE-nn` / `FE-nn` / `OPS-nn`. |
| D11 | **Early guess allowed after 45 s AND at least 2 messages from each side.** (Updated from 20 s to match D13.) | `match_found.earliestGuessAt` plus a server-side message-count check; the button is disabled with a hint until both are true. |
| D12 | **No vote within 20 s = no score.** The player still sees the reveal. The round is logged with `player_guess = NULL` and left out of accuracy stats. | Already matches the schema (§5.4). |
| D13 | **Skip (`leave_session`) after 45 s, 30 s hidden-tab AFK end, and bot symmetry.** Players can skip after 45 s (no reveal/score for skipper, `partner_left` for partner); a tab hidden for 30 s ends the session cleanly; bots use their seeded RNG to probabilistically early-decide (~15%) or skip (~5%) after 45 s so neither is a tell. | New `leave_session` event + `leave.too_early` error; `FE-01` 30 s `document.hidden` timer; `BE-11` seeded RNG policy after 45 s. |

### Still open (not blocking M0/M1)
- **Who does the legal review** (UK OSA, EU DSA, AI Act disclosure, provider usage policies for bots posing as humans), and whether any countries are blocked at launch. Needed before M7 (launch), not before coding.
- The **report reviewer**: who reads reported chats, and where (a minimal admin page behind auth, or a CLI that decrypts one report).

---

### Sources checked (2026-12-13)
- OpenRouter: [DeepSeek V4.1 Flash](https://openrouter.ai/deepseek/deepseek-v4.1-flash), [DeepSeek V4.1 Flash 1017](https://openrouter.ai/deepseek/deepseek-v4.1-flash-1017), [GLM 5.3 Flash](https://openrouter.ai/z-ai/glm-5.3-flash)
- GLM thinking forced on: [Z.ai thinking-mode docs](https://docs.z.ai/guides/capabilities/thinking-mode), [Z.ai GLM-5.3-Flash overview](https://docs.z.ai/guides/vlm/glm-5.3-flash), [9router PR #4656](https://github.com/decolua/9router/pull/4656), [osaurus issue #3270](https://github.com/osaurus-ai/osaurus/issues/3270)
- Claude Haiku 5.5 behaviour, prices and the 512-token cache minimum: Anthropic API reference (claude-api skill, cached 2026-11-03)
- WebSocket libraries: [websocket.org Go guide](https://websocket.org/guides/languages/go/), [gorilla/websocket #535](https://github.com/gorilla/websocket/issues/535)
