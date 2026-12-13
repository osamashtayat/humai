package ws

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/osamashtayat/humai/backend/internal/protocol"
)

// Owner receives a player's events. The transport declares it; the lobby, matchmaker and room implement it.
//
// Both methods run on the player's read pump goroutine and must not block: an owner that has its own goroutine
// (an actor) forwards to its inbox. For one owner, HandleEvent is never called after Disconnected.
//
// Hand-over (SetOwner) can race the read pump: an event already being delivered may still reach the old owner, and
// a socket that closes during the hand-over may report Disconnected to either one. So an old owner ignores events
// from a player it has handed on, and a new owner checks p.Context().Done() after taking the player instead of
// relying on Disconnected alone (plan §3.2 ghost matches).
type Owner interface {
	// HandleEvent gets every decoded, rate-limited client event.
	HandleEvent(p *Player, ev protocol.ClientEvent)
	// Disconnected is called once, after the socket closed and the player's context was cancelled.
	Disconnected(p *Player)
}

// ErrSlowConsumer is the cancel cause of a player whose send buffer filled up.
var ErrSlowConsumer = errors.New("ws: slow consumer")

// ErrClosed is the cancel cause of a player whose socket closed or failed.
var ErrClosed = errors.New("ws: connection closed")

// ErrReplaced is the cancel cause of a player whose round moved to a newer connection (resume, BE-06).
var ErrReplaced = errors.New("ws: replaced by a resumed connection")

// ReplayFrames is how many of its last frames a player keeps for a resume (plan §3.4). RAM only.
const ReplayFrames = 10

// Frame is one encoded server event and its seq.
type Frame struct {
	Seq  uint64
	Data []byte
}

// ErrShuttingDown is the cancel cause of players still connected when the server closes them (Handler.Close).
var ErrShuttingDown = errors.New("ws: server shutting down")

// Player is one connected client. Its methods are safe for concurrent use.
type Player struct {
	id     uint64
	ipHash uint64
	ctx    context.Context
	cancel context.CancelCauseFunc
	log    *slog.Logger

	owner atomic.Pointer[ownerRef]

	mu     sync.Mutex // orders seq with the enqueue, so frames leave in seq order
	seq    uint64
	base   uint64              // the seq this connection's stream was continued from; the ring holds nothing at or below it
	recent [ReplayFrames]Frame // ring of the last frames, by seq % ReplayFrames
	send   chan []byte
}

type ownerRef struct{ Owner }

func newPlayer(parent context.Context, id, ipHash uint64, buffer int, owner Owner, log *slog.Logger) *Player {
	ctx, cancel := context.WithCancelCause(parent)
	p := &Player{id: id, ipHash: ipHash, ctx: ctx, cancel: cancel, log: log, send: make(chan []byte, buffer)}
	p.SetOwner(owner)
	return p
}

// ID is unique for the life of the process.
func (p *Player) ID() uint64 { return p.id }

// IPHash is the salted hash of the client address (ratelimit.IPHasher); the address itself is not kept.
func (p *Player) IPHash() uint64 { return p.ipHash }

// Context is cancelled when the connection ends; context.Cause says why (ErrClosed, ErrSlowConsumer, …).
func (p *Player) Context() context.Context { return p.ctx }

// SetOwner hands the player's future events to o (the matchmaker passes it to a room, the room back to the lobby).
func (p *Player) SetOwner(o Owner) { p.owner.Store(&ownerRef{o}) }

func (p *Player) currentOwner() Owner { return p.owner.Load().Owner }

// Send queues ev with the next seq and reports whether it was queued. It never blocks: if the send buffer is full
// the client isn't reading, and the connection is closed (slow consumer, plan §3.1).
//
// After the connection has ended, Send still numbers and keeps the frame (and reports false): a seat waiting out its
// resume grace collects what happened meanwhile, and Continue replays it on the new connection.
func (p *Player) Send(ev protocol.ServerEvent) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	frame, err := protocol.Encode(p.seq+1, ev)
	if err != nil {
		p.log.Error("encode server event", "type", ev.EventType(), "err", err)
		return false
	}
	return p.push(Frame{Seq: p.seq + 1, Data: frame})
}

// push records f (whose seq is p.seq+1) and queues it if the connection is open. The caller holds p.mu.
func (p *Player) push(f Frame) bool {
	p.seq = f.Seq
	p.recent[f.Seq%ReplayFrames] = f
	if p.ctx.Err() != nil {
		return false
	}
	select {
	case p.send <- f.Data:
		return true
	default:
		p.cancel(ErrSlowConsumer)
		return false
	}
}

// Sent returns the seq of the last frame and the frames with seq > after that are still kept, oldest first. ok is
// false when after is ahead of the last seq or older than the oldest kept frame (a gap no replay can fill).
func (p *Player) Sent(after uint64) (last uint64, frames []Frame, ok bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if after > p.seq || p.seq-after > ReplayFrames || after < p.base {
		return p.seq, nil, false
	}
	for s := after + 1; s <= p.seq; s++ {
		frames = append(frames, p.recent[s%ReplayFrames])
	}
	return p.seq, frames, true
}

// Continue makes this connection carry on another one's stream: the next seq follows after, and frames (from Sent,
// numbered after+1, after+2, …) are sent again as they were. It reports false if a frame is out of order or the
// connection ended (or overflowed) while replaying. Resume must be the first thing on a new connection; frames this
// one already sent keep their own numbers.
func (p *Player) Continue(after uint64, frames []Frame) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.seq, p.base = after, after
	for _, f := range frames {
		if f.Seq != p.seq+1 || !p.push(f) {
			return false
		}
	}
	return p.ctx.Err() == nil
}

// Close ends the connection with cause.
func (p *Player) Close(cause error) { p.cancel(cause) }
