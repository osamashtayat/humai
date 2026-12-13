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

- `[[DOUBLE BRACKETS]]` are placeholders the owner must fill. None of these are known yet:
  `[[OPERATOR NAME]]`, `[[OPERATOR ADDRESS]]`, `[[CONTACT EMAIL]]`, `[[GOVERNING LAW]]`, `[[COURTS]]`,
  `[[HOSTING PROVIDER AND COUNTRY]]`, `[[EFFECTIVE DATE]]`, `[[EU REPRESENTATIVE]]`, `[[UK REPRESENTATIVE]]`,
  `[[ONLINE SAFETY CONTACT PERSON]]`.
- `> GUESS:` notes mark statements the agent inferred rather than checked. Each one needs a decision or a lawyer.
- `> CHECK:` notes mark facts that are true of the code today but could change (providers, retention, routing).
  The privacy notice must be re-checked against [docs/ai.md](../ai.md) and the server config before launch and
  whenever `AI_MODELS` or a provider changes.
- Strip all `>` review notes before publishing.

## Decisions the owner has to make (summary; details in the memo)

1. **The bot says "lol no" when asked if it is an AI** (`backend/prompts/partner.v2.md`). That active denial is the
   biggest risk under both the Anthropic usage policy and the EU AI Act guidance. Options are in memo §4.
2. **Who the operator is** (person or company, which country). This decides governing law, GDPR representatives and
   which regulator is "home".
3. **Whether to launch in the UK** with only an 18+ tick box, since Ofcom treats self-declaration as not effective.
4. **Countries to block at launch** (memo §6).
5. **Who reviews reports** (P-03): the terms and privacy notice name this role.
