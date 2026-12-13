# Moderation and reports

How HUMAI keeps abuse out of chats and what happens when a player reports one. The mechanism is built (BE-16, BE-17,
BE-18). **The operational policy (who reviews reports, how often, and what they do) is the owner's decision, P-03, and
is a placeholder below.**

## The text filter (BE-16)

Every chat message, the bot's included, passes `moderation.Filter` in the room before it is relayed. A blocked message
gets `message_rejected{chat.blocked_content}`, isn't relayed and isn't logged. `/metrics` counts blocks by rule
(`humai_moderation_blocked_total{rule}`), never by content.

- **Normalization** first: NFKC, lower case, accents, Cyrillic and Greek lookalike letters, leetspeak inside words,
  apostrophes, spaced-out letters (`f a g`, `f.a.g`), and a word split in two.
- **Word list:** `backend/internal/moderation/lists/blocked.txt`. It covers slurs, targeted abuse, self-harm incitement,
  threats and sexual harassment. It deliberately leaves out ordinary swearing, because humans swear and blocking it
  would make them easier to tell from the bot. Change it by PR. The tests hold a sample of normal chat that must keep
  passing.
- **Patterns:** links, e-mail addresses, phone numbers, and `@handle` next to a platform name.
- **Spam:** a letter 15+ times or a word 8+ times in a row in one message, and the same line three times in a row from
  one seat.
- **Classifier:** an optional `Classifier` hook, off.

## Limits and blocks (BE-17)

All limits are kept per salted IP hash, in RAM only:

- 30 rounds an hour (`ROUNDS_PER_HOUR`). Skipped rounds count, and a cancelled search is refunded.
- 2 messages a second per connection.
- 3 connections per IP.
- A temporary block list: a blocked hash gets `rate.limited` with the time left on `find_session`.

## Reports (BE-18, D6, plan §5.5)

1. **The ring buffer.** While a round runs, the room keeps its last 40 accepted messages in RAM, for both human and AI
   rounds. Nothing else reads it. It is dropped when the room ends: 60 s after the last player still connected
   finished, or at once if both are gone or the server is shutting down.
2. **Making a report.** A player can report during the round or for 60 s after their own reveal or skip, once per round.
   The reported side's IP hash goes on the block list for 24 h at once. An AI partner has none.
3. **What is stored.** If `REPORTS_PUBLIC_KEY` is set, the conversation is serialized and encrypted with
   [age](https://age-encryption.org). The serialized report holds both sides' text with times from the round start,
   the reason, the partner type, the model, prompt version and persona vibe for an AI partner, and the reported IP hash
   for a human one. It is stored as one row of `reports(id, created_at, expires_at, ciphertext)` in the analytics
   database, unlinked from `round_outcomes`. The server only has the public key, so it can't read what it stored.
4. **Deletion.** Rows are deleted 14 days after `created_at`. The purge runs at start and then hourly.
5. **No key configured.** Without `REPORTS_PUBLIC_KEY` (development), a report still blocks and is acked, but nothing is
   kept.

The IP hash in a report is salted per server process, so it only identifies the player until the next restart. A
reviewer who wants to extend a block must act before then. Persistent bans are out of scope.

### Keys and review tool

```bash
cd backend
go run ./cmd/reports keygen -out ~/humai-reports.key   # prints REPORTS_PUBLIC_KEY=age1pq…; the file never goes on the server
go run ./cmd/reports list -db humai.db                 # against a copy of the server's database
go run ./cmd/reports show -db humai.db -identity ~/humai-reports.key [-id 3]
```

`keygen` makes a post-quantum hybrid age key, which age recommends. A plain X25519 `age1…` key from the `age` tool,
as plan §5.5 named it, works too.

## Operational policy (P-03: placeholder)

> **To be decided by the owner (P-03) before launch.** Until then, no one is assigned to read reports.

- **Who holds the private key and reads reports:** TBD.
- **How often reports are reviewed:** TBD. It has to be within 14 days, and sooner if a block is to be extended
  before a restart.
- **What a reviewer may do:** TBD. For example nothing, extend a block, or escalate (illegal content, threats).
  Extending a block needs a tool that doesn't exist yet, and becomes a task once this is decided.
- **Escalation and legal duties** (UK Online Safety Act, EU DSA): TBD with P-02.
