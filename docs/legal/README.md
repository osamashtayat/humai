# Legal drafts (P-02)

> **Draft, not legal advice.** Written by an AI agent from the product docs and public sources on 2026-12-13.
> Nothing here is approved. A qualified lawyer (or at least the owner, line by line) must review every file before
> FE-07 puts any of it in front of players.

| File | What it is | Used by |
|---|---|---|
| [terms.md](terms.md) | Terms of use (18+ only) | FE-07 `/terms` page |
| [privacy.md](privacy.md) | Privacy notice | FE-07 `/privacy` page |
| [ai-disclosure.md](ai-disclosure.md) | The AI disclosure line and where it must appear | FE-02 landing, FE-03 chat header, FE-07 |
| [compliance-memo.md](compliance-memo.md) | UK Online Safety Act, EU DSA, EU AI Act, provider usage policies, countries to block | Owner decisions before OPS-07 (launch) |

## How to read the drafts

- Filled (Osama, 2026-12-14): operator **Osama**, an individual in Amman, Jordan; contact **lohengram23@gmail.com**;
  governing law **Jordan**, courts of **Amman**.
- Filled 2026-12-14 (Osama): effective date 14 December 2026; no postal address; reports reviewed by "we" (the
  operator); complaints answered within 5 days; liability limited to what the player paid (nothing, the game is free),
  Osama's "limited to our budget"; hosting and backup providers named by category only.
- **Removed at Osama's request: the EU representative.** GDPR Art. 27 and DSA Art. 13 likely require one for a
  non-EU operator serving EU players. Risk accepted for now; revisit if EU traffic grows.
- No `[[placeholders]]` remain in terms.md or privacy.md.
- `> GUESS:` notes mark statements the agent inferred rather than checked. Each one needs a decision or a lawyer.
- `> CHECK:` notes mark facts that are true of the code today but could change (providers, retention, routing).
  The privacy notice must be re-checked against [docs/ai.md](../ai.md) and the server config before launch and
  whenever `AI_MODELS` or a provider changes.
- Strip all `>` review notes before publishing.

## Owner decisions (Osama, 2026-12-14)

Accepted: the UK is geoblocked at launch; the
countries in memo §6 are blocked; the privacy notice names AI providers by category and hosting logs keep no IPs;
chat is English only, and messages in non-Latin scripts can't be sent.

Decided: the bot **keeps denying** being an AI when asked. The terms, landing line, checkbox and chat header say up
front that a partner may be an AI that claims to be human. The policy risk (Anthropic usage policy, AI Act Art. 50) is
noted in memo §4.

Still open before these texts go live: the operator's identity and the other placeholders, who reviews reports
(P-03), the geoblock and English-only send filter built, and OPS-04 hosting with IP-free logs.
