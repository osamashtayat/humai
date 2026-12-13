package session

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"go.uber.org/goleak"

	"github.com/osamashtayat/humai/backend/internal/matchmaker"
	"github.com/osamashtayat/humai/backend/internal/protocol"
	"github.com/osamashtayat/humai/backend/internal/ws"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

type conn struct {
	id     uint64
	ctx    context.Context
	cancel context.CancelFunc
	owner  atomic.Value // ownerBox

	mu        sync.Mutex
	evs       []protocol.ServerEvent // delivered and not taken yet
	seq       uint64
	delivered uint64                 // seq of the last event the client got: what it would send as lastSeq
	sent      []protocol.ServerEvent // every event numbered on this conn, by seq-1 (a resumed conn starts with nils)
	token     string                 // resume token from match_found (start)
}

type ownerBox struct{ ws.Owner }

func newConn(id uint64, l *Lobby) *conn {
	c := &conn{id: id}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.SetOwner(l)
	return c
}

func (c *conn) ID() uint64               { return c.id }
func (c *conn) IPHash() uint64           { return c.id }
func (c *conn) Context() context.Context { return c.ctx }
func (c *conn) SetOwner(o ws.Owner)      { c.owner.Store(ownerBox{o}) }
func (c *conn) Close(error)              { c.cancel() }

// Send numbers every event, as ws.Player does, and delivers it only while the conn is open.
func (c *conn) Send(ev protocol.ServerEvent) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seq++
	c.sent = append(c.sent, ev)
	if c.ctx.Err() != nil {
		return false
	}
	c.evs = append(c.evs, ev)
	c.delivered = c.seq
	return true
}

func (c *conn) Sent(after uint64) (uint64, []ws.Frame, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if after > c.seq || c.seq-after > ws.ReplayFrames {
		return c.seq, nil, false
	}
	var out []ws.Frame
	for s := after + 1; s <= c.seq; s++ {
		data, err := protocol.Encode(s, c.sent[s-1])
		if err != nil {
			panic(err)
		}
		out = append(out, ws.Frame{Seq: s, Data: data})
	}
	return c.seq, out, true
}

func (c *conn) Continue(after uint64, frames []ws.Frame) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent[:0:0], make([]protocol.ServerEvent, after)...)
	c.seq = after
	for _, f := range frames {
		seq, ev, err := protocol.DecodeServer(f.Data)
		if err != nil || seq != c.seq+1 || f.Seq != seq {
			return false
		}
		c.seq++
		c.sent = append(c.sent, ev)
		c.evs = append(c.evs, ev)
		c.delivered = c.seq
	}
	return c.ctx.Err() == nil
}

// do delivers a client event the way the read pump does: to whoever owns the connection now.
func (c *conn) do(ev protocol.ClientEvent) {
	switch o := c.owner.Load().(ownerBox).Owner.(type) {
	case *Lobby:
		o.handle(c, ev)
	case *Room:
		o.post(roomMsg{from: c.id, ev: ev})
	}
}

// take returns and clears the events received so far.
func (c *conn) take() []protocol.ServerEvent {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.evs
	c.evs = nil
	return out
}

func types(evs []protocol.ServerEvent) []string {
	var out []string
	for _, e := range evs {
		out = append(out, e.EventType())
	}
	return out
}

func only[T protocol.ServerEvent](t *testing.T, evs []protocol.ServerEvent) T {
	t.Helper()
	if len(evs) != 1 {
		t.Fatalf("events %v, want one %T", types(evs), *new(T))
	}
	e, ok := evs[0].(T)
	if !ok {
		t.Fatalf("event %T, want %T", evs[0], *new(T))
	}
	return e
}

type queue struct {
	mu        sync.Mutex
	enqueued  []matchmaker.Ticket
	cancelled []uint64
	requeued  []matchmaker.Ticket
	deadlines []time.Time
	err       error
}

func (q *queue) Enqueue(_ context.Context, t matchmaker.Ticket) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.err != nil {
		return q.err
	}
	q.enqueued = append(q.enqueued, t)
	return nil
}
func (q *queue) Cancel(_ context.Context, id uint64) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.cancelled = append(q.cancelled, id)
	return nil
}
func (q *queue) Requeue(_ context.Context, t matchmaker.Ticket, _, deadline time.Time) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.requeued = append(q.requeued, t)
	q.deadlines = append(q.deadlines, deadline)
	return nil
}

// pair starts two players, has them search and be paired with match_found due in 2 s.
func pair(t *testing.T) (*Lobby, *queue, *conn, *conn) {
	t.Helper()
	l := newTestLobby(Options{})
	q := &queue{}
	l.UseQueue(q)
	a, b := newConn(1, l), newConn(2, l)
	a.do(protocol.FindSession{AgeConfirmed: true})
	b.do(protocol.FindSession{AgeConfirmed: true})
	only[protocol.Searching](t, a.take())
	only[protocol.Searching](t, b.take())
	now := time.Now()
	l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetHuman, Intended: matchmaker.TargetHuman,
		A: matchmaker.Ticket{ID: 1, IPHash: 1}, B: matchmaker.Ticket{ID: 2, IPHash: 2},
		RevealAt: now.Add(2 * time.Second), QueuedAtA: now, QueuedAtB: now,
		DeadlineA: now.Add(8 * time.Second), DeadlineB: now.Add(9 * time.Second)})
	t.Cleanup(func() { a.cancel(); b.cancel() })
	return l, q, a, b
}

func start(t *testing.T) (*Lobby, *queue, *conn, *conn) {
	t.Helper()
	l, q, a, b := pair(t)
	time.Sleep(2 * time.Second)
	synctest.Wait()
	ma := only[protocol.MatchFound](t, a.take())
	mb := only[protocol.MatchFound](t, b.take())
	if ma.RoundID != mb.RoundID || ma.EndsAt-ma.ServerNow != 120_000 || ma.EarliestGuessAt-ma.ServerNow != 45_000 {
		t.Fatalf("match_found %+v / %+v", ma, mb)
	}
	if ma.ResumeToken == mb.ResumeToken || len(ma.ResumeToken) < protocol.MinTokenLen {
		t.Fatal("resume tokens must be per seat and long enough")
	}
	a.token, b.token = ma.ResumeToken, mb.ResumeToken
	return l, q, a, b
}

func say(t *testing.T, from, to *conn, id, text string) {
	t.Helper()
	from.do(protocol.ChatMessage{ClientMsgID: id, Text: text})
	synctest.Wait()
	ack := only[protocol.MessageAck](t, from.take())
	if ack.ClientMsgID != id {
		t.Fatalf("ack %+v", ack)
	}
	msg := only[protocol.PartnerChatMessage](t, to.take())
	if msg.Text != text || msg.ID != ack.ID || msg.At != ack.At {
		t.Fatalf("relayed %+v, ack %+v", msg, ack)
	}
}

func finish(t *testing.T, l *Lobby) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), ReportWindow+time.Minute) // rooms outlive the round by the report window
	defer cancel()
	if err := l.Wait(ctx); err != nil {
		t.Fatal("room still running")
	}
	if l.RoomsOpen() != 0 {
		t.Fatal("rooms open after the round")
	}
}

func TestFullRoundTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		say(t, a, b, "c1", "hi")
		say(t, b, a, "c1", "hey") // clientMsgIds are per seat

		// A retry is acked again with the same id and never relayed twice.
		a.do(protocol.ChatMessage{ClientMsgID: "c1", Text: "hi"})
		synctest.Wait()
		if ack := only[protocol.MessageAck](t, a.take()); ack.ID != "m1" {
			t.Fatalf("retry ack %+v", ack)
		}
		if evs := b.take(); len(evs) != 0 {
			t.Fatalf("retry relayed: %v", types(evs))
		}

		time.Sleep(120 * time.Second) // the clock ends 120 s after match_found
		synctest.Wait()
		ea := only[protocol.RoundEnd](t, a.take())
		eb := only[protocol.RoundEnd](t, b.take())
		if ea.Reason != protocol.RoundEndTimeout || eb.Reason != protocol.RoundEndTimeout || ea.VoteEndsAt != eb.VoteEndsAt {
			t.Fatalf("round_end %+v %+v", ea, eb)
		}

		a.do(protocol.SubmitGuess{Guess: protocol.GuessHuman})
		synctest.Wait()
		ra := only[protocol.RevealResult](t, a.take())
		if ra.Partner != protocol.PartnerHuman || ra.YourGuess == nil || *ra.YourGuess != protocol.GuessHuman ||
			ra.Correct == nil || !*ra.Correct || ra.Stats.GlobalAccuracy != nil {
			t.Fatalf("reveal %+v", ra)
		}
		a.do(protocol.SubmitGuess{Guess: protocol.GuessAI}) // after the reveal a goes back to the lobby: ignored
		synctest.Wait()
		if evs := a.take(); len(evs) != 0 {
			t.Fatalf("second guess answered with %v", types(evs))
		}

		time.Sleep(20 * time.Second) // b never votes: reveal with no guess (D12)
		synctest.Wait()
		rb := only[protocol.RevealResult](t, b.take())
		if rb.YourGuess != nil || rb.Correct != nil {
			t.Fatalf("no-vote reveal %+v", rb)
		}
		finish(t, l)

		// Both are back in the lobby and can play again.
		a.do(protocol.FindSession{AgeConfirmed: true})
		only[protocol.Searching](t, a.take())
	})
}

func TestEarlyVoteLocksOnlyThatSeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		a.do(protocol.RequestVote{})
		synctest.Wait()
		if e := only[protocol.ErrorEvent](t, a.take()); e.Code != protocol.ErrVoteTooEarly {
			t.Fatalf("before 45 s: %+v", e)
		}
		time.Sleep(46 * time.Second)
		say(t, a, b, "a1", "one")
		say(t, a, b, "a2", "two")
		say(t, b, a, "b1", "one")
		a.do(protocol.RequestVote{})
		synctest.Wait()
		if e := only[protocol.ErrorEvent](t, a.take()); e.Code != protocol.ErrVoteTooEarly {
			t.Fatalf("partner has 1 message: %+v", e)
		}
		say(t, b, a, "b2", "two")

		a.do(protocol.RequestVote{})
		synctest.Wait()
		if e := only[protocol.RoundEnd](t, a.take()); e.Reason != protocol.RoundEndEarlyGuess {
			t.Fatalf("round_end %+v", e)
		}
		only[protocol.PartnerDeciding](t, b.take())

		// b keeps typing into a closed chat: acked, never delivered (D2).
		b.do(protocol.ChatMessage{ClientMsgID: "b3", Text: "hello?"})
		synctest.Wait()
		only[protocol.MessageAck](t, b.take())
		if evs := a.take(); len(evs) != 0 {
			t.Fatalf("a got %v after locking its chat", types(evs))
		}
		a.do(protocol.RequestVote{})
		synctest.Wait()
		if e := only[protocol.ErrorEvent](t, a.take()); e.Code != protocol.ErrVoteAlreadyCast {
			t.Fatalf("second request_vote: %+v", e)
		}

		// b can vote early too, without waiting for a.
		b.do(protocol.RequestVote{})
		synctest.Wait()
		only[protocol.RoundEnd](t, b.take())
		b.do(protocol.SubmitGuess{Guess: protocol.GuessAI})
		synctest.Wait()
		if r := only[protocol.RevealResult](t, b.take()); r.Correct == nil || *r.Correct {
			t.Fatalf("b's reveal %+v", r)
		}
		a.do(protocol.SubmitGuess{Guess: protocol.GuessHuman})
		synctest.Wait()
		only[protocol.RevealResult](t, a.take())
		finish(t, l)
	})
}

func TestSkip(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		a.do(protocol.LeaveSession{})
		synctest.Wait()
		if e := only[protocol.ErrorEvent](t, a.take()); e.Code != protocol.ErrLeaveTooEarly {
			t.Fatalf("before 45 s: %+v", e)
		}
		b.do(protocol.Typing{State: protocol.TypingStart})
		time.Sleep(46 * time.Second) // no messages needed to skip (D13)
		synctest.Wait()
		a.take() // b's typing indicator
		a.do(protocol.LeaveSession{})
		synctest.Wait()
		if evs := a.take(); len(evs) != 0 {
			t.Fatalf("skipper got %v; want no reveal", types(evs))
		}
		if e := only[protocol.RoundEnd](t, b.take()); e.Reason != protocol.RoundEndPartnerLeft {
			t.Fatalf("partner got %+v", e)
		}
		b.do(protocol.SubmitGuess{Guess: protocol.GuessHuman})
		synctest.Wait()
		only[protocol.RevealResult](t, b.take())
		finish(t, l)
	})
}

func TestDisconnectEndsRoundForPartner(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		time.Sleep(10 * time.Second) // no 45 s gate for a closed socket
		a.cancel()
		synctest.Wait()
		time.Sleep(DefaultResumeGrace - time.Millisecond) // held for a resume (BE-06): the partner sees nothing yet
		synctest.Wait()
		if evs := b.take(); len(evs) != 0 {
			t.Fatalf("partner saw %v during the grace", types(evs))
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if e := only[protocol.RoundEnd](t, b.take()); e.Reason != protocol.RoundEndPartnerLeft {
			t.Fatalf("partner got %+v", e)
		}
		time.Sleep(20 * time.Second)
		synctest.Wait()
		only[protocol.RevealResult](t, b.take())
		finish(t, l)
	})
}

// A seat gone before match_found: the survivor goes back to the head of the queue with its deadline and never sees
// match_found (plan §3.2). A cancel_search that crosses the pairing takes the same path (issue #12).
func TestGhostMatchRequeuesSurvivor(t *testing.T) {
	for name, leave := range map[string]func(*conn){
		"closed tab":    func(c *conn) { c.cancel() },
		"cancel_search": func(c *conn) { c.do(protocol.CancelSearch{}) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				l, q, a, b := pair(t)
				leave(a)
				synctest.Wait()
				time.Sleep(5 * time.Second)
				synctest.Wait()
				if evs := b.take(); len(evs) != 0 {
					t.Fatalf("survivor saw %v", types(evs))
				}
				if evs := a.take(); len(evs) != 0 {
					t.Fatalf("leaver saw %v", types(evs))
				}
				q.mu.Lock()
				if len(q.requeued) != 1 || q.requeued[0].ID != 2 || q.deadlines[0].IsZero() {
					t.Fatalf("requeued %v", q.requeued)
				}
				q.mu.Unlock()
				finish(t, l)
				// The survivor is waiting again: a second outcome for it starts a new room.
				c := newConn(3, l)
				c.do(protocol.FindSession{AgeConfirmed: true})
				now := time.Now()
				l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetHuman, A: matchmaker.Ticket{ID: 2},
					B: matchmaker.Ticket{ID: 3}, RevealAt: now})
				synctest.Wait()
				only[protocol.MatchFound](t, b.take())
				c.cancel()
				synctest.Wait()
				b.cancel()
				finish(t, l)
			})
		})
	}
}

// A player who left before the pair arrived (its Cancel crossed the pairing) counts as gone from the start.
func TestPairWithAbsentPlayer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newTestLobby(Options{})
		q := &queue{}
		l.UseQueue(q)
		b := newConn(2, l)
		b.do(protocol.FindSession{AgeConfirmed: true})
		b.take()
		l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetHuman, A: matchmaker.Ticket{ID: 1},
			B: matchmaker.Ticket{ID: 2}, RevealAt: time.Now().Add(time.Second)})
		synctest.Wait()
		finish(t, l)
		if len(q.requeued) != 1 || q.requeued[0].ID != 2 {
			t.Fatalf("requeued %v", q.requeued)
		}
		b.cancel()
	})
}

func TestLobby(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newTestLobby(Options{})
		q := &queue{}
		l.UseQueue(q)
		a := newConn(1, l)

		a.do(protocol.FindSession{AgeConfirmed: true})
		a.do(protocol.FindSession{AgeConfirmed: true}) // a second find_session while queued is ignored
		only[protocol.Searching](t, a.take())
		a.do(protocol.CancelSearch{})
		if len(q.enqueued) != 1 || len(q.cancelled) != 1 {
			t.Fatalf("enqueued %v cancelled %v", q.enqueued, q.cancelled)
		}

		// Without a bot (NewBot nil) an AI outcome asks the player to retry, worded like server.busy.
		a.do(protocol.FindSession{AgeConfirmed: true})
		a.take()
		l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetAI, A: matchmaker.Ticket{ID: 1}})
		if e := only[protocol.ErrorEvent](t, a.take()); e.Code != protocol.ErrServerAICapacity || e.RetryAfterSec != 15 {
			t.Fatalf("ai outcome: %+v", e)
		}

		// A matchmaker that stopped admitting means server.busy.
		q.err = matchmaker.ErrStopped
		a.do(protocol.FindSession{AgeConfirmed: true})
		evs := a.take()
		if len(evs) != 2 || evs[1].(protocol.ErrorEvent).Code != protocol.ErrServerBusy {
			t.Fatalf("events %v", types(evs))
		}
		q.err = nil

		a.do(protocol.Resume{Token: "0123456789abcdef", LastSeq: 3})
		if e := only[protocol.ErrorEvent](t, a.take()); e.Code != protocol.ErrSessionExpired {
			t.Fatalf("resume: %+v", e)
		}

		// A socket that closes while queued cancels its ticket.
		a.do(protocol.FindSession{AgeConfirmed: true})
		l.gone(a)
		if len(q.cancelled) != 2 {
			t.Fatalf("cancelled %v", q.cancelled)
		}
		a.cancel()
	})
}

func TestBlockedMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		l.opts.Moderator = blockAll{}
		a.do(protocol.ChatMessage{ClientMsgID: "x", Text: "nope"})
		synctest.Wait()
		if r := only[protocol.MessageRejected](t, a.take()); r.Code != protocol.ErrChatBlockedContent {
			t.Fatalf("rejected %+v", r)
		}
		if evs := b.take(); len(evs) != 0 {
			t.Fatalf("partner got %v", types(evs))
		}
		a.cancel()
		b.cancel()
		synctest.Wait()
		finish(t, l)
	})
}

type blockAll struct{}

func (blockAll) Allow(string) bool { return false }

func TestTypingNormalized(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		typing := func() []protocol.TypingState {
			var out []protocol.TypingState
			for _, e := range b.take() {
				out = append(out, e.(protocol.PartnerTyping).State)
			}
			return out
		}

		// A blip shorter than the debounce never shows.
		a.do(protocol.Typing{State: protocol.TypingStart})
		time.Sleep(100 * time.Millisecond)
		a.do(protocol.Typing{State: protocol.TypingStop})
		time.Sleep(time.Second)
		synctest.Wait()
		if s := typing(); len(s) != 0 {
			t.Fatalf("blip shown: %v", s)
		}

		// A real start shows after the debounce and stays at least the minimum time.
		a.do(protocol.Typing{State: protocol.TypingStart})
		time.Sleep(400 * time.Millisecond)
		synctest.Wait()
		if s := typing(); len(s) != 1 || s[0] != protocol.TypingStart {
			t.Fatalf("start: %v", s)
		}
		a.do(protocol.Typing{State: protocol.TypingStop})
		synctest.Wait()
		if s := typing(); len(s) != 0 {
			t.Fatalf("stop came before the minimum: %v", s)
		}
		time.Sleep(1200 * time.Millisecond)
		synctest.Wait()
		if s := typing(); len(s) != 1 || s[0] != protocol.TypingStop {
			t.Fatalf("stop: %v", s)
		}

		// A client that never says stop is stopped after the idle time.
		a.do(protocol.Typing{State: protocol.TypingStart})
		time.Sleep(6 * time.Second)
		synctest.Wait()
		if s := typing(); len(s) != 2 || s[1] != protocol.TypingStop {
			t.Fatalf("idle: %v", s)
		}

		// A message ends the indicator at once, before the message arrives.
		a.do(protocol.Typing{State: protocol.TypingStart})
		time.Sleep(time.Second)
		synctest.Wait()
		typing()
		a.do(protocol.ChatMessage{ClientMsgID: "m", Text: "yo"})
		synctest.Wait()
		evs := b.take()
		if len(evs) != 2 || evs[0].(protocol.PartnerTyping).State != protocol.TypingStop {
			t.Fatalf("message: %v", types(evs))
		}
		a.cancel()
		b.cancel()
		synctest.Wait()
		finish(t, l)
	})
}

// Every seat's round ends exactly once, whatever order the endings race in.
func TestEachSeatEndsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		time.Sleep(119 * time.Second)
		a.do(protocol.LeaveSession{})
		time.Sleep(time.Second) // the clock runs out while the skip is handled
		b.cancel()
		a.do(protocol.SubmitGuess{Guess: protocol.GuessHuman})
		synctest.Wait()
		time.Sleep(30 * time.Second)
		synctest.Wait()
		ends := func(evs []protocol.ServerEvent) (n int) {
			for _, e := range evs {
				switch e.(type) {
				case protocol.RoundEnd, protocol.RevealResult:
					n++
				}
			}
			return n
		}
		if n := ends(a.take()); n != 0 {
			t.Fatalf("skipper got %d endings", n)
		}
		if n := ends(b.take()); n > 1 {
			t.Fatalf("partner got %d endings", n)
		}
		finish(t, l)
		a.cancel()
	})
}

// After StopAdmitting no new round opens: find_session and late pairs get server.busy, running rooms finish.
func TestDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		c, d := newConn(3, l), newConn(4, l)
		c.do(protocol.FindSession{AgeConfirmed: true})
		c.take()
		if err := l.StopAdmitting(context.Background()); err != nil {
			t.Fatal(err)
		}
		d.do(protocol.FindSession{AgeConfirmed: true})
		if e := only[protocol.ErrorEvent](t, d.take()); e.Code != protocol.ErrServerBusy {
			t.Fatalf("find_session while draining: %+v", e)
		}
		l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetHuman, A: matchmaker.Ticket{ID: 3},
			B: matchmaker.Ticket{ID: 4}, RevealAt: time.Now()})
		if e := only[protocol.ErrorEvent](t, c.take()); e.Code != protocol.ErrServerBusy {
			t.Fatalf("pair while draining: %+v", e)
		}
		if l.RoomsOpen() != 1 {
			t.Fatalf("rooms open %d, want only the running one", l.RoomsOpen())
		}
		say(t, a, b, "x", "still on") // the running round goes on
		a.cancel()
		b.cancel()
		c.cancel()
		d.cancel()
		synctest.Wait()
		finish(t, l)
	})
}

// A find_session that crosses the hand-back after the reveal still reaches the lobby.
func TestFindSessionCrossingRevealReachesLobby(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		time.Sleep(120 * time.Second)
		synctest.Wait()
		a.take()
		var r *Room
		l.mu.Lock()
		r = l.inRoom[a.id]
		l.mu.Unlock()
		a.do(protocol.SubmitGuess{Guess: protocol.GuessAI})
		r.post(roomMsg{from: a.id, ev: protocol.FindSession{AgeConfirmed: true}}) // sent to the old owner
		synctest.Wait()
		evs := a.take()
		if len(evs) != 2 || evs[1].EventType() != "searching" {
			t.Fatalf("events %v, want reveal then searching", types(evs))
		}
		b.cancel()
		a.cancel()
		synctest.Wait()
		finish(t, l)
	})
}

// echoBot answers every partner message with "beep" and can be told to act.
type echoBot struct {
	acts  chan protocol.ClientEvent
	seen  chan protocol.ServerEvent
	quiet bool // only acts when told to
}

func newEchoBot() *echoBot {
	return &echoBot{acts: make(chan protocol.ClientEvent, 8), seen: make(chan protocol.ServerEvent, 64)}
}

func (b *echoBot) Run(ctx context.Context, events <-chan protocol.ServerEvent, act func(protocol.ClientEvent)) {
	n := 0
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-events:
			b.seen <- ev
			if _, ok := ev.(protocol.PartnerChatMessage); ok && !b.quiet {
				n++
				act(protocol.ChatMessage{ClientMsgID: "b" + string(rune('0'+n)), Text: "beep"})
			}
		case a := <-b.acts:
			act(a)
		}
	}
}

func aiRound(t *testing.T) (*Lobby, *conn, *echoBot) {
	t.Helper()
	return aiRoundWith(t, newEchoBot())
}

func aiRoundWith(t *testing.T, b *echoBot) (*Lobby, *conn, *echoBot) {
	t.Helper()
	l := newTestLobby(Options{NewBot: func(uint64, uint64) Bot { return b }})
	l.UseQueue(&queue{})
	a := newConn(1, l)
	a.do(protocol.FindSession{AgeConfirmed: true})
	a.take()
	l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetAI, Intended: matchmaker.TargetAI,
		A: matchmaker.Ticket{ID: 1}, RevealAt: time.Now().Add(3 * time.Second)})
	time.Sleep(3 * time.Second)
	synctest.Wait()
	only[protocol.MatchFound](t, a.take())
	if _, ok := (<-b.seen).(protocol.MatchFound); !ok {
		t.Fatal("bot didn't get match_found")
	}
	t.Cleanup(a.cancel)
	return l, a, b
}

// An AI round looks like a human round to the player: same events, same rules, and the reveal says ai (BE-07).
func TestAIRound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, a, b := aiRound(t)
		a.do(protocol.ChatMessage{ClientMsgID: "c1", Text: "hi"})
		synctest.Wait()
		evs := a.take()
		if len(evs) != 2 || evs[0].EventType() != "message_ack" || evs[1].(protocol.PartnerChatMessage).Text != "beep" {
			t.Fatalf("events %v", types(evs))
		}
		// The bot is held to the same gates: no early vote before 45 s.
		b.acts <- protocol.RequestVote{}
		synctest.Wait()
		for len(b.seen) > 0 {
			if e, ok := (<-b.seen).(protocol.ErrorEvent); ok && e.Code != protocol.ErrVoteTooEarly {
				t.Fatalf("bot got %+v", e)
			}
		}
		if evs := a.take(); len(evs) != 0 {
			t.Fatalf("player saw %v", types(evs))
		}

		time.Sleep(120 * time.Second)
		synctest.Wait()
		only[protocol.RoundEnd](t, a.take())
		a.do(protocol.SubmitGuess{Guess: protocol.GuessAI})
		synctest.Wait()
		r := only[protocol.RevealResult](t, a.take())
		if r.Partner != protocol.PartnerAI || r.Correct == nil || !*r.Correct {
			t.Fatalf("reveal %+v", r)
		}
		finish(t, l)
	})
}

func TestBotLeaving(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l, a, b := aiRound(t)
		time.Sleep(50 * time.Second)
		b.acts <- protocol.LeaveSession{}
		synctest.Wait()
		if e := only[protocol.RoundEnd](t, a.take()); e.Reason != protocol.RoundEndPartnerLeft {
			t.Fatalf("round_end %+v", e)
		}
		time.Sleep(20 * time.Second)
		synctest.Wait()
		if r := only[protocol.RevealResult](t, a.take()); r.Partner != protocol.PartnerAI {
			t.Fatalf("reveal %+v", r)
		}
		finish(t, l)
	})
}

// A player who leaves before match_found ends an AI round with nothing requeued.
func TestAIRoundGhost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := &queue{}
		l := newTestLobby(Options{NewBot: func(uint64, uint64) Bot { return newEchoBot() }})
		l.UseQueue(q)
		a := newConn(1, l)
		a.do(protocol.FindSession{AgeConfirmed: true})
		l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetAI, A: matchmaker.Ticket{ID: 1},
			RevealAt: time.Now().Add(3 * time.Second)})
		a.cancel()
		synctest.Wait()
		finish(t, l)
		if len(q.requeued) != 0 {
			t.Fatalf("requeued %v", q.requeued)
		}
	})
}

// floodBot posts as fast as it can and never looks at its events.
type floodBot struct{}

func (floodBot) Run(ctx context.Context, _ <-chan protocol.ServerEvent, act func(protocol.ClientEvent)) {
	for ctx.Err() == nil {
		act(protocol.Typing{State: protocol.TypingStart})
	}
}

// A bot that keeps the room's inbox full can't stop the room from ending. Real time: a goroutine that never blocks
// would keep a synctest bubble from ever advancing its clock.
func TestFloodingBotCannotHoldRoom(t *testing.T) {
	l := newTestLobby(Options{NewBot: func(uint64, uint64) Bot { return floodBot{} }})
	l.UseQueue(&queue{})
	a := newConn(1, l)
	a.do(protocol.FindSession{AgeConfirmed: true})
	l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetAI, A: matchmaker.Ticket{ID: 1}, RevealAt: time.Now()})
	time.Sleep(200 * time.Millisecond)
	a.cancel()
	finish(t, l)
}

// The player's event stream has the same shape whether the partner is a person or a bot (BE-07 acceptance).
func TestSameShapeForBothPartners(t *testing.T) {
	script := func(t *testing.T, a *conn, partner func(protocol.ClientEvent)) []string {
		var seen []string
		step := func(evs []protocol.ServerEvent) {
			for _, e := range evs {
				seen = append(seen, e.EventType())
			}
		}
		partner(protocol.Typing{State: protocol.TypingStart})
		time.Sleep(2 * time.Second)
		partner(protocol.ChatMessage{ClientMsgID: "x1", Text: "yo"})
		a.do(protocol.ChatMessage{ClientMsgID: "c1", Text: "hi"})
		a.do(protocol.ChatMessage{ClientMsgID: "c2", Text: "who are you"})
		partner(protocol.ChatMessage{ClientMsgID: "x2", Text: "guess"})
		time.Sleep(50 * time.Second)
		synctest.Wait()
		step(a.take())
		partner(protocol.RequestVote{})
		synctest.Wait()
		step(a.take())
		time.Sleep(80 * time.Second)
		synctest.Wait()
		step(a.take())
		a.do(protocol.SubmitGuess{Guess: protocol.GuessAI})
		synctest.Wait()
		step(a.take())
		return seen
	}
	var human, ai []string
	synctest.Test(t, func(t *testing.T) {
		l, _, a, b := start(t)
		human = script(t, a, func(ev protocol.ClientEvent) { b.do(ev); synctest.Wait(); b.take() })
		b.cancel()
		synctest.Wait()
		finish(t, l)
	})
	synctest.Test(t, func(t *testing.T) {
		q := newEchoBot()
		q.quiet = true
		l, a, b := aiRoundWith(t, q)
		ai = script(t, a, func(ev protocol.ClientEvent) { b.acts <- ev; synctest.Wait() })
		finish(t, l)
	})
	if strings.Join(human, ",") != strings.Join(ai, ",") {
		t.Fatalf("human partner: %v\nbot partner:   %v", human, ai)
	}
}

// newTestLobby is NewLobby with timer_sync pushed past any test's round, so event lists stay exact; TestTimerSync
// covers it.
func newTestLobby(o Options) *Lobby {
	if o.TimerSync == 0 {
		o.TimerSync = time.Hour
	}
	return NewLobby(o)
}
