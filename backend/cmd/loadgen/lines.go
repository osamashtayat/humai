package main

import "math/rand/v2"

// pickLine returns a short chat line. The lines are plain English with no digits, links or repeated words, so the
// server's filters (BE-16 moderation, BE-21 English only) let them through; a rejection in a run is a finding.
func pickLine(rng *rand.Rand) string {
	lines := [...]string{
		"hey", "hi there", "hello whats up", "yo", "how is your day going", "not bad you",
		"honestly pretty tired", "lol same", "where are you from", "somewhere cold right now",
		"do you think im a bot", "you type kind of fast", "thats what a bot would say", "haha fair",
		"what did you eat today", "just coffee so far", "what music are you into", "mostly old rock stuff",
		"ok ask me something only a human would know", "what does rain smell like", "wet dirt i guess",
		"that was a weird answer", "you seem pretty human to me", "idk you are kind of suspicious",
		"why would i lie about that", "do you have any pets", "a lazy cat", "i want a dog someday",
		"what time is it for you", "late evening", "i should be sleeping honestly", "this game is fun",
		"have you played before", "first time actually", "im going to guess human", "nice try",
		"tell me a joke", "i forgot every joke i know", "that is the most human thing so far", "ok fair enough",
	}
	return lines[rng.IntN(len(lines))]
}
