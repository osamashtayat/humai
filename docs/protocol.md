# HUMAI protocol

The WebSocket protocol between the browser and the server, and the `GET /api/stats` response.

**Source of truth:** [`contracts/protocol.schema.json`](../contracts/protocol.schema.json) (JSON Schema 2020-12).
Go types and the strict decoder are in [`backend/internal/protocol`](../backend/internal/protocol); frontend types are
generated from the schema (FE-00, `npm run protocol:types`) and never hand-edited. This page explains the schema and lists
what the schema can't say. Background and reasons: [plan.md §2](plan.md), owner decisions D1–D12 (plan §8).

## Envelope

- Every frame is one JSON object `{ "type": string, ...payload }`, text frames only.
- Server events also carry `seq`: per player session, starting at 1 and growing by 1 with every event, continuing
  across a resume, so the client can spot a gap.
- Times are integers, **Unix epoch milliseconds from the server clock**. The client keeps `offset = serverNow - Date.now()`
  from `match_found` / `timer_sync` and shows `endsAt` against its corrected clock; there is no tick stream.
- Ids (`clientMsgId`, `roundId`, message `id`) are 1–64 characters of `[A-Za-z0-9_-]`. Resume tokens are 16–128
  characters of the same alphabet.

## Limits and rules the schema can't express

| Rule | Value | On violation |
|---|---|---|
| Inbound frame size | ≤ 1024 bytes (`MaxFrameBytes`) | the server closes the socket with 1009 (message too big); the transport's read limit, BE-03 |
| Chat text size | ≤ 512 bytes of UTF-8 **after NFC normalization** (`MaxTextBytes`) | `message_rejected{chat.too_long}` |
| Chat text content | not empty/whitespace-only; no control chars, BiDi override/isolate chars, or > 3 consecutive combining marks (Zalgo) | `message_rejected{protocol.invalid}` |
| Chat text script (English only, BE-21) | no letter outside the Latin script: Arabic, Cyrillic, Greek, Hebrew, Han, Hangul, Devanagari… are refused. Accented Latin letters, digits, punctuation, symbols and emoji are allowed. Checked after the rules above | `message_rejected{chat.not_english}` |
| JSON | valid UTF-8, one value, no duplicate keys, keys match case exactly | `error{protocol.invalid}` |

The schema's `maxLength: 512` on `text` counts characters, so it's only an upper bound; the byte rule above is the real
limit. The frontend checks the same numbers before sending (`new TextEncoder().encode(text.normalize('NFC')).length`).
Escaping can push a frame past 1 KB even when the text fits (512 bytes of `"` escape to 1024), so the client checks the
encoded frame too. The server normalizes to NFC before relaying: what the partner sees is the normalized text.

English only is enforced by the script rule, not by the bot (BE-21). The frontend runs the same check before sending
(`/(?!\p{Script=Latin})\p{L}/u`) and shows "English only, please." under the text box; the server's check backs it up.
Foreign languages written in Latin letters (Spanish, French, transliterated Arabic) pass: they can't be told from English
reliably, and the bot has no special handling for them. The bot's own replies go through the same script check.

`Decode` rejects unknown `type`s, unknown or mis-cased fields, wrong value types and trailing data. When a
`chat_message` parses but breaks a text rule, the server answers `message_rejected` with its `clientMsgId`; any other
refusal is `error`.

## Connection (BE-03)

The socket is `GET /ws` on the site's own origin.

| Situation | What the client sees |
|---|---|
| Server full (`MAX_CONCURRENT_USERS`) or restarting | the socket opens, gets `error{server.busy, retryAfterSec}` as its only frame (`seq` 1) and is closed with 1013 (try again later) |
| Too many sockets from one IP (`MAX_CONNS_PER_IP`; IPv6 per /64) | the same, with `error{rate.limited, retryAfterSec}` |
| Overloaded past that (more than max(10% of the cap, 100) refusals in flight) | HTTP 503 with `Retry-After`; the browser only sees a failed connect |
| `Origin` not the site's own host or in `ALLOWED_ORIGINS` | HTTP 403 |
| Binary frame | `error{protocol.invalid}`, socket stays open |
| Frame over 1 KB | socket closed with 1009 |
| More than 6 chat messages in a burst, refilling at 2 per second | `message_rejected{chat.too_fast}` for each extra message |
| Client stops answering pings (sent every 10 s, 5 s to answer) | socket closed; in a round the seat waits out the 15 s resume grace (see Resume) |
| Client reads too slowly (64 queued frames) | socket closed |

Refusals are in-band because a browser can't read the status or headers of a refused upgrade: it would see a 1006
close, the same as a network failure (issue #18). Only the last-resort 503 looks like that.

## Round behaviour (BE-05)

What the server does in a round, beyond the event tables above.

| Situation | What each player sees |
|---|---|
| Paired | `match_found` for both at the same moment, at the later of the two reveal times (plan §3.2); the clock runs 120 s from then, `earliestGuessAt` is 45 s after it |
| A player leaves before `match_found` (closed tab, or a `cancel_search` that crossed the pairing) | the leaver gets nothing; the partner goes back to the head of the queue with its original deadline and sees nothing either |
| `chat_message` | `message_ack` to the sender, `chat_message` to the partner with the same `id` and `at`. The text is relayed and forgotten, never stored |
| The same `clientMsgId` again | the first `message_ack` again; the partner doesn't get it twice |
| Typing | `partner_typing` is normalized: a start shows after 300 ms (shorter blips never show), stays at least 1.2 s, and stops after 5 s without a fresh `start`. A delivered message turns it off first |
| `request_vote` accepted | the requester gets `round_end{early_guess}`; the partner gets `partner_deciding` and keeps its own clock. Its later messages are acked but not delivered (D2) |
| `request_vote` again, or after `round_end` | `error{vote.already_cast}` |
| `submit_guess` before your `round_end` | `error{vote.too_early}` |
| `submit_guess` in the vote window | `reveal_result` at once, without waiting for the partner or the window |
| No vote by `voteEndsAt` | `reveal_result` with `yourGuess` and `correct` null (D12) |
| `leave_session` after 45 s | no reveal for the leaver; a partner still chatting gets `round_end{partner_left}` and its own vote window |
| The socket closes during the round | the seat is held for 15 s (see Resume below). The partner sees the typing indicator stop and nothing else; if no resume comes, it is treated like `leave_session` |
| After `reveal_result` | the round is over for you; `find_session` starts a new one |
| Your partner left (`round_end{partner_left}`) before 45 s | you are in the vote window; a `leave_session` then gets `leave.too_early` and changes nothing, so vote or wait |
| Server shutting down | `find_session` gets `error{server.busy, retryAfterSec}`; a round already running finishes |

An AI round (BE-07) runs through the same room with the bot in the other seat: the bot receives the same events a player
would and acts with the same client events, under the same rules (45 s and 2 messages each before an early vote, 45 s
before leaving), so the player's event stream has the same shape for both partner kinds. Only `reveal_result.partner`
differs. When no bot can be seated the player gets `error{server.ai_capacity, retryAfterSec}`. A `report` (BE-18) is
answered with `report_ack` during the round and for 60 s after the player's own round ended (reveal or skip), once per
round (a repeat is acked again); otherwise, or before `match_found`, with `error{report.window_closed}`. The reported
player is not told.

## Resume (BE-06)

A phone that switches apps loses its socket. The round keeps going and the seat is held for 15 s:

- Every server frame on a connection is numbered (`seq`), including those sent after the socket died. The server keeps
  the last 10 frames of each connection in memory only.
- The client opens a new socket and sends `resume{token, lastSeq}` as its **first** frame: `token` is the `resumeToken`
  from `match_found`, `lastSeq` the highest `seq` it received.
- The server replays the frames with `seq > lastSeq` unchanged (same `seq`, same payload), then sends `timer_sync` and,
  while both seats are chatting, the partner's current `partner_typing` state (`start` or `stop`; a `stop` when nothing
  is shown changes nothing). Later frames continue from the old `seq`. A socket the server still thought was alive is
  closed.
- Anything the client sends right after `resume` on the same socket (retried chat messages, a vote) is handled after
  the resume, in order.
- `timer_sync.endsAt` is always the chat's end, also in the vote window (then it is already past).
- `error{session.expired}` (numbered `lastSeq + 1`, so a client that drops `seq <= lastSeq` still reads it) when the
  token is unknown or the round is over for that seat, when the grace has passed,
  when `lastSeq` is ahead of what was sent, or when more than 10 frames were missed (no partial replay).
- A seat whose vote window ended while away still gets its `reveal_result` on a resume within the grace; the new socket
  is then back in the lobby.
- While a seat is away its partner's typing isn't queued for it, so short drops rarely overflow the ring.
- Every 30 s while chatting, each seat also gets `timer_sync`.

## Client → server

| type | payload | when |
|---|---|---|
| `find_session` | `{ ageConfirmed: true }` | landing or revealed phase. Missing or `false` → `age.not_confirmed` (D7) |
| `cancel_search` | `{}` | while searching. If it crosses a pairing (the server matched you but `match_found` hasn't been sent yet), the server treats it like a closed tab: you are not matched, and your partner goes back to the head of the queue without noticing (plan §3.2). A `match_found` that still arrives after you cancelled may be ignored; closing the socket has the same effect |
| `chat_message` | `{ clientMsgId, text }` | during the round. A retry with the same `clientMsgId` is acked again, never delivered twice |
| `typing` | `{ state: "start" \| "stop" }` | client throttles; the server normalizes before relaying |
| `request_vote` | `{}` | early guess: after `earliestGuessAt` (45 s) **and** 2 accepted messages from each side (D11), else `vote.too_early`. Locks only your chat (D2) |
| `leave_session` | `{}` | skip/leave after 45 s (no message-count gate, D13), else `leave.too_early`. Ends your round with no reveal; partner gets `partner_left` |
| `submit_guess` | `{ guess: "human" \| "ai" }` | once per round, before `voteEndsAt` (`vote.already_cast`) |
| `resume` | `{ token, lastSeq }` | after a dropped connection, within the 15 s grace; replays only `seq > lastSeq`; `session.expired` after grace or if the gap exceeds the replay ring |
| `report` | `{ reason: "harassment" \| "sexual" \| "hate" \| "spam" \| "other" }` | during the round or up to 60 s after the reveal (D6), else `report.window_closed`. No free text |

## Server → client

| type | payload | notes |
|---|---|---|
| `searching` | `{}` | in the queue |
| `match_found` | `{ roundId, serverNow, endsAt, earliestGuessAt, resumeToken }` | round started |
| `chat_message` | `{ id, from: "partner", text, at }` | only partner messages; your own come back as `message_ack` |
| `message_ack` | `{ clientMsgId, id, at }` | your message was delivered |
| `message_rejected` | `{ clientMsgId, code }` | your message was not delivered |
| `partner_typing` | `{ state }` | normalized, the same for humans and bots |
| `timer_sync` | `{ serverNow, endsAt }` | on resume and every 30 s |
| `round_end` | `{ reason: "timeout" \| "early_guess" \| "partner_left", voteEndsAt }` | your chat closed; `early_guess` means **you** asked to vote early (D2); vote window 20 s (D12) |
| `partner_deciding` | `{}` | the partner voted early; you can keep typing into a closed chat or vote. Sent for bots too (D2) |
| `report_ack` | `{}` | report stored (D6) |
| `reveal_result` | `{ partner, yourGuess, correct, stats: { globalAccuracy } }` | `yourGuess` and `correct` are `null` when you didn't vote in time (D12); `globalAccuracy` is `null` before there is data. Never names the model or persona |
| `error` | `{ code, retryAfterSec? }` | `retryAfterSec` comes with `server.busy`, `server.ai_capacity`, `rate.limited` |

Every event has an example in the schema (`examples`); the contract test round-trips each one through Go.

## Error codes

Defined once in Go (`protocol.Err*`) and in the schema's `ErrorCode` enum; the contract test fails if the two lists or
this table drift apart. The frontend copies the text into `src/shared/protocol/messages.ts` (FE-00).

| Code | User-facing text | Sent as |
|---|---|---|
| `server.busy` | Lots of people are playing right now. Try again in a moment. | `error` + `retryAfterSec` |
| `server.ai_capacity` | We're busy right now. Try again in a minute. | `error` + `retryAfterSec` |
| `rate.limited` | You're going a bit fast. Take a short break and try again. | `error` + `retryAfterSec` |
| `protocol.invalid` | Something went wrong. Please refresh the page. | `error`, or `message_rejected` for empty text |
| `session.expired` | Your chat ended while you were away. | `error` |
| `chat.blocked_content` | That message can't be sent. | `message_rejected` |
| `chat.too_fast` | Slow down a little. | `message_rejected` |
| `chat.too_long` | That message is too long. | `message_rejected` |
| `chat.not_english` | English only, please. | `message_rejected` |
| `vote.too_early` | You can guess after 45 seconds and two messages each. | `error` |
| `vote.already_cast` | You've already voted. | `error` |
| `leave.too_early` | You can skip after 45 seconds. | `error` |
| `report.window_closed` | It's too late to report this chat. | `error` |
| `age.not_confirmed` | Please confirm you're 18 or older to play. | `error` |

`server.ai_capacity` deliberately reads like `server.busy`: telling players "no AI available" would tell them their next
partner is human.
It comes when no bot could be seated for a player who wasn't paired with a human (BE-09): every AI room slot is taken
(`retryAfterSec` 15), or the AI budget for this hour or day is spent (`retryAfterSec` is the time until it resets, up
to an hour, or until midnight UTC for the day).

## `GET /api/stats`

Schema `StatsResponse`, Go `protocol.StatsResponse`, cached for 30 s (BE-15).

```json
{
  "updatedAt": 1797184800000,
  "accuracy": { "rate": 0.61, "n": 1240 },
  "accuracyByPartner": { "human": { "rate": 0.66, "n": 610 }, "ai": { "rate": 0.56, "n": 630 } },
  "aiShare": { "rate": 0.5, "n": 1415 },
  "models": [{ "model": "deepseek-v4.1-flash", "promptVersion": "partner.v2", "fooledRate": 0.46, "n": 341 }]
}
```

- A `Rate` is `{ rate: 0..1 | null, n }`; `rate` is `null` when `n` is 0.
- Accuracy counts only rounds with a vote (D12). `aiShare` is the real share of AI partners over all rounds (D1).
- `models` lists only model/prompt pairs with `n ≥ 50` (small cells are noisy and identifying); it is `[]`, never
  `null`, when none qualify. `fooledRate` is the share of AI rounds where the player guessed `human`.

## Changing the contract

- Contract changes are backend work: the schema, the Go types and the contract test change in one backend PR before a
  frontend task relies on them. A frontend agent that needs a change opens an issue labelled `contract`.
- **Additive changes** are safe because the frontend and backend deploy together but open tabs survive a deploy: a new
  server event type (the client ignores types it doesn't know), a new optional server field. Add an example for it.
- **Anything else is breaking**: renaming or removing a field or event, a new required client field, a tighter limit.
  It needs an ADR, and the client must handle `protocol.invalid` from an old tab by asking for a reload.
