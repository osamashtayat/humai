// Package ws is the WebSocket transport (plan §1.2, §3.1, §5.1, §5.2): admission before the upgrade, one read pump
// and one write pump per connection, and a Player that hands decoded events to whoever owns it (the lobby or
// matchmaker while searching, the room during a round). It has no game logic.
//
// Per connection:
//   - the read pump (the HTTP handler goroutine) reads frames with a 1 KB limit, decodes them with protocol.Decode,
//     applies the chat token bucket, and calls the current Owner;
//   - the write pump is the only writer: it drains a bounded send channel and pings every 10 s, giving up when a
//     pong takes more than 5 s, so a silently dropped mobile connection is noticed within ~15 s;
//   - a full send channel means a slow consumer, and the connection is closed rather than blocking its sender.
//
// Closing the socket, from either side, cancels the Player's context and calls Owner.Disconnected once.
package ws
