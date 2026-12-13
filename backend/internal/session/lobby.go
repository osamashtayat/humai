package session

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/osamashtayat/humai/backend/internal/analytics"
	"github.com/osamashtayat/humai/backend/internal/matchmaker"
	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/internal/ws"
)

// Round timing (plan §3.3, D11, D12).
const (
	DefaultRoundLength   = 120 * time.Second
	DefaultEarliestGuess = 45 * time.Second
	DefaultVoteWindow    = 20 * time.Second
	DefaultRetryAfter    = 15 * time.Second
	DefaultResumeGrace   = 15 * time.Second // a dropped seat is held this long for a resume (BE-06)
	DefaultTimerSync     = 30 * time.Second // timer_sync interval while chatting
)

// Conn is the connection a seat talks to; *ws.Player implements it. Its methods are safe for concurrent use.
type Conn interface {
	ID() uint64
	IPHash() uint64
	Context() context.Context
	Send(protocol.ServerEvent) bool
	SetOwner(ws.Owner)
	Close(cause error)
	// Sent and Continue carry a seat's event stream over to a resumed connection (BE-06); see ws.Player.
	Sent(after uint64) (last uint64, frames []ws.Frame, ok bool)
	Continue(after uint64, frames []ws.Frame) bool
}

// Queue is the part of the matchmaker the lobby uses.
type Queue interface {
	Enqueue(ctx context.Context, t matchmaker.Ticket) error
	Cancel(ctx context.Context, id uint64) error
	Requeue(ctx context.Context, t matchmaker.Ticket, queuedAt, deadline time.Time) error
}

// Moderator checks a message before it is relayed, from either seat (BE-16: moderation.Filter). Nil lets everything
// through, for tests. A seat repeating one message more than twice in a row is refused by the room itself.
type Moderator interface {
	Allow(text string) bool
}

type allowAll struct{}

func (allowAll) Allow(string) bool { return true }

// Recorder takes one anonymous outcome per human seat when that seat's round ends (BE-14). It must not block: the
// analytics writer drops rather than waits.
type Recorder interface {
	Record(analytics.Outcome)
}

type discard struct{}

func (discard) Record(analytics.Outcome) {}

// Options configures a Lobby. Zero values take the defaults.
type Options struct {
	Moderator Moderator
	Outcomes  Recorder // nil: outcomes are not recorded
	// GlobalAccuracy fills reveal_result's stats (BE-15). It must not block: it runs on the room goroutine. Nil: null.
	GlobalAccuracy func() *float64
	Logger         *slog.Logger
	RoundLength    time.Duration
	EarliestGuess  time.Duration
	VoteWindow     time.Duration
	RetryAfter     time.Duration // on server.busy and server.ai_capacity
	ResumeGrace    time.Duration
	TimerSync      time.Duration
	// NewBot builds the bot for one AI round from a per-round seed (BE-07: the fake bot; BE-11: the LLM driver).
	// Nil means AI outcomes are refused with server.ai_capacity. It runs on the matchmaker goroutine under the lobby's
	// lock, so it must be cheap: no I/O, no waiting (BE-11 starts its work in Run).
	NewBot func(seed uint64) Bot
}

// Lobby owns every connection that is not in a round, turns find_session into matchmaker tickets and starts a Room
// for every human pair. It is the matchmaker's Sink and the ws Handler's first Owner.
type Lobby struct {
	opts  Options
	queue Queue

	ctx  context.Context // rooms run under it; Stop cancels it
	stop context.CancelFunc
	wg   sync.WaitGroup

	mu       sync.Mutex // a routing table, not game state (ADR-0003); nothing slow happens under it
	waiting  map[uint64]Conn
	inRoom   map[uint64]*Room
	tokens   map[string]*Room // resume tokens of running rounds (BE-06)
	draining bool             // shutdown: no new rooms, so the drain waits for a fixed set

	roomsOpen atomic.Int64
	botIDs    atomic.Uint64 // bot seat ids count down from the top, far from ws player ids
}

var (
	_ ws.Owner        = (*Lobby)(nil)
	_ matchmaker.Sink = (*Lobby)(nil)
)

// NewLobby returns a lobby. Call UseQueue before the first connection arrives: the matchmaker needs the lobby as its
// Sink, so the two are built one after the other.
func NewLobby(o Options) *Lobby {
	if o.Moderator == nil {
		o.Moderator = allowAll{}
	}
	if o.Outcomes == nil {
		o.Outcomes = discard{}
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.RoundLength <= 0 {
		o.RoundLength = DefaultRoundLength
	}
	if o.EarliestGuess <= 0 {
		o.EarliestGuess = DefaultEarliestGuess
	}
	if o.VoteWindow <= 0 {
		o.VoteWindow = DefaultVoteWindow
	}
	if o.RetryAfter <= 0 {
		o.RetryAfter = DefaultRetryAfter
	}
	if o.ResumeGrace <= 0 {
		o.ResumeGrace = DefaultResumeGrace
	}
	if o.TimerSync <= 0 {
		o.TimerSync = DefaultTimerSync
	}
	ctx, stop := context.WithCancel(context.Background())
	return &Lobby{opts: o, ctx: ctx, stop: stop, waiting: map[uint64]Conn{}, inRoom: map[uint64]*Room{},
		tokens: map[string]*Room{}}
}

// UseQueue sets the matchmaker. It must be called once, before any event arrives.
func (l *Lobby) UseQueue(q Queue) { l.queue = q }

// RoomsOpen is the number of running rooms, for /metrics.
func (l *Lobby) RoomsOpen() int64 { return l.roomsOpen.Load() }

// StopAdmitting is the shutdown hook: from now on find_session gets server.busy and no new room opens (a pair the
// matchmaker still makes is refused the same way), so Wait has a fixed set of rooms to wait for.
func (l *Lobby) StopAdmitting(context.Context) error {
	l.mu.Lock()
	l.draining = true
	l.mu.Unlock()
	return nil
}

// Wait blocks until every running room has finished or ctx ends (shutdown drain, plan §3.5).
func (l *Lobby) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() { l.wg.Wait(); close(done) }()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Stop cancels the rooms still running after the drain and waits for them to return.
func (l *Lobby) Stop(ctx context.Context) error {
	l.stop()
	return l.Wait(ctx)
}

// HandleEvent implements ws.Owner.
func (l *Lobby) HandleEvent(p *ws.Player, ev protocol.ClientEvent) { l.handle(p, ev) }

// Disconnected implements ws.Owner.
func (l *Lobby) Disconnected(p *ws.Player) { l.gone(p) }

func (l *Lobby) handle(c Conn, ev protocol.ClientEvent) {
	l.mu.Lock()
	if r := l.inRoom[c.ID()]; r != nil {
		l.mu.Unlock()
		r.post(roomMsg{from: c.ID(), ev: ev}) // an event that crossed the hand-over to the room
		return
	}
	_, queued := l.waiting[c.ID()]
	switch ev.(type) {
	case protocol.FindSession:
		if queued {
			l.mu.Unlock()
			return
		}
		if l.draining {
			l.mu.Unlock()
			c.Send(l.busy())
			return
		}
		l.waiting[c.ID()] = c
		l.mu.Unlock()
		c.Send(protocol.Searching{})
		if err := l.queue.Enqueue(c.Context(), matchmaker.Ticket{ID: c.ID(), IPHash: c.IPHash()}); err != nil {
			l.mu.Lock()
			delete(l.waiting, c.ID())
			l.mu.Unlock()
			if !errors.Is(err, context.Canceled) {
				c.Send(l.busy())
			}
		}
	case protocol.CancelSearch:
		delete(l.waiting, c.ID())
		l.mu.Unlock()
		if queued {
			l.cancel(c.ID())
		}
	case protocol.Resume:
		res := ev.(protocol.Resume)
		r := l.tokens[res.Token]
		if queued || r == nil {
			l.mu.Unlock()
			c.Continue(res.LastSeq, nil) // numbered after lastSeq, so the client reads it
			c.Send(protocol.ErrorEvent{Code: protocol.ErrSessionExpired})
			return
		}
		// The connection is routed to the room from now on, so what the client sends right after resume (retried
		// chat messages, a vote) follows it there in order. The room gives it back to the lobby if it refuses.
		l.inRoom[c.ID()] = r
		l.mu.Unlock()
		if !r.tryPost(roomMsg{from: c.ID(), ev: ev, conn: c}) {
			l.release(c)
			c.Continue(res.LastSeq, nil)
			c.Send(protocol.ErrorEvent{Code: protocol.ErrSessionExpired})
		}
	default:
		l.mu.Unlock() // round events outside a round: nothing to do
	}
}

func (l *Lobby) gone(c Conn) {
	l.mu.Lock()
	if r := l.inRoom[c.ID()]; r != nil {
		l.mu.Unlock()
		r.post(roomMsg{from: c.ID()})
		return
	}
	_, queued := l.waiting[c.ID()]
	delete(l.waiting, c.ID())
	l.mu.Unlock()
	if queued {
		l.cancel(c.ID())
	}
}

func (l *Lobby) cancel(id uint64) {
	if err := l.queue.Cancel(l.ctx, id); err != nil {
		l.opts.Logger.Warn("cancel ticket", "err", err)
	}
}

// Matched implements matchmaker.Sink. It runs on the matchmaker goroutine, so it only moves connections between
// maps and starts a goroutine.
func (l *Lobby) Matched(o matchmaker.Outcome) {
	l.mu.Lock()
	a := l.take(o.A.ID)
	var b Conn
	var bot Bot
	if o.Partner == matchmaker.TargetAI {
		if a == nil { // left before the outcome: nothing to start
			l.mu.Unlock()
			return
		}
		if l.draining {
			l.mu.Unlock()
			a.Send(l.busy())
			return
		}
		if l.opts.NewBot == nil {
			l.mu.Unlock()
			// No bot available: worded like server.busy, so it never says "your partner would have been an AI".
			a.Send(protocol.ErrorEvent{Code: protocol.ErrServerAICapacity, RetryAfterSec: l.retryAfter()})
			return
		}
		id := ^l.botIDs.Add(1) + 1 // 2^64-1, 2^64-2, …
		bot = l.opts.NewBot(id ^ a.ID())
		b = newBotConn(id)
	} else {
		b = l.take(o.B.ID)
	}
	if l.draining {
		l.mu.Unlock()
		for _, c := range []Conn{a, b} {
			if c != nil {
				c.Send(l.busy())
			}
		}
		return
	}
	r := newRoom(l, o, a, b, bot)
	for _, c := range []Conn{a, b} {
		if _, isBot := c.(*botConn); c != nil && !isBot {
			l.inRoom[c.ID()] = r
			c.SetOwner(r)
		}
	}
	l.wg.Add(1) // under mu, and never after StopAdmitting, so it can't race Wait
	l.mu.Unlock()
	l.roomsOpen.Add(1)
	go func() {
		defer l.wg.Done()
		defer l.roomsOpen.Add(-1)
		r.run(l.ctx)
	}()
}

// addTokens registers a started round's resume tokens; forget drops them when the round ends.
func (l *Lobby) addTokens(r *Room, tokens ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, t := range tokens {
		l.tokens[t] = r
	}
}

func (l *Lobby) forget(tokens ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, t := range tokens {
		delete(l.tokens, t)
	}
}

// moved records that a resumed seat's round now talks to c instead of old.
func (l *Lobby) moved(r *Room, old, c Conn) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.inRoom, old.ID())
	l.inRoom[c.ID()] = r
}

// take removes a waiting connection; nil if it left before its ticket was paired. The caller holds l.mu.
func (l *Lobby) take(id uint64) Conn {
	c := l.waiting[id]
	delete(l.waiting, id)
	return c
}

// release gives a connection back to the lobby after its round (or its part in one) is over.
func (l *Lobby) release(c Conn) {
	if c == nil {
		return
	}
	l.mu.Lock()
	delete(l.inRoom, c.ID())
	l.mu.Unlock()
	c.SetOwner(l)
}

// requeue puts the survivor of a ghost match back at the head of the queue (plan §3.2). It stays the room's until
// the Requeue is posted, so a Cancel for a socket that closes meanwhile can't overtake the Requeue.
func (l *Lobby) requeue(ctx context.Context, c Conn, t matchmaker.Ticket, queuedAt, deadline time.Time) {
	l.mu.Lock()
	l.waiting[c.ID()] = c // before Requeue: the next outcome for this ticket must find it
	l.mu.Unlock()
	err := l.queue.Requeue(ctx, t, queuedAt, deadline)
	l.mu.Lock()
	delete(l.inRoom, c.ID())
	if err != nil {
		delete(l.waiting, c.ID())
	}
	l.mu.Unlock()
	c.SetOwner(l)
	switch {
	case err != nil:
		c.Send(l.busy())
	case c.Context().Err() != nil: // closed while it was being requeued; its Disconnected may have gone to the room
		l.gone(c)
	}
}

func (l *Lobby) busy() protocol.ErrorEvent {
	return protocol.ErrorEvent{Code: protocol.ErrServerBusy, RetryAfterSec: l.retryAfter()}
}

func (l *Lobby) retryAfter() int { return int(l.opts.RetryAfter / time.Second) }
