package main

import (
	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/internal/ws"
)

// lobby is the first owner of every connection until the matchmaker (BE-04) takes its place. It answers
// find_session with searching, so the frontend can be pointed at a real server, and ignores everything else.
type lobby struct{}

func (lobby) HandleEvent(p *ws.Player, ev protocol.ClientEvent) {
	if _, ok := ev.(protocol.FindSession); ok {
		p.Send(protocol.Searching{})
	}
}

func (lobby) Disconnected(*ws.Player) {}
