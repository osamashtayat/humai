# ADR-0005: DeepSeek only, Haiku dropped from the launch mix

- **Status:** Accepted (owner), 2026-12-14
- **Date:** 2026-12-14
- **Revises:** D4 (DeepSeek 55% / Haiku 45%) and the launch half of D3 (Anthropic direct). ADR-0001's model rules stand.
- **Inputs:** BE-22 and BE-23 live evals (docs/backlog.md), the owner's live play on 2026-12-14

## Context
The bot is caught by players who play more than once and notice it answering the same probe the same way. Prompt
versions v5 and v6 (BE-22, BE-23) fixed this on DeepSeek V4.1 Flash: "lol" now opens 1% of its replies (v4: 30%) and
9% of its replies repeat a run word for word (v4: 16%). Claude Haiku 5.5 kept its own habit whatever the prompt said:
41% of its v6 replies open with "lol" (v4: 46%). Haiku also made most of the recorded slips (lines over 16 words, a
4-line joke) and costs about twice as much a call.

## Decision
1. `ai.DefaultModels()` is DeepSeek V4.1 Flash alone, through OpenRouter, pinned to DeepInfra fp8 with Fireworks as
   the fallback provider, `zdr: true` and `data_collection: "deny"` as before.
2. `AI_PROVIDER=live` needs only `OPENROUTER_API_KEY`. `ANTHROPIC_API_KEY` is needed only if `AI_MODELS` lists an
   Anthropic model, and startup fails naming it if that key is missing.
3. The Anthropic adapter and `ai.HaikuModel()` stay. Haiku can come back through `AI_MODELS` without a code change,
   and `cmd/evals -model haiku-5.5` still runs, to compare against old recordings.

## Consequences
- **No second model to fail over to.** The router's retry goes to another *model*, and there is none. Provider
  failover still happens inside OpenRouter: DeepInfra first, then Fireworks, then (with `allow_fallbacks`) any
  other provider that meets `zdr` and `data_collection: "deny"`. A DeepSeek outage on every such provider, or an
  OpenRouter outage, now reaches players. Each failed call gets one scripted filler line from the bot, and then it
  goes quiet. Once the breaker opens (5 failures in a row, or half of the last 20), new rooms start with no model
  and their bot sends one filler line and stays quiet. The matchmaker keeps starting AI rounds meanwhile. Alerts on
  `humai_llm_breaker_open` (OPS-06) are the warning. If that proves too fragile, either put Haiku back through
  `AI_MODELS` as a low-weight second model, or have the matchmaker stop AI rounds while no model is healthy.
- **Privacy notice (P-02):** player messages no longer go to Anthropic by default. The notice can drop Anthropic as
  a processor unless `AI_MODELS` brings it back.
- **Analytics:** fooled rates per model now have a single model. Older rows keep `haiku-5.5`.
