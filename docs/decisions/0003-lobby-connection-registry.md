# ADR-0003: The lobby is a mutex-guarded routing table, not an actor

- **Status:** Accepted (BE-05; approved by Osama on 2026-12-13)
- **Date:** 2026-12-13
- **Inputs:** docs/plan.md §3.1–§3.3, backlog BE-05, the BE-05 architecture review

## Context
Plan §3.1 gives every piece of game state one owning goroutine (the matchmaker, each room). BE-05 also needs a place
that knows, for each connection outside a round, whether it is waiting for a partner or already seated in a room. Three
kinds of goroutine touch that: the ws read pumps (`find_session`, `cancel_search`, a closed socket), the matchmaker
goroutine (`Matched`, which must not block) and the room goroutines (handing a player back after the round).

## Decision
`session.Lobby` keeps two small maps, waiting connections and connection → room, plus a draining flag, behind one
mutex. Nothing slow runs under it: matchmaker calls, sends to a room and socket writes all happen after unlocking.
The maps are a routing table, not game state. Rounds, votes, clocks and messages stay in the room actor, and the queue
stays in the matchmaker actor.

## Rejected
- **A lobby actor with an inbox.** It would add a hop to every lobby event, and `Matched` would have to post to the
  lobby's inbox from the matchmaker goroutine. If that inbox were full, the matchmaker would stall, or would have to
  drop outcomes. The table itself has no invariant beyond "one entry per connection", which a mutex keeps.

## Consequences
- Plan §3.1 lists the lobby next to the actors, as this exception.
- During shutdown the lobby's `StopAdmitting` sets the draining flag. After that no room opens and pairs the matchmaker
  still makes get `server.busy`, so `Wait` drains a fixed set of rooms.
