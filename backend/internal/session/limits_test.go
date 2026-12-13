package session

import (
	"sync"
	"testing"
	"time"

	"github.com/osamashtayat/humai/backend/internal/matchmaker"
	"github.com/osamashtayat/humai/backend/internal/protocol"
)

// fakeLimiter allows a fixed number of rounds and records refunds.
type fakeLimiter struct {
	mu       sync.Mutex
	left     int
	refunded int
}

func (f *fakeLimiter) StartRound(uint64) (time.Duration, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.left == 0 {
		return 90*time.Second + time.Millisecond, false
	}
	f.left--
	return 0, true
}

func (f *fakeLimiter) CancelRound(uint64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.left++
	f.refunded++
}

func TestFindSessionLimited(t *testing.T) {
	lim := &fakeLimiter{left: 2}
	l := newTestLobby(Options{Limiter: lim})
	q := &queue{}
	l.UseQueue(q)
	a := newConn(1, l)
	t.Cleanup(a.cancel)

	a.do(protocol.FindSession{AgeConfirmed: true})
	only[protocol.Searching](t, a.take())
	a.do(protocol.CancelSearch{}) // no round came of it: refunded
	a.do(protocol.FindSession{AgeConfirmed: true})
	only[protocol.Searching](t, a.take())
	if lim.refunded != 1 {
		t.Fatalf("refunds = %d, want 1", lim.refunded)
	}

	c := newConn(3, l)
	t.Cleanup(c.cancel)
	c.do(protocol.FindSession{AgeConfirmed: true})
	c.take()

	// Paired: the round is spent, and a cancel that crosses the pairing gets nothing back.
	l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetHuman, Intended: matchmaker.TargetHuman,
		A: matchmaker.Ticket{ID: 1}, B: matchmaker.Ticket{ID: 3}, RevealAt: time.Now().Add(time.Hour)})
	a.do(protocol.CancelSearch{})
	waitRooms(t, l) // a left before match_found: c goes back to the queue
	lim.mu.Lock()
	refunded := lim.refunded
	lim.mu.Unlock()
	if refunded != 1 {
		t.Fatalf("refunds = %d after the pairing, want 1", refunded)
	}

	b := newConn(2, l)
	t.Cleanup(b.cancel)
	b.do(protocol.FindSession{AgeConfirmed: true})
	if e := only[protocol.ErrorEvent](t, b.take()); e.Code != protocol.ErrRateLimited || e.RetryAfterSec != 91 {
		t.Fatalf("limited: %+v", e)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.enqueued) != 3 || len(q.requeued) != 1 {
		t.Fatalf("enqueued %d, requeued %d; want 3 and 1", len(q.enqueued), len(q.requeued))
	}
}

func waitRooms(t *testing.T, l *Lobby) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for l.RoomsOpen() != 0 {
		if time.Now().After(deadline) {
			t.Fatal("room still open")
		}
		time.Sleep(time.Millisecond)
	}
}
