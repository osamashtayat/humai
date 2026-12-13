package session

import (
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/osamashtayat/humai/backend/internal/matchmaker"
	"github.com/osamashtayat/humai/backend/internal/protocol"
)

type rooms struct {
	ok       bool
	retry    time.Duration
	taken    atomic.Int32
	released atomic.Int32
}

func (r *rooms) Acquire() (func(), time.Duration, bool) {
	if !r.ok {
		return nil, r.retry, false
	}
	r.taken.Add(1)
	return func() { r.released.Add(1) }, 0, true
}

// BE-09: an AI round takes a slot for as long as it runs; a refusal is server.ai_capacity with the guard's retryAfter.
func TestAIRoomsGuard(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		guard := &rooms{retry: 50*time.Minute + 300*time.Millisecond}
		l := NewLobby(Options{AIRooms: guard, NewBot: func(uint64, uint64) Bot { return newEchoBot() }})
		l.UseQueue(&queue{})
		a := newConn(1, l)
		defer a.cancel()
		ai := func() {
			a.do(protocol.FindSession{AgeConfirmed: true})
			a.take()
			l.Matched(matchmaker.Outcome{Partner: matchmaker.TargetAI, Intended: matchmaker.TargetAI,
				A: matchmaker.Ticket{ID: 1}, RevealAt: time.Now()})
			synctest.Wait()
		}

		ai()
		if e := only[protocol.ErrorEvent](t, a.take()); e.Code != protocol.ErrServerAICapacity || e.RetryAfterSec != 3001 {
			t.Fatalf("budget spent: %+v", e)
		}
		guard.retry = 0 // the room cap: the lobby's own retryAfter
		ai()
		if e := only[protocol.ErrorEvent](t, a.take()); e.Code != protocol.ErrServerAICapacity || e.RetryAfterSec != 15 {
			t.Fatalf("rooms full: %+v", e)
		}

		guard.ok = true
		ai()
		only[protocol.MatchFound](t, a.take())
		if guard.taken.Load() != 1 || guard.released.Load() != 0 {
			t.Fatal("a running AI round must hold its slot")
		}
		time.Sleep(3 * time.Minute)
		synctest.Wait()
		finish(t, l)
		if guard.released.Load() != 1 {
			t.Fatal("the slot isn't returned when the round ends")
		}
	})
}
