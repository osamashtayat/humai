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
- **When your partner is an AI, your messages are sent to an AI provider** to generate its replies (details below).
- **We don't store your IP address**, and our hosting logs don't keep it. We turn it into a scrambled code (a salted
  hash) that is kept in memory only, to stop people matching with themselves and to enforce limits and blocks.
- We keep anonymous game statistics (for example “guessed right, partner was AI”) that can't be linked to you.
- No cookies, no ads, no trackers.

## Who we are

Osama, `[[OPERATOR ADDRESS]]`, is responsible for your data (the “controller”). Contact:
lohengram23@gmail.com. Our representative in the EU under GDPR Art. 27: `[[EU REPRESENTATIVE]]`.

## What we handle, why, and for how long

| What | Why | Legal basis (GDPR / UK GDPR) | How long |
|---|---|---|---|
| **Your chat messages** | To deliver them to your partner (human rounds) or to the AI (AI rounds) | Performing our agreement with you (Art. 6(1)(b)) | In server memory only, for the round. In human rounds the last 40 messages are held in memory until 60 seconds after the round ends, only so the chat can be reported, then dropped. Never written to disk or logs unless reported. |
| **Messages sent to an AI provider** (AI rounds only) | To generate the AI partner's replies | Art. 6(1)(b) | See “AI providers” below. |
| **Reported chats**: both sides' messages, times relative to the round start, whether the partner was human or AI (and which AI model and persona), the report reason, and a salted hash of the reported player's IP address | To review abuse and illegal content, and to extend blocks | Our legitimate interest in keeping players safe (Art. 6(1)(f)), and legal obligations where they apply (Art. 6(1)(c)) | Encrypted with a key that is not stored on the game server. Deleted automatically after **14 days**. Encrypted backup copies are deleted within 7 more days. |
| **Your IP address** | To connect you, stop you matching with yourself, and enforce rate limits and blocks | Legitimate interest in running the game securely (Art. 6(1)(f)) | Our game server turns it into a salted hash held **in memory only**. Blocks normally last 24 hours. The raw address is not stored: our server and hosting logs keep no IP addresses. Our CDN provider, Cloudflare, sees it to deliver the site and tells our server your country, so we can block the countries in our Terms. We have turned off Cloudflare's request logging. |
| **Anonymous game statistics**: the hour of the round, whether the partner was human or AI, your guess, whether it was right, round length, number of messages, how the round ended, the AI model and prompt version | To show public stats and improve the game | Legitimate interest (Art. 6(1)(f)) | Kept indefinitely. It contains no message text, no IP and no identifier, and isn't linked to reports. |
| **A temporary reconnect code** in your browser's session storage | To let you rejoin a round if your connection drops | Art. 6(1)(b) | Deleted when you close the tab. |
| **Server metrics** (counts such as “rounds per minute”) | To keep the service running | Legitimate interest (Art. 6(1)(f)) | Counts only, nothing about individual players. |
| **Error reports** when something breaks: what went wrong and where in our code, the page address without anything after “?”, your browser and operating system type, and how long the page took to load | To find and fix bugs | Legitimate interest (Art. 6(1)(f)) | Kept by our error-tracking provider, Sentry, for up to 90 days. They contain no chat messages, no IP address and no identifier: your browser sends them to our own server, which removes anything that could identify you before passing them on. |

> CHECK: the IP hash salt. If the salt lives only in memory and rotates on restart, the hash kept with a report stops
> matching after a restart; the notice is still accurate, but BE-17/BE-18 should confirm how blocks are extended.
> CHECK: whether the IP hash is stored inside the encrypted report or next to it in plain form (plan §5.5 says “kept
> with the report”). If it's in plain form, say “a salted hash of the reported player's IP address, stored unencrypted
> next to the encrypted chat”.
> CHECK (OPS-04, decided 2026-12-14): hosting logs keep no IPs. The reverse proxy (Caddy) access logs must be off or
> stripped of IPs, and if a CDN (e.g. Cloudflare) is used its own logging must be off or named here as a recipient.
> Otherwise “our server and hosting logs keep no IP addresses” is untrue.

Chats can contain anything a player types, including sensitive information. Please don't share personal details in
the game; the rules forbid it.

## AI providers

When your partner is an AI, the messages of that round (yours and the AI's) are sent to an AI provider so it can write
the next reply. We send only the conversation text and instructions for the AI's character. We don't send your IP
address or any identifier of you.

We only use AI providers and routes that:

- don't use your messages to train their models;
- either don't store the messages at all (they are processed in memory and discarded), or delete them within
  30 days, except where the provider's safety systems flag a conversation for abuse review;
- are bound by data processing terms with us.

Our AI providers are currently based in the USA. They can change as we test models. The current list, with each
provider's retention, is available on request at lohengram23@gmail.com.

> CHECK: the bullets must stay true for every model in `AI_MODELS`. Today (docs/ai.md): Anthropic direct (deleted
> within 30 days; flagged content up to 2 years, classifier scores up to 7 years), and DeepSeek V4.1 Flash via
> OpenRouter with `zdr: true` and `data_collection: deny` (DeepInfra, Fireworks: in memory only). Publish the provider
> list page (or answer requests) from docs/ai.md. GDPR Art. 13 allows naming “categories of recipients”, which is
> what this section does; a lawyer should confirm that's enough.

## Sharing

We don't sell or share your data for advertising. We share it only with:

- AI providers, in AI rounds (see above);
- our hosting provider `[[HOSTING PROVIDER AND COUNTRY]]`, which runs our server, and our backup storage provider
  `[[BACKUP PROVIDER]]`, which only holds encrypted copies;
- our CDN provider, Cloudflare, which delivers the site and sees your IP address to do so;
- our error-tracking provider, Sentry (Functional Software, Inc.), which stores error reports in the EU (Germany) and
  never receives your IP address or chat messages;
- `[[REPORT REVIEWER ROLE]]`, who can decrypt and read reported chats;
- the police or other authorities, when the law requires it or when a reported chat shows a serious risk to someone's
  safety or a serious crime (for example child sexual abuse material).

## International transfers

Our AI providers are currently in the USA. When we send them messages we rely on `[[EU–US Data Privacy Framework certification
of the provider / Standard Contractual Clauses in the provider's data processing terms]]` and the UK equivalents.

> CHECK (OPS-12): Sentry is a US company storing our data in its EU (Frankfurt) region. Accept its Data Processing
> Addendum (sentry.io/legal/dpa, includes SCCs) in the Sentry organization settings, and confirm the 90-day retention
> for the organization's plan.
> CHECK: which mechanism each provider offers (DPA + SCCs, DPF listing). This needs to be confirmed per provider.

## Your rights

You have rights to access, correct, delete or restrict your data, to object to processing based on legitimate
interests, and to complain to a data protection authority (in the UK, the Information Commissioner's Office,
ico.org.uk; in the EU, your national authority).

Because we don't keep accounts, names or IP addresses, we usually can't tell which data is yours. If you want to use
a right for a reported chat, email lohengram23@gmail.com with the approximate time of the round and what was said, and we
will do our best within 14 days of the report, after which it is deleted anyway.

## Age

HUMAI is for people aged 18 and over. We don't knowingly handle data of anyone under 18. If you believe a child is
using the game, email lohengram23@gmail.com.

## Changes

We will update this notice when what we do changes, for example when we add or change an AI provider. The date at the
top shows the latest version.
