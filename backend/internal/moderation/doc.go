// Package moderation is the text filter every chat message passes before it is relayed, the bot's bubbles included
// (BE-16; plan §0.3, spec §9).
//
// Filter.Allow normalizes the text (NFKC, case, accents, lookalike letters, leetspeak, spacing between letters,
// repeated letters) and blocks slurs and abuse from the embedded word list, links, e-mail addresses, phone numbers,
// social handles and in-message spam. A blocked message becomes message_rejected with chat.blocked_content. The text
// is never logged or stored: the filter only counts which rule fired.
package moderation
