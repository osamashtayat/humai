# AI disclosure (DRAFT)

> **Draft, not legal advice. Needs review before use.** Background and sources are in
> [compliance-memo.md](compliance-memo.md) §3–§4.

## The line

**Landing page**, directly under the headline and above the 18+ box (replaces the current design.md copy
“Your partner may be a person or an AI. Chats are in English.”):

> Your partner may be a person or an AI. An AI partner will act human, and may even say it's human. That's the game.
> Chats are in English.

**Chat screen header**, shown for the whole round, every round (short form):

> May be an AI, even if they say they're not · English chat

**18+ checkbox label** (so consent covers the AI part, not only age):

> I'm 18 or older, and I accept the [Terms](terms.md) and [Privacy Notice](privacy.md), including that my partner
> may be an AI that says it's human.

**Reveal screen**, always, whatever the guess: the result names the partner type (“It was an AI” / “It was a
person”). This already happens (FE-04) and is part of the disclosure: every player learns the truth at the end.

## Why these three places

- The EU AI Act (Art. 50(1), in force since 2 August 2026) wants people told they are dealing with an AI **at the point
  of interaction**, not only in the terms. The Commission guidance says a notice buried in terms or a site-wide banner
  isn't enough. The chat header puts it on the screen where the conversation happens.
- The Anthropic usage policy asks consumer chatbots to disclose AI “at least at the start of each chat session or in
  the product interface”. The landing line plus the header covers both.
- The checkbox makes the AI part of what the player actively agrees to.

> GUESS: “may be an AI” is a disclosure of possibility, not of fact. Whether that satisfies Art. 50(1) for a game
> whose whole point is uncertainty is untested. The argument that it does: the player chose a game that is *about*
> spotting AI, is told before and during every round, and is told the answer at the end. See memo §3.

## Wording rules for FE-07 and FE-03

- Don't soften it to “some partners use AI tools” or hide it behind a link or tooltip.
- Keep it visible on mobile without scrolling on the landing page.
- Don't claim a fixed share (“half your partners are AI”): the real AI share varies (D1) and is shown in the stats.

## What the bot says when asked (decided 2026-12-14)

**Decided by Osama:** the bot **denies being an AI** when asked mid-round (today's `partner.v2`: “lol no”). He relies
on the up-front disclosure: every player is told, before and during every round, that the partner may be an AI that
claims to be human, and the reveal at the end always gives the honest answer. That is why the lines above say “may
even say it's human” rather than only “may be an AI”.

> RISK NOTED (memo §4): Anthropic's usage policy lists “bots that claim to be human”, and the Commission's Art. 50
> guidance says an AI asked if it is a machine must answer honestly. The disclosure is the mitigation; a lawyer's
> view before launch is still recommended.
