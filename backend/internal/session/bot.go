package session

import (
	"context"

	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/internal/ws"
)

// Bot plays one seat of an AI round (BE-07). Run receives exactly the server events a human client in that seat would
// (match_found, chat_message, partner_typing, round_end, partner_deciding, reveal_result, …) and acts only through act,
// with the client events a human sends (chat_message, typing, request_vote, leave_session, submit_guess). The room
// applies the same rules to both seats, so the stream the player sees has the same shape whoever the partner is.
//
// Run must return when ctx ends (the round is over). act may block briefly while the room is busy; it never blocks
// after ctx ends.
type Bot interface {
	Run(ctx context.Context, events <-chan protocol.ServerEvent, act func(protocol.ClientEvent))
}

// BotStats is what analytics records about the AI side of a round (BE-14). Empty fields are stored as NULL.
type BotStats struct {
	ModelID       string // the model that answered most turns, after failover
	FailoverCount int
	PromptVersion string
	PersonaVibe   string
}

// BotReporter is optional on a Bot: the room asks it once, when the player's round ends, while Run may still be
// running, so RoundStats must be safe for concurrent use. A Bot without it is recorded with empty BotStats.
type BotReporter interface {
	RoundStats() BotStats
}

// botEvents bounds what the room may queue for a slow bot. A bot that falls this far behind misses events, which only
// costs it context; it can never stall the room.
const botEvents = 64

// botConn is the Conn of a bot seat: what the room sends goes to the bot's events channel.
type botConn struct {
	id     uint64
	ctx    context.Context // never done: the bot seat ends with the room
	events chan protocol.ServerEvent
}

var _ Conn = (*botConn)(nil)

func newBotConn(id uint64) *botConn {
	return &botConn{id: id, ctx: context.Background(), events: make(chan protocol.ServerEvent, botEvents)}
}

func (b *botConn) ID() uint64               { return b.id }
func (b *botConn) IPHash() uint64           { return 0 }
func (b *botConn) Context() context.Context { return b.ctx }
func (b *botConn) SetOwner(ws.Owner)        {}
func (b *botConn) Close(error)              {}

// A bot seat never drops, so it is never resumed.
func (b *botConn) Sent(uint64) (uint64, []ws.Frame, bool) { return 0, nil, false }
func (b *botConn) Continue(uint64, []ws.Frame) bool       { return false }

func (b *botConn) Send(ev protocol.ServerEvent) bool {
	select {
	case b.events <- ev:
		return true
	default:
		return false
	}
}
