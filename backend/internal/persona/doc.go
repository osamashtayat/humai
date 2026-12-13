// Package persona decides who the bot is for one round and cleans what it says (plan §4.3, §4.4).
//
//   - Generator picks a Profile from curated lists: a vibe, age, mood, activity, typing preset, quirk, two
//     interests and an English-speaking city whose local time and weekday are real at the moment of the match.
//     Coherence rules keep it believable (no "on lunch break" at 3am, no "y'all" from Glasgow, no 19-year-old nurse
//     on nights), and a per-player Memory stops the same player meeting the same city, vibe or activity twice in a
//     row. Randomness comes from the caller's *rand.Rand, so tests are deterministic.
//   - Clean turns a model reply into the bubbles the player sees, enforcing the typing preset in code (the voice
//     comes from the prompt; the typing style must not depend on the model) and rejecting replies that would give
//     the bot away: leaked tool syntax, non-Latin letters (the players' English-only rule, BE-21), narrated instructions, assistant vocabulary.
//
// The bot driver (BE-11) consumes the pacing knobs on Profile; nothing here sleeps or calls a model.
package persona
