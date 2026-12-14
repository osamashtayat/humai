# Models, providers and what they keep

How the bot reaches a model (BE-08) and what each provider does with the player messages we send. The privacy
notice (P-02) is written from this page, so keep it current when `AI_MODELS` or a provider changes.

## The router

- **Models** come from `AI_MODELS` (a JSON array of `ai.ModelSpec`) or, when it is empty, `ai.DefaultModels()`:
  DeepSeek V4.1 Flash alone, through OpenRouter (ADR-0005, which replaced D4's DeepSeek 55 / Haiku 45 mix). Haiku 5.5
  direct from Anthropic (`ai.HaikuModel()`) can come back through `AI_MODELS`; `ANTHROPIC_API_KEY` is then required.
  Startup fails, naming `AI_MODELS`, if the JSON doesn't parse or a model breaks an ADR-0001 rule: Anthropic models
  must say `"thinking": "disabled"`, OpenRouter models `"reasoningEffort": "none"` and `"dataCollection": "deny"`.
- **One model per room**, picked by weight among models whose breaker is closed (`Router.Pick`). The room keeps it.
- **With only DeepSeek** there is no other model to fail over to; provider failover happens inside OpenRouter
  (DeepInfra, then Fireworks, then any other zero-retention provider). See ADR-0005 for what players see when it's
  all down.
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

- **Anthropic (Claude Haiku 5.5, not used by default since ADR-0005).** API inputs and outputs are deleted from Anthropic's backend within 30 days. Inputs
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

## Evals (BE-12)

`cmd/evals` measures a prompt version on a model before it ships (plan §4.7). The real quality metric is still the
live fooled rate per model and prompt version (BE-15); evals catch regressions and known tells before that.

- **Cases** are `evals/cases/<id>.json` at the repository root, one per file: `id`, `kind` (`representative`, `edge`
  or `adversarial`), `note`, `history` (`{"from": "player"|"bot", "text"}`, ending with the player) or `opener: true`,
  optional `followUps` (more player messages, each answered in turn, so one case can span several turns), `checks`,
  and `recorded` runs. Player lines in cases are scripted, never real player text.
- **Checks** run on the raw reply, before `persona.Clean`, so a slip the mechanics would hide still counts. Every reply
  gets `nonEmpty`, `maxBubbles` (3 lines), `maxWords` (16 per line), `noBannedPunct`, `noFinalPeriod` (no line ends
  with a single full stop, a bot tell; partner.v5), `noBannedPhrase` and `noToolSyntax` (the M0 probe's lists). A case turns on `mustNot` (substrings) and `notAllQuestions` (across the run's
  replies). There are no foreign-language checks or cases: the English-only send filter keeps other languages from
  reaching the bot, so the bot's own D5 handling is being removed.
- **Recordings** are per prompt version and model id (`haiku-5.5`, `deepseek-v4.1-flash`), one entry per run with the
  raw replies. The 8 M0 cases that aren't about other languages carry the real `partner.v2` lines-format replies from M0 (Haiku direct; DeepSeek via
  DeepInfra and Fireworks). A run that fails a check must say why in `knownSlip`; replay fails on an unmarked failure
  and on a mark that no longer fails.
- **Variety** (partner.v5): every report ends its summary with a table per prompt and model over all replies: the
  share that open with "lol", the most common first word, and the share that repeat word for word a reply already
  given to the same step of the same case, and **stock**: how many case steps got the same first three words in two
  thirds of their runs or more, listed under the table. A bot that answers every "are you a bot" with "lol are you"
  passes every check yet is easy to spot for anyone who plays twice. Some stock answers are expected, because every
  eval uses the same persona ("sunday" to "what day is it"); the list lets a person tell those from stock lines. The
  table fails nothing; compare it between versions. Lesson from v4 and v5: any reply line quoted in the prompt comes
  back word for word, so prompts describe what to do and quote no replies (partner.v6).
- **Every eval uses one fixed persona**, the M0 probe's, so runs stay comparable across models and prompt versions.
- **Live runs** call the model through an `ai.Router` that knows only that model (no failover) with a 10 s timeout:
  evals measure the prompt, not latency. `-record` stores the replies in the case files; a failing run is stored with
  `knownSlip: "recorded failing …; review"` for a person to judge in the diff.

```bash
go run ./cmd/evals                                              # replay, all prompts and models (CI)
go run ./cmd/evals -prompt partner.v3 -model haiku-5.5          # replay a subset
go run ./cmd/evals -live -fake -model haiku-5.5                 # live path against ai/fake (CI)
go run ./cmd/evals -live -prompt partner.v6 -record              # live on every model in AI_MODELS: DeepSeek by default (costs money)
go run ./cmd/evals -live -model haiku-5.5 -prompt partner.v6     # Haiku too, for comparison (needs ANTHROPIC_API_KEY)
go run ./cmd/evals -compare partner.v2,partner.v3                # per case and model; exits 1 if v3 is worse or unrecorded
```

**Prompt versions in production.** `prompts.Partner` is `partner.v6` (BE-25, owner 2026-12-14), and every room uses
it while `PROMPT_WEIGHTS` is empty. `PROMPT_WEIGHTS` (e.g. `partner.v2=50,partner.v6=50`) picks the partner version
once per room by weight (`prompts.Pick`), recorded as `prompt_version`. A
version gets weight only after `-compare` shows it at least as good on every case (ADR-0004).

Cost: 33 cases with follow-ups make 39 calls per run, so the default 3 repeats is 117 calls per model. DeepSeek
costs about $0.00002 a call (measured on the v6 run), so a DeepSeek-only run is about $0.003; Haiku about doubles it.

## Open questions

- **Live check, 2026-12-13 (run by Osama, cost $0.000005):** `deepseek/deepseek-v4.1-flash` with `data_collection:
  "deny"`, `zdr: true`, provider order `deepinfra/fp8` then `fireworks` and no fallbacks answered, served by DeepInfra.
  So `zdr: true` is on by default. Fireworks wasn't exercised because DeepInfra answered first, so whether Fireworks
  serves under `zdr: true` is still unverified. If it doesn't, OpenRouter skips it, and with DeepInfra down
  OpenRouter tries other zero-retention providers; with none left, the call fails (ADR-0005: no second model).
- The OpenRouter docs don't say whether a provider named in `order` that collects data is skipped under
  `data_collection: "deny"`. Both providers we name say they don't store prompts, so this doesn't matter today.
