# ADR-0006: partner.v6 is the live partner prompt

- **Status:** Accepted (owner), 2026-12-14
- **Date:** 2026-12-14
- **Revises:** ADR-0001's live prompt (`partner.v2`) and ADR-0004's launch A/B (`partner.v2=50,partner.v4=50`)
- **Inputs:** BE-22 and BE-23 live evals (docs/backlog.md), ADR-0005 (DeepSeek only)

## Context
In live play the owner caught the bot by its habits: lines ending with a full stop, "lol" at the start of most
replies, and the same answer to the same probe. v5 and v6 targeted these. The v6 eval on DeepSeek V4.1 Flash, now the
only model (ADR-0005), passed all 33 cases, and `-compare partner.v5,partner.v6` found no case worse. Across the 23
cases every version shares, "lol" opens 1% of v6 replies (v4: 30%) and 9% repeat a run word for word (v4: 16%). No
reply ends with a full stop.

## Decision
`prompts.Partner` is `partner.v6`, so every room uses it while `PROMPT_WEIGHTS` is empty. The owner chose a full
switch over keeping an A/B with v2. Older versions stay embedded for evals and analytics.

## Consequences
- Production needs no `PROMPT_WEIGHTS`. Leave it empty, or the weights there win.
- Fooled rates for v2 and v4 stop growing. A later A/B (e.g. `partner.v6=50,partner.v7=50`) still needs no code
  change.
