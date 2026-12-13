// Package matchmaker pairs players (plan §0.2-1, §0.2-2, §3.2; D1). One goroutine (Run) owns the queue, so a
// ticket moves Queued → paired with a human | fallen back to AI | cancelled exactly once, without locks.
//
// What it decides for each ticket:
//   - the target: AI with probability p_ai = clamp((share − f) / (1 − f)), where f is an EWMA of how often a
//     human-target ticket falls back to AI. That keeps the *real* AI share near AI_TARGET_SHARE (D1) instead of
//     drifting to 100% AI when traffic is low;
//   - for a human target: a FIFO slot and a fallback deadline drawn from 5–10 s, so a fixed wait can't reveal an AI;
//   - when the match may be shown (RevealAt): a human-target ticket gets a floor drawn from real pairing waits, and a
//     pair is shown at the later of the two floors (or at once if both have passed), so both see match_found
//     together. An AI-target ticket's reveal is drawn from the waits human pairs actually showed, so AI matches
//     arrive on the same clock as human ones. Both histograms are seeded with 2–5 s until there is data.
//
// The matchmaker never waits for RevealAt itself; the session layer (BE-05) holds match_found until then.
// Same-IP tickets are never paired (two tabs, or friends on one network, would know they had a human).
package matchmaker
