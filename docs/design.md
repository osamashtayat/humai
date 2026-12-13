# Design — HUMAI visual direction ("Ink & Paper")

Decided in P-01: the owner chose direction **A, Ink & Paper**. It's black and white on warm paper, set in an editorial
serif with a plain sans for the chat. Mockups are on the design canvas "HUMAI chat design directions" (claude.ai artifact
`503cb9b9-f2ac-4bf0-8899-4b1ad1de4a19`, owner-only until shared). The canvas also keeps the directions that weren't taken
(B Teletype, C Transcript) for reference. FE-08 builds to this note. Where the note and the canvas disagree, this note wins.

## 1. The idea

- **You are ink, the partner is paper.** Your messages are solid black blocks. The partner's messages are white blocks
  with a black hairline: blank, because you don't know who they are yet.
- **The reveal answers in black and white.** An AI partner turns the whole screen ink. A human partner turns it pure
  white. Right and wrong use words and a ✓/✕ mark, never green or red.
- **No colour, no decoration.** No gradients, shadows, blur, glow, emoji icons or illustration. Type and the two flat
  colours do all the work. The only shape is the 2 px corner.

## 2. Tokens

One CSS file (`src/shared/ui/tokens.css`) replaces FE-00's neutral tokens.

| Token | Value | Use |
|---|---|---|
| `--paper` | `#F2F0EB` | app background |
| `--ink` | `#111111` | text, own bubble, buttons, rules |
| `--white` | `#FFFFFF` | partner bubble, inputs, "human" reveal |
| `--muted` | `#555555` | secondary text on paper or white (6.5:1 on paper) |
| `--track` | `#D9D6CE` | empty part of the timer bar (decorative only, never text) |
| `--ink-muted` | `#BDBAB2` | secondary text on ink (9.7:1) |
| `--ink-faint` | `#8A877F` | tertiary text on ink (5.3:1); the lowest-contrast text allowed |

Contrast: ink on paper is 16.6:1 and ink on white 18.9:1. Every text pair above passes 4.5:1. No other colours exist.
Focus ring: `2px solid var(--ink)` with a `2px` offset; on ink surfaces use `var(--paper)`.

| Type | Family | Use |
|---|---|---|
| `--font-display` | **Instrument Serif** (400, regular + italic), fallback `Georgia, serif` | wordmark, headlines, vote words, reveal |
| `--font-body` | **Geist** (400/500/600), fallback `system-ui, sans-serif` | messages, UI, numbers (`tabular-nums` for the timer) |

Both are SIL OFL fonts. Self-host them (e.g. `@fontsource/instrument-serif`, `@fontsource/geist-sans`) so no page asks a
font CDN, and subset them to Latin. Italic serif is the accent: use it for one word or phrase at a time ("Human or AI?",
"someone.", "AI").

| Scale | px / line-height |
|---|---|
| display XL (reveal) | 128 / 0.85 |
| display L (vote words) | 88 / 0.9 |
| display M (landing headline) | 64 / 0.95, letter-spacing −1px |
| display S (screen titles) | 44 / 1 |
| wordmark | 28 / 1 |
| body (messages, inputs) | 16 / 1.4 (inputs 16 px so iOS doesn't zoom) |
| UI (buttons) | 15–17, weight 500 |
| small (labels, hints) | 13 |

Shape and space: `--radius: 2px` on everything; `--rule: 1px solid var(--ink)`; spacing scale `4 8 12 16 20 24 32`;
screen gutter `20px` (chat) or `24px` (other screens); bubble padding `9px 13px`, gap `6px`, max-width `78%`; touch
targets at least 44 px (primary buttons 56 px, send 48 × 48).

Motion: phase changes cross-fade in 160 ms. The reveal is an ink or white wipe from the top in 320 ms. The timer bar
shrinks linearly. Typing dots pulse in opacity. All motion is off under `prefers-reduced-motion`: the reveal then
cuts, the dots stay still at 100 / 55 / 25 % opacity, and the bar still shrinks (it carries information).

## 3. Components

- **Wordmark** `HUM/AI`: Instrument Serif 28 px, slash in italic. While searching, the slash blinks (1 s, steps). It's
  the only "loader" in the app, and it doesn't blink under reduced motion.
- **Own bubble**: `--ink` fill, `--paper` text, right-aligned. Pending: 55 % opacity. Rejected: dashed ink border on
  paper, the text kept, and the reason below in 13 px `--muted`.
- **Partner bubble**: `--white` fill, `--rule` border, left-aligned. Consecutive bubbles stack with a 6 px gap and no
  avatars or names.
- **Typing indicator**: a partner bubble holding three 6 × 6 px squares.
- **Timer**: a 3 px bar across the top edge (`--ink` on `--track`) plus `m:ss` in Geist 20/500 `tabular-nums` with the
  word "left". Under 15 s the digits go weight 600. No red, no shake.
- **Composer**: white input with `--rule` border and a 48 × 48 ink send button with an arrow icon (inline stroke SVG,
  `aria-label="Send"`). The byte counter appears in 13 px `--muted` once 80 % of 512 bytes is used.
- **Early-guess button** "I'm ready to guess": outlined (`--rule`, transparent). Until it unlocks (D11) it's 40 % opacity
  with a 13 px hint "Unlocks after 0:45 and two messages each".
- **Primary button**: ink fill, paper text, 56 px. On ink screens it inverts (paper fill, ink text).
- **Secondary action** (skip, report, cancel): underlined text button, 44 px tall. Skip unlocks after 0:45 (D13).
- **Notices** (partner deciding, partner left, reconnecting): a full-width strip under the header, `--white` with
  hairlines top and bottom, 13–15 px text, no icon.

## 4. Screens (the five phases plus errors)

All screens are one column, 390 px wide on phones and at most 480 px centred on desktop, on `--paper` edge to edge.
Canvas frames: landing, chat, vote and reveal.

1. **Landing**: wordmark top left. A large serif headline, "Two minutes. One stranger. *Human or AI?*" Below it the
   disclosure: "Your partner may be a person or an AI. Chats are in English." Then the stats teaser as a two-cell bordered
   strip (accuracy, rounds played; FE-05). At the bottom: the 18+ checkbox, the "Find my session" primary button, and
   Terms and Privacy links.
2. **Searching**: landing layout with the headline replaced by "Looking for *someone.*" The wordmark slash blinks, with
   no progress bar or estimate. A "Cancel" text button sits where the primary button was.
3. **Chat**: timer bar on the top edge; a header with the wordmark and the time left, then a hairline; a sub-line "You
   are talking to *someone.*" with "English chat". Then the message list, and a footer behind a hairline with the
   early-guess button and the composer.
4. **Vote**: the timer bar shows the 20 s vote window. Title "Who was *that?*" Then the screen splits into two full-width
   halves that are the buttons: **Human** (white half, ink serif 88 px) and ***AI*** (ink half, paper italic serif) with
   one-line descriptions. Tapping a half fills it with a ✓ and locks both.
5. **Reveal**: AI means an ink screen and human a white screen. "Your partner was" (15 px) above the answer in 128 px
   serif ("*an AI.*" / "a human."). Under it, an inverted chip with ✓ or ✕: "You guessed human. Fooled." / "You guessed
   AI. Right." Then the global accuracy line, "Play again" (primary), and "Report this chat" (text button, for 60 s, D6).
   With no vote (D12): "You didn't guess", and no ✓/✕.
6. **Error / busy**: the landing layout with a serif title that names the problem ("Too busy right now."), one plain
   sentence, a `retryAfter` countdown in Geist `tabular-nums`, and the primary button. No illustration.

## 5. Out of scope here

A dark theme (the reveal already uses ink; a full dark mode is an FE-08 follow-up only if the owner asks), a logo mark
beyond the wordmark, and social share images.
