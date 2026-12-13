# Protocol: WebSocket events and `/api/stats`

The source of truth is **[`contracts/protocol.schema.json`](../contracts/protocol.schema.json)** (JSON Schema 2020-12).
This page explains it. If the two disagree, the schema wins and this page has a bug.

- **Backend:** `backend/internal/protocol` has one Go struct per event, plus `Decode` (client frames, strict) and
  `Encode` (server frames). A contract test validates an example of every Go event against the schema. It also fails if
  any of these drift from the schema: the Go types, the event `type` sets, `Decode`'s field lists or the error codes.
- **Frontend:** the TypeScript types are generated from the schema's `$defs` (`ClientEvent`, `ServerEvent`,
  `ErrorCode`, `Stats`). Never edit them by hand.

## Envelope

- Every frame is one JSON text message: an object discriminated on `type`.
- **Server → client** frames also carry `seq`, a per-connection counter that starts at 1. The client uses it to spot
  gaps after a resume.
- Times (`serverNow`, `endsAt`, `at`, …) are **integer Unix milliseconds**. The client derives its clock offset from
  `serverNow`, and the countdown from `endsAt`. There is no tick stream.

## Limits

| What | Limit | On violation |
|---|---|---|
| Inbound frame | ≤ 1024 bytes | `protocol.invalid` |
| `chat_message.text` | 1–512 bytes of UTF-8 **after NFC normalization** (the server stores the NFC form) | `chat.too_long` (empty: `protocol.invalid`) |
| `clientMsgId` | 1–64 bytes | `protocol.invalid` |
| `resume.token` | 1–128 bytes | `protocol.invalid` |
| Frame encoding | valid UTF-8 JSON object, no trailing data | `protocol.invalid` |
| Fields | exactly the schema's fields (case-sensitive); unknown fields, wrong types and unknown enum values are rejected | `protocol.invalid` |

The schema's `maxLength: 512` counts characters, which is a looser bound than the server's 512-byte check. The client
should count bytes too (`new TextEncoder().encode(text.normalize("NFC")).length`).

## Client → server

| `type` | Payload | Notes |
|---|---|---|
| `find_session` | `{ ageConfirmed: true }` | Only from landing or revealed. Without `ageConfirmed: true` the server answers `age.not_confirmed` (D7). |
| `cancel_search` | `{}` | Leave the queue. |
| `chat_message` | `{ clientMsgId, text }` | The server answers `message_ack` or `message_rejected` with the same `clientMsgId`. |
| `typing` | `{ state: "start" \| "stop" }` | The client throttles it, and the server normalizes it. |
| `request_vote` | `{}` | Early guess. Allowed after `earliestGuessAt` **and** 2 messages from each side (D11), else `vote.too_early`. Locks only this seat's chat; the partner gets `partner_deciding` (D2). |
| `submit_guess` | `{ guess: "human" \| "ai" }` | Once per round, else `vote.already_cast`. |
| `resume` | `{ token }` | `resumeToken` from `match_found`, within the 15 s grace, else `session.expired`. |
| `report` | `{ reason: "harassment" \| "sexual" \| "hate" \| "spam" \| "other" }` | During the round or ≤ 60 s after the reveal (D6), else `report.window_closed`. |

## Server → client

All of these carry `seq`.

| `type` | Payload | Notes |
|---|---|---|
| `searching` | `{}` | In the queue. |
| `match_found` | `{ roundId, serverNow, endsAt, earliestGuessAt, resumeToken }` | The round starts. |
| `chat_message` | `{ id, from: "partner", text, at }` | A message from the partner. |
| `message_ack` | `{ clientMsgId, id, at }` | Your message was delivered. |
| `message_rejected` | `{ clientMsgId, code }` | E.g. `chat.blocked_content`, `chat.too_fast`, `chat.too_long`. |
| `partner_typing` | `{ state: "start" \| "stop" }` | Normalized the same way for humans and bots. |
| `partner_deciding` | `{}` | The partner locked their chat to vote early (D2). It is sent for bots too, so it is no tell. |
| `report_ack` | `{}` | The report is stored (D6). |
| `timer_sync` | `{ serverNow, endsAt }` | Sent on resume and every 30 s. |
| `round_end` | `{ reason: "timeout" \| "early_guess" \| "partner_left", voteEndsAt }` | `early_guess` means **you** voted early (D2). `partner_left` means the partner's seat was gone after the resume grace. |
| `reveal_result` | `{ partner: "human" \| "ai", yourGuess, correct, stats: { globalAccuracy } }` | `yourGuess` and `correct` are `null` if you didn't vote in time (D12: no score). `globalAccuracy` is `null` before any scored round. Never names the model or persona. |
| `error` | `{ code, retryAfterSec? }` | A connection-level error; see the codes below. |

## Error codes

These are defined once in Go (`protocol.Err*`) and in the schema's `$defs.ErrorCode`, and a test keeps them equal. A
test also fails if a code has no row here. Once the frontend exists, its messages file holds the shipped text (plan
§2); this column is the reference wording.

| Code | Sent in | User-facing text |
|---|---|---|
| `server.busy` | `error` (+ `retryAfterSec`) | Lots of people are playing right now. Try again in a moment. |
| `server.ai_capacity` | `error` (+ `retryAfterSec`) | We can't start a round right now. Try again in a moment. |
| `rate.limited` | `error` (+ `retryAfterSec`) | You're going a bit fast. Wait a moment and try again. |
| `protocol.invalid` | `error` | Something went wrong with the connection. Please reload the page. |
| `session.expired` | `error` | This round has ended. Start a new one. |
| `chat.blocked_content` | `message_rejected` | That message can't be sent. |
| `chat.too_fast` | `message_rejected` | Slow down a little. |
| `chat.too_long` | `message_rejected` | That message is too long. |
| `vote.too_early` | `error` | You can guess after 20 seconds and two messages each. |
| `vote.already_cast` | `error` | You've already made your guess. |
| `report.window_closed` | `error` | It's too late to report this chat. |
| `age.not_confirmed` | `error` | Please confirm you're 18 or older to play. |

`server.ai_capacity` deliberately doesn't say "AI": the text must not hint at what the next partner will be.

## `GET /api/stats`

Schema `$defs.Stats`. The response is cached for 30 s on the server (BE-15).

```json
{
  "rounds": 1200,
  "scoredRounds": 1100,
  "accuracy": 0.58,
  "accuracyByPartner": { "human": 0.66, "ai": 0.5 },
  "aiShare": 0.49,
  "fooledRate": [{ "modelId": "deepseek-v4.1-flash", "promptVersion": "partner.v2", "n": 300, "rate": 0.52 }],
  "updatedAt": 1765600000000
}
```

- Ratios are 0..1. `null` means there's nothing to compute it from yet.
- `rounds` counts every player-round. `scoredRounds` counts rounds with a vote. Accuracy uses **scored rounds only**
  (D12).
- `aiShare` is the **real** share of rounds with an AI partner (D1), not the configured target.
- `fooledRate` is the share of scored AI rounds where the player guessed `human`, per model and prompt version. A cell
  appears **only when `n ≥ 50`**: smaller cells are noisy and could identify players.

## Versioning

- The protocol is **v1**. Within v1, changes are **additive only**: a new event type, or a new optional field. Clients
  must ignore server event types they don't know. The server rejects unknown client fields, so a new client field
  needs the server change to land first.
- A breaking change (removing or renaming a field or event, or changing a type or meaning) needs an ADR and a version
  bump.
- **Contract changes are backend work.** A schema change lands in a backend task with its Go types and the contract
  test, before any frontend task relies on it. A frontend agent that needs a change opens an issue labelled `contract`.
