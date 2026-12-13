# HUMAI Privacy Notice (DRAFT)

> **Draft, not legal advice. Needs review before use.** Written from [docs/plan.md](../plan.md) §5.4–5.5 and
> [docs/ai.md](../ai.md) as of 2026-12-13. Placeholders are in `[[DOUBLE BRACKETS]]`. `> CHECK:` notes are facts
> that must be re-verified against the shipped code and config before launch. Remove all `>` notes before publishing.

Effective date: `[[EFFECTIVE DATE]]`

## The short version

- We don't have accounts, and we don't ask for your name, email or age (beyond a tick box).
- **We don't keep your chats.** Messages pass through our server's memory and are gone when the round ends.
- **The one exception is a report.** If anyone reports a chat, that chat is stored **encrypted for 14 days** so a
  person can review it, then deleted.
- **When your partner is an AI, your messages are sent to an AI company** to generate its replies (details below).
- **We don't store your IP address.** We turn it into a scrambled code (a salted hash) that is kept in memory only, to
  stop people matching with themselves and to enforce limits and blocks.
- We keep anonymous game statistics (for example “guessed right, partner was AI”) that can't be linked to you.
- No cookies, no ads, no trackers.

## Who we are

`[[OPERATOR NAME]]`, `[[OPERATOR ADDRESS]]`, is responsible for your data (the “controller”). Contact:
`[[CONTACT EMAIL]]`. `[[If the operator is outside the EU/UK: EU representative under GDPR Art. 27:
[[EU REPRESENTATIVE]]; UK representative: [[UK REPRESENTATIVE]].]]`

## What we handle, why, and for how long

| What | Why | Legal basis (GDPR / UK GDPR) | How long |
|---|---|---|---|
| **Your chat messages** | To deliver them to your partner (human rounds) or to the AI (AI rounds) | Performing our agreement with you (Art. 6(1)(b)) | In server memory only, for the round. In human rounds the last 40 messages are held in memory until 60 seconds after the round ends, only so the chat can be reported, then dropped. Never written to disk or logs unless reported. |
| **Messages sent to an AI provider** (AI rounds only) | To generate the AI partner's replies | Art. 6(1)(b) | See “AI providers” below. |
| **Reported chats**: both sides' messages, times relative to the round start, whether the partner was human or AI (and which AI model and persona), the report reason, and a salted hash of the reported player's IP address | To review abuse and illegal content, and to extend blocks | Our legitimate interest in keeping players safe (Art. 6(1)(f)), and legal obligations where they apply (Art. 6(1)(c)) | Encrypted with a key that is not stored on the game server. Deleted automatically after **14 days**. |
| **Your IP address** | To connect you, stop you matching with yourself, and enforce rate limits and blocks | Legitimate interest in running the game securely (Art. 6(1)(f)) | Our game server turns it into a salted hash held **in memory only**. Blocks normally last 24 hours. The raw address is not stored by the game. |
| **Anonymous game statistics**: the hour of the round, whether the partner was human or AI, your guess, whether it was right, round length, number of messages, how the round ended, the AI model and prompt version | To show public stats and improve the game | Legitimate interest (Art. 6(1)(f)) | Kept indefinitely. It contains no message text, no IP and no identifier, and isn't linked to reports. |
| **A temporary reconnect code** in your browser's session storage | To let you rejoin a round if your connection drops | Art. 6(1)(b) | Deleted when you close the tab. |
| **Server metrics** (counts such as “rounds per minute”) | To keep the service running | Legitimate interest (Art. 6(1)(f)) | Counts only, nothing about individual players. |

> CHECK: the IP hash salt. If the salt lives only in memory and rotates on restart, the hash kept with a report stops
> matching after a restart; the notice is still accurate, but BE-17/BE-18 should confirm how blocks are extended.
> CHECK: whether the IP hash is stored inside the encrypted report or next to it in plain form (plan §5.5 says “kept
> with the report”). If it's in plain form, say “a salted hash of the reported player's IP address, stored unencrypted
> next to the encrypted chat”.
> CHECK (OPS-04): our hosting provider `[[HOSTING PROVIDER AND COUNTRY]]`, the reverse proxy (Caddy) and any CDN
> (Cloudflare) all see IP addresses. Access logs must be off or stripped of IPs, and any CDN's own retention must be
> named here, or the sentence “the raw address is not stored” is untrue.

Chats can contain anything a player types, including sensitive information. Please don't share personal details in
the game; the rules forbid it.

## AI providers

When your partner is an AI, the messages of that round (yours and the AI's) are sent to one of these companies so it
can write the next reply. We send only the conversation text and instructions for the AI's character. We don't send
your IP address or any identifier of you.

| Provider | Model | Location | What they keep, per their own documentation |
|---|---|---|---|
| **Anthropic PBC** (direct) | Claude Haiku | USA | Deleted from Anthropic's systems within 30 days. Conversations flagged by Anthropic's safety systems may be kept up to 2 years, and safety scores up to 7 years. Not used for training. |
| **OpenRouter, Inc.** (routing service) | passes requests to the providers below | USA | `[[CHECK: OpenRouter prompt logging is off for our account; state what OpenRouter keeps]]` |
| **DeepInfra, Inc.** (via OpenRouter) | DeepSeek V4.1 Flash (an open model; the text is not sent to DeepSeek the company) | USA | Held in memory while generating the reply, not written to disk; only metadata (such as request id and cost) is logged. Not used for training. |
| **Fireworks AI, Inc.** (via OpenRouter, backup) | DeepSeek V4.1 Flash | USA | Held in memory for the request and not logged; only metadata such as token counts is logged. |

We only use routes that, per OpenRouter, don't collect user data.

> CHECK: OpenRouter routing today is `allow_fallbacks: true` (docs/ai.md), so OpenRouter may pick a provider other
> than DeepInfra or Fireworks (still one that “does not collect user data”). Either set `allow_fallbacks: false`
> and/or `zdr: true` (the coordinator's live-check command already uses both), or reword the table as “providers
> that, per OpenRouter, don't keep your data, such as DeepInfra and Fireworks”.
> CHECK: provider locations (all four are US companies; DeepInfra/Fireworks data-centre region not confirmed). Re-check
> retention against docs/ai.md and each provider's page before launch.
> GUESS: whether Anthropic's “not used for training” statement applies to our API tier. It does for the commercial
> API per Anthropic's terms, but confirm.

## Sharing

We don't sell or share your data for advertising. We share it only with:

- the AI providers above, in AI rounds;
- our hosting provider `[[HOSTING PROVIDER AND COUNTRY]]`, which runs our server;
- `[[REPORT REVIEWER ROLE]]`, who can decrypt and read reported chats;
- the police or other authorities, when the law requires it or when a reported chat shows a serious risk to someone's
  safety or a serious crime (for example child sexual abuse material).

## International transfers

The AI providers are in the USA. When we send them messages we rely on `[[EU–US Data Privacy Framework certification
of the provider / Standard Contractual Clauses in the provider's data processing terms]]` and the UK equivalents.

> CHECK: which mechanism each provider offers (DPA + SCCs, DPF listing). This needs to be confirmed per provider.

## Your rights

You have rights to access, correct, delete or restrict your data, to object to processing based on legitimate
interests, and to complain to a data protection authority (in the UK, the Information Commissioner's Office,
ico.org.uk; in the EU, your national authority).

Because we don't keep accounts, names or IP addresses, we usually can't tell which data is yours. If you want to use
a right for a reported chat, email `[[CONTACT EMAIL]]` with the approximate time of the round and what was said, and we
will do our best within 14 days of the report, after which it is deleted anyway.

## Age

HUMAI is for people aged 18 and over. We don't knowingly handle data of anyone under 18. If you believe a child is
using the game, email `[[CONTACT EMAIL]]`.

## Changes

We will update this notice when what we do changes, for example when we add or change an AI provider. The date at the
top shows the latest version.
