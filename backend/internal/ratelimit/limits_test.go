package ratelimit

import (
	"sync"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func TestRoundsTripAndRecover(t *testing.T) {
	c := &clock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
	l := NewLimits(LimitsOptions{RoundsPerHour: 3, Now: c.now})
	for i := range 3 {
		if _, ok := l.StartRound(7); !ok {
			t.Fatalf("round %d refused", i+1)
		}
	}
	wait, ok := l.StartRound(7)
	if ok || wait != 20*time.Minute { // 3 an hour: one token every 20 min
		t.Fatalf("4th round: ok=%v wait=%v", ok, wait)
	}
	if _, ok := l.StartRound(8); !ok {
		t.Fatal("another hash is limited too")
	}
	c.add(20 * time.Minute)
	if _, ok := l.StartRound(7); !ok {
		t.Fatal("no token after 20 min")
	}
	if _, ok := l.StartRound(7); ok {
		t.Fatal("two tokens after 20 min")
	}
}

func TestCancelRefunds(t *testing.T) {
	c := &clock{t: time.Unix(0, 0)}
	l := NewLimits(LimitsOptions{RoundsPerHour: 1, Now: c.now})
	l.StartRound(1)
	l.CancelRound(1)
	if _, ok := l.StartRound(1); !ok {
		t.Fatal("cancelled search still cost a round")
	}
	l.CancelRound(1)
	l.CancelRound(1) // never more than the burst
	l.StartRound(1)
	if _, ok := l.StartRound(1); ok {
		t.Fatal("refunds went past the burst")
	}
}

func TestBlock(t *testing.T) {
	c := &clock{t: time.Unix(0, 0)}
	l := NewLimits(LimitsOptions{Now: c.now})
	l.Block(5)
	if wait, ok := l.StartRound(5); ok || wait != 24*time.Hour {
		t.Fatalf("blocked hash queued: ok=%v wait=%v", ok, wait)
	}
	c.add(23 * time.Hour)
	if wait, blocked := l.Blocked(5); !blocked || wait != time.Hour {
		t.Fatalf("Blocked = %v %v", wait, blocked)
	}
	c.add(time.Hour)
	if _, ok := l.StartRound(5); !ok {
		t.Fatal("block didn't expire after 24 h")
	}
}

func TestSweepForgets(t *testing.T) {
	c := &clock{t: time.Unix(0, 0)}
	l := NewLimits(LimitsOptions{RoundsPerHour: 2, Now: c.now})
	l.StartRound(1)
	l.Block(2)
	if tracked, blocked := l.Counts(); tracked != 1 || blocked != 1 {
		t.Fatalf("counts %d %d", tracked, blocked)
	}
	c.add(25 * time.Hour)
	if tracked, blocked := l.Counts(); tracked != 0 || blocked != 0 {
		t.Fatalf("after a day: counts %d %d", tracked, blocked)
	}
}
