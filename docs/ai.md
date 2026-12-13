# Models, providers and what they keep

How the bot reaches a model (BE-08) and what each provider does with the player messages we send. The privacy
notice (P-02) is written from this page, so keep it current when `AI_MODELS` or a provider changes.

## The router

- **Models** come from `AI_MODELS` (a JSON array of `ai.ModelSpec`) or, when it is empty, `ai.DefaultModels()`:
  DeepSeek V4.1 Flash through OpenRouter at weight 55, Claude Haiku 5.5 direct from Anthropic at 45 (D3, D4).
  Startup fails, naming `AI_MODELS`, if the JSON doesn't parse or a model breaks an ADR-0001 rule: Anthropic models
  must say `"thinking": "disabled"`, OpenRouter models `"reasoningEffort": "none"` and `"dataCollection": "deny"`.
- **One model per room**, picked by weight among models whose breaker is closed (`Router.Pick`). The room keeps it.
- **Each call** has a 2.5 s timeout. On 429, 5xx, a timeout, a refusal or invalid output (no usable line), the router
  tries **once** on another healthy model and the reply says `FailedOver`. A 4xx that is our fault (`ErrBadRequest`)
  doesn't fail over and doesn't count against the model. A cancelled caller context counts as neither. Each attempt
  has its own timeout, so a turn can take up to about 5 s in the worst case; BE-11's pacing has to allow for that.
- **Circuit breaker per model** (plan §4.1): over the last 20 calls, at least 10 calls and a failure rate of 50% or
  more, or 5 failures in a row, open it for 30 s. Then one probe call is let through; success closes it, failure
  opens it for another 30 s. Only the probe's own result decides: a slow call that started before the breaker tripped
  can't close or re-open it.
- **Usage** (input, cached, cache-write, reasoning and output tokens, cost in USD) comes back on every reply. OpenRouter
  reports the real cost; for Anthropic it is computed from the prices in the model spec.
- **Metrics** on the admin listener: `humai_llm_calls_total{model}`, `humai_llm_failures_total{model}`,
  `humai_llm_failovers_total{model}` (calls that failed here and were retried elsewhere), `humai_llm_cost_usd_total{model}`,
  `humai_llm_breaker_open{model}`.
- `AI_PROVIDER=fake` (the default) runs the same models, weights and breakers against `ai/fake`, which answers canned
  lines after a log-normal delay shaped like M0's measurements (median about 600 ms, p95 about 1.1 s). No network, no
  cost.

## What each request sends

| | Anthropic (`ai/anthropic`, official Go SDK) | OpenRouter (`ai/openaicompat`, plain HTTP) |
|---|---|---|
| Reasoning | `thinking: {type: "disabled"}` on every call | `reasoning: {effort: "none"}` on every call |
| Output cap | `max_tokens: 120` | `max_tokens: 120` |
| Sampling | none (Haiku 5.5 rejects non-default values) | none |
| System prompt | two blocks: the static prompt with `cache_control`, then the persona | one system message, static part first so the prefix cache applies |
| Routing | | `provider: {order: ["deepinfra/fp8", "fireworks"], allow_fallbacks: true, data_collection: "deny", zdr: true}` |
| Other | SDK retries off: the router decides | `usage: {include: true}`; `user` = the room id for sticky routing |

Golden tests in each adapter package pin these bodies.

## What the providers keep

Checked 2026-12-13 from each provider's own documentation. Re-check before launch and whenever the model list changes.

- **Anthropic (Claude Haiku 5.5).** API inputs and outputs are deleted from Anthropic's backend within 30 days. Inputs
  and outputs that its trust and safety systems flag can be kept for up to 2 years, and classifier scores for up to
  7 years. Zero data retention needs a separate agreement with Anthropic, which we don't have.
  Source: [privacy.claude.com, "How long do you store commercial API data"](https://privacy.claude.com/en/articles/7996866-how-long-do-you-store-commercial-api-data).
- **OpenRouter.** `data_collection: "deny"` restricts a request to "providers which do not collect user data".
  `zdr: true` restricts it to zero-data-retention endpoints only. The default DeepSeek entry sends both.
  Source: [OpenRouter provider selection](https://openrouter.ai/docs/guides/routing/provider-selection.md),
  [OpenRouter ZDR](https://openrouter.ai/docs/guides/features/zdr.md).
- **DeepInfra** (first choice for DeepSeek). Inputs and outputs are held in memory only during inference and are not
  written to disk. Only metadata is logged, such as request id, cost and sampling parameters. DeepInfra says it doesn't
  train on customer data. Source: [DeepInfra data privacy](https://docs.deepinfra.com/account/data-privacy).
- **Fireworks** (fallback for DeepSeek). For open models, prompts and outputs stay in volatile memory for the request
  and aren't logged, unless the customer opts in. Token counts and similar metadata are logged. The exceptions, Batch
  API and stored Responses API, are APIs we don't use. Source:
  [Fireworks data handling](https://docs.fireworks.ai/guides/security_compliance/data_handling).

## Open questions

- **Live check, 2026-12-13 (run by Osama, cost $0.000005):** `deepseek/deepseek-v4.1-flash` with `data_collection:
  "deny"`, `zdr: true`, provider order `deepinfra/fp8` then `fireworks` and no fallbacks answered, served by DeepInfra.
  So `zdr: true` is on by default. Fireworks wasn't exercised because DeepInfra answered first, so whether Fireworks
  serves under `zdr: true` is still unverified. If it doesn't, OpenRouter skips it, and with DeepInfra down the router
  fails over to Haiku.
- The OpenRouter docs don't say whether a provider named in `order` that collects data is skipped under
  `data_collection: "deny"`. Both providers we name say they don't store prompts, so this doesn't matter today.
