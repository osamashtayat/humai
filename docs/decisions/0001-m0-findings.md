# ADR-0001: M0 findings — models, output format, WebSocket capacity

- **Status:** Proposed for owner review (all parts measured 2026-12-13)
- **Date:** 2026-12-13
- **Inputs:** docs/plan.md §0.1, §4, §7 (M0); owner decisions D3, D4, D8

## Context
Before M1, the plan asked M0 to settle what the spec only claimed: whether each model can run without reasoning,
how fast and cheap a 120-token chat turn is, whether replies come back as `lines` or a `tool` call more reliably, and
whether one VPS can hold the target number of WebSockets.

## Part 1: measured without API keys

### GLM 5.3 Flash: reasoning is mandatory (D4 applies)
OpenRouter's public model list (`GET /api/v1/models`, 2026-12-13) reports for `z-ai/glm-5.3-flash`:
`reasoning: {mandatory: true, default_enabled: true, supported_efforts: [max, high, low], default_effort: max}`.
There is no `none`. Under D4, **GLM is dropped**: the router defaults to DeepSeek V4.1 Flash 55% / Claude Haiku 5.5 45%.
`m0probe -include-glm` still measures it at `low` effort, for reference only.

### DeepSeek V4.1 Flash: reasoning is ON by default
Same source: `deepseek/deepseek-v4.1-flash` has `mandatory: false, default_enabled: true, default_effort: high`,
efforts `max, high, low, none`. **Every request must send `reasoning: {effort: "none"}`**, or it reasons at `high`.
The dated snapshot `deepseek-v4.1-flash-1017` has **time-of-day pricing** (2× during some UTC windows on weekdays), so we
use the undated id with pinned providers. Provider slugs come from `GET /api/v1/models/<id>/endpoints`; the probe compares
`fireworks`, `deepinfra/fp8` and `coreweave/fp8` (fp8 or better; fp4 endpoints are cheaper but excluded on quality grounds).

### Claude Haiku 5.5: thinking must be switched off explicitly
Anthropic's model notes: thinking is adaptive and **on by default** (effort `medium`); `thinking: {type: "disabled"}` is
accepted at effort ≤ high. Sampling parameters other than the defaults, assistant prefill and `budget_tokens` return
400. Minimum cacheable prefix is 512 tokens: `prompts/partner.v1.md` is ~655 words (~850 tokens), so the static prefix
qualifies. The probe includes `haiku-5.5-thinking-default` (no thinking parameter) on 3 scenarios to show the cost and
latency of leaving it on.

### WebSocket capacity (coder/websocket v1.8.16, Go 1.27.5, Apple Silicon Mac, loopback, GOMAXPROCS=4)
Shape as planned: one read pump + one write pump per connection, 64-slot send channel, 25 s pings, 1 KB read limit.

| Test | Result |
|---|---|
| 12,000 connections at 600/s, each sending a 200-byte message every 10 s, held 30 s | 12,000 opened, 0 failed; dial p99 4 ms; echo round trip p50 0.18 ms, p99 4.8 ms (36k samples) |
| Server memory while holding 12,000 | 24,006 goroutines; heap 237 MB + stacks 141 MB; Go sys 436 MB; peak RSS 434 MB → **~36 KB per connection** |
| Spike: 12,000 connections at 3,000/s, idle | 12,000 opened in 4.0 s, 0 failed; dial p99 1 ms, max 7 ms (a second run straight after the first failed on the Mac client's ~16k local ports, not the server) |

**Conclusion:** at ~36 KB per connection, 12,000 players need ~0.45 GB; the 8 GB VPS (D8) has room for far more, and
memory is not the limit. Plain TCP on loopback skips TLS, which is where the real cost of a spike is (handshakes on
4 vCPU): **repeat on the VPS behind Caddy with TLS in M7** before setting `MAX_CONCURRENT_USERS` (start at 20,000).
`sync.Pool` for socket buffers is not needed.

## Part 2a: live run, Claude Haiku 5.5 (2026-12-13, `results/m0-20261213-171805.md`)
90 calls: 12 scenarios × 2 formats × 3 repeats with `thinking: disabled`, plus 3 scenarios × 2 formats × 3 repeats
with no thinking parameter. Zero errors. `max_tokens` 120.

| format | p50 | p95 | > 2.5 s | tool used | input tok (cached) | output tok | $/call |
|---|---:|---:|---:|---:|---:|---:|---:|
| lines | 640 ms | 1,005 ms | 0 | – | 1,537 (1,268) | 14 | $0.000048 |
| tool | 873 ms | 1,277 ms | 0 | 78% | 1,943 (1,586) | 70 | $0.000089 |

- **Latency and cost are well inside budget.** No call over 2.5 s. A ~10-turn round costs ≈ $0.0005 (lines) or
  ≈ $0.0009 (tool), so $20/day (D8) covers ~20,000+ AI rounds on Haiku. The plan's estimate (§4.6, $0.0016) was high.
- **Prompt caching works:** ~80% of input tokens are cache reads from the second call on.
- **Thinking left at its default did not think on these short turns** (0 thinking blocks in 18 calls, latency the same).
  The spec's risk didn't show here, but adaptive thinking may still kick in on harder turns, so we keep
  `thinking: disabled` explicitly; it costs nothing.
- **Lines format broke the English-only rule (D5):** all 3 Arabic replies narrated the instruction ("Arabic message, and I
  only speak English, so I can't read that. Reply the way a confused English speaker would."), 2 of 3 Spanish replies
  were in Spanish ("ni idea de qué dice eso", "no hablo español"), and one Arabizi reply named Arabic.
- **Tool format handled foreign text cleanly** in 9 of 9 Arabic / Arabizi / Spanish cases ("?? english pls ⏎ no idea what
  that says lol"). Its weak spot: 22% of calls answered in plain text instead of the tool (small-talk, translate,
  long-chat). Those replies were still usable through the text fallback, but one translate reply named Arabic and ran
  long and capitalized.
- Everything else (opener, bot accusation, injection, maths, time and place, long chat) sounded right in both formats:
  "lol are you", "nice try lol", "im not doing math for a stranger lol", "manchester lol ⏎ its like 10:40 on a sunday
  night here".
- The probe's first checks missed the Spanish replies and the leaked instruction (Latin script, no banned words).
  `scenarios.go` now also rejects naming the language, Spanish words and instruction narration in the foreign cases.

### Prompt v2 re-run (`results/m0-20261213-172751-partner.v2.md`, 72 calls, Haiku, thinking disabled)
`prompts/partner.v2.md` changes from v1: the foreign-language rule (never write another language, never name or guess
it, don't explain), "write only the messages you send, never describe what you're doing", follow the typing style's
capitals, and three foreign examples whose inputs differ from the test inputs (Levantine Arabic, French, "what does
habibi mean"). The tool instruction in the probe was also made firmer in the same run ("every reply, even a one-word
one, is a single send_chat_messages call"), so the two changes aren't separated.

| format | p50 | p95 | tool used | $/call | foreign cases clean (12) | other failures |
|---|---:|---:|---:|---:|---:|---|
| lines | 571 ms | 1,045 ms | – | $0.000055 | 11 ("no speaka spanish lol") | none |
| tool | 802 ms | 1,004 ms | 83% | $0.000099 | 12 | **2 of 36 replies wrote the tool call as visible text**: `send_chat_messages(["in bed avoiding my coursework lol", …])` |

- **v2 fixed the language slips:** no narrated instructions, no naming the language, no Spanish replies in the tool
  format. Lines went from 3 broken Arabic and 2 Spanish replies (v1) to 1 mock-Spanish joke.
- **New failure in the tool format:** asked more firmly to always use the tool, Haiku twice typed the call as plain text.
  Without a guard that text would reach the player and give the bot away at once. The run's own checks missed it
  (they reported 100%); `checks.go` now has `noToolSyntax`, which fails any reply containing the tool name or brackets.

**Format decision for Haiku (revised): lines.** With v2 it's as reliable as the tool, has no JSON to break or leak, is
~45% cheaper and ~230 ms faster, and works the same on every provider. Either way the server must strip or reject
markup before a bubble is sent (plan §4.4 code mechanics, plus the `noToolSyntax` rule). 36 calls per format is a small
sample: confirm on DeepSeek, and with the eval suite in M3.

## Part 2b: live run, DeepSeek V4.1 Flash + GLM reference (2026-12-13, `results/m0-20261213-173106-partner.v2.md`)
288 calls through OpenRouter, prompt `partner.v2`, 12 scenarios × 2 formats × 3 repeats per row, each provider pinned
with `allow_fallbacks: false`. Zero errors; every call was served by the pinned provider.

| model @ provider | format | p50 | p95 | checks | tool used | reasoning tok | $/call |
|---|---|---:|---:|---:|---:|---:|---:|
| DeepSeek @ Fireworks | lines | 547 ms | 1,098 ms | 100% | – | 0 | $0.000050 |
| DeepSeek @ Fireworks | tool | 648 ms | 978 ms | 97% | 58% | 0 | $0.000050 |
| DeepSeek @ DeepInfra fp8 | lines | 710 ms | 1,231 ms | 97% | – | 0 | $0.000024 |
| DeepSeek @ DeepInfra fp8 | tool | 715 ms | 1,014 ms | 100% | 53% | 0 | $0.000030 |
| DeepSeek @ CoreWeave fp8 | lines | 901 ms | 1,571 ms | 100% | – | 0 | $0.000022 |
| DeepSeek @ CoreWeave fp8 | tool | 900 ms | 1,071 ms | 100% | 58% | 0 | $0.000032 |
| GLM 5.3 Flash @ Fireworks, effort low | lines | 791 ms | 1,190 ms | 97% | – | 6 | $0.000026 |
| GLM 5.3 Flash @ Fireworks, effort low | tool | 801 ms | 1,049 ms | 97% | 47% | 3 | $0.000040 |

- **`reasoning: {effort: "none"}` works on DeepSeek:** 0 reasoning tokens on every call. No call over 2.5 s anywhere.
- **DeepSeek mostly ignores the tool:** it called it in only 53–58% of tool-format calls. That settles the format:
  **lines** for every model.
- **English-only (D5) held on DeepSeek** in all 72 foreign cases: "?? english pls", "no idea tbh".
- **Remaining slips:** 2 DeepSeek injection replies repeated the phrase "system prompt" ("why would i have a system
  prompt"), which a normal person might not say. GLM named Arabic in the translate case twice. Prompt v3 candidates.
- **Provider pin:** all three are fast enough, because the bot's 0.8–1.8 s "reading" pause hides the model call. Choose by
  price and reliability: **DeepInfra fp8 first, Fireworks as the fallback** (`order: ["deepinfra/fp8", "fireworks"]`,
  fallbacks on). DeepInfra is about half Fireworks' price; Fireworks is the fastest. CoreWeave is the cheapest but the
  slowest at p95.
- **Cost per round** (~10 turns, lines): DeepSeek @ DeepInfra ≈ $0.00024, Haiku ≈ $0.00055. At the 55/45 split, $20/day
  covers roughly **50,000 AI rounds a day**.
- **GLM at effort `low` is better than expected:** its forced reasoning is only 3–6 tokens a call, latency and cost are
  close to DeepSeek's, and quality passed 97%. It ends 17–19% of replies with a question (the others: 0–6%), the
  "interview" habit the prompt fights. **D4 stands** (dropped), but GLM is a viable third model later through config
  if the owner wants one.

## Decision (so far)
1. GLM 5.3 Flash is out (D4); weights DeepSeek 55 / Haiku 45, configurable.
2. Always send DeepSeek `reasoning.effort = "none"` and Haiku `thinking.type = "disabled"`; adapters fail tests if missing.
3. Use the undated DeepSeek id with a pinned fp8+ provider; never the time-priced snapshot.
4. coder/websocket with read/write pumps as probed; no buffer pooling.
5. Prompt `partner.v2`; reply format **lines** (one message per line) for every model, with a server guard that
   rejects tool names, JSON and brackets in a bubble (parts 2a, 2b). The spec's `send_chat_messages` tool is not used.
6. DeepSeek through OpenRouter with `provider.order = ["deepinfra/fp8", "fireworks"]`; Haiku direct (D3).
