// Package session runs rounds (BE-05; plan §3.3, D2, D11, D12, D13).
//
// The Lobby owns every connection that is not in a round: it answers find_session by queueing a matchmaker ticket,
// and it receives the matchmaker's outcomes (it is the matchmaker's Sink). For a human pair it starts a Room, one
// goroutine that owns both seats, the clock, the message counts, the votes and the phase. When a seat's round is
// over (revealed, skipped or gone) the room hands that connection back to the Lobby.
//
// Player text passes through a room and is never stored or logged: the room counts messages and remembers
// clientMsgIds (to ack a retry without relaying it twice), nothing else. When a human seat's round ends, the room hands
// Options.Outcomes one anonymous analytics.Outcome (counts, kinds and times; BE-14).
package session
