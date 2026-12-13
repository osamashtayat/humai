package matchmaker

import (
	"context"
	"errors"
	"math"
	"math/rand/v2"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

type recorder struct {
	mu  sync.Mutex
	out []Outcome
}

func (r *recorder) Matched(o Outcome) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.out = append(r.out, o)
}

func (r *recorder) all() []Outcome {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Outcome(nil), r.out...)
}

// run starts a matchmaker inside the current synctest bubble and stops it when the test ends.
func run(t *testing.T, cfg Config) (*Matchmaker, *recorder) {
	t.Helper()
	if cfg.Rand == nil {
		cfg.Rand = rand.New(rand.NewPCG(1, 2))
	}
	rec := &recorder{}
	m := New(cfg, rec)
	ctx, cancel := context.WithCancel(context.Background())
	go m.Run(ctx)
	t.Cleanup(func() { cancel(); <-m.done })
	return m, rec
}

func enqueue(t *testing.T, m *Matchmaker, id, ip uint64) {
	t.Helper()
	if err := m.Enqueue(context.Background(), Ticket{ID: id, IPHash: ip}); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
}

func TestHumanPair(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 0})
		start := time.Now()
		enqueue(t, m, 1, 100)
		time.Sleep(time.Second)
		enqueue(t, m, 2, 200)
		out := rec.all()
		if len(out) != 1 {
			t.Fatalf("%d outcomes, want 1", len(out))
		}
		o := out[0]
		if o.Partner != TargetHuman || o.A.ID != 1 || o.B.ID != 2 || o.FellBack() {
			t.Fatalf("outcome %+v, want human pair 1+2", o)
		}
		if d := o.RevealAt.Sub(start); d < DefaultRevealMin || d > DefaultRevealMax+time.Second {
			t.Fatalf("reveal %v after the first ticket, want within the seed range", d)
		}
		if !o.QueuedAtA.Equal(start) || !o.QueuedAtB.Equal(start.Add(time.Second)) {
			t.Fatalf("queue times %v %v", o.QueuedAtA, o.QueuedAtB)
		}
		if s := m.Stats(); s.HumanRounds != 2 || s.AIRounds != 0 || s.QueueLen != 0 {
			t.Fatalf("stats %+v", s)
		}
		time.Sleep(time.Minute) // the first ticket's fallback timer must not fire into anything
		if len(rec.all()) != 1 {
			t.Fatal("a paired ticket got a second outcome")
		}
	})
}

func TestSameIPIsNeverPaired(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 0})
		enqueue(t, m, 1, 7)
		enqueue(t, m, 2, 7)
		if len(rec.all()) != 0 {
			t.Fatal("same-IP tickets were paired")
		}
		time.Sleep(DefaultFallbackMax + time.Second)
		out := rec.all()
		if len(out) != 2 {
			t.Fatalf("%d outcomes, want 2 fallbacks", len(out))
		}
		for _, o := range out {
			if !o.FellBack() {
				t.Fatalf("outcome %+v, want a fallback", o)
			}
		}
	})
}

func TestNewcomerSkipsSameIPAndPairsBehindIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 0})
		enqueue(t, m, 1, 7)
		enqueue(t, m, 2, 8)
		if len(rec.all()) != 1 {
			t.Fatal("1 and 2 should pair")
		}
		enqueue(t, m, 3, 9)
		enqueue(t, m, 4, 9) // same IP as 3: waits
		enqueue(t, m, 5, 9)
		enqueue(t, m, 6, 10) // pairs with the oldest compatible: 3
		out := rec.all()
		if len(out) != 2 || out[1].A.ID != 3 || out[1].B.ID != 6 {
			t.Fatalf("outcomes %+v, want 3+6 second", out)
		}
	})
}

func TestFallbackDeadlineIsRandomFiveToTen(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 0})
		start := time.Now()
		seen := map[time.Duration]bool{}
		for i := range uint64(50) {
			enqueue(t, m, i+1, 7) // one IP: nobody pairs, everyone falls back
		}
		var fired []time.Duration
		for len(fired) < 50 {
			time.Sleep(10 * time.Millisecond)
			for _, o := range rec.all()[len(fired):] {
				fired = append(fired, time.Since(start))
				if !o.FellBack() || o.RevealAt.Sub(o.QueuedAtA) < DefaultRevealMin || o.RevealAt.Sub(o.QueuedAtA) > DefaultRevealMax {
					t.Fatalf("outcome %+v", o)
				}
			}
			if time.Since(start) > time.Minute {
				t.Fatalf("only %d fallbacks", len(fired))
			}
		}
		for _, d := range fired {
			if d < DefaultFallbackMin || d > DefaultFallbackMax+10*time.Millisecond {
				t.Fatalf("fallback after %v, want 5–10 s", d)
			}
			seen[d.Truncate(time.Second)] = true
		}
		if len(seen) < 4 {
			t.Fatalf("fallback times hardly vary: %v", seen)
		}
	})
}

func TestCancelledTicketIsNeverPaired(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 0})
		enqueue(t, m, 1, 1)
		m.Cancel(1)
		synctest.Wait()
		enqueue(t, m, 2, 2)
		time.Sleep(time.Minute)
		out := rec.all()
		if len(out) != 1 || out[0].A.ID != 2 || !out[0].FellBack() {
			t.Fatalf("outcomes %+v, want only 2 falling back", out)
		}
		m.Cancel(99) // unknown: no-op
	})
}

func TestAITarget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 1})
		enqueue(t, m, 1, 1)
		enqueue(t, m, 2, 2)
		out := rec.all()
		if len(out) != 2 {
			t.Fatalf("%d outcomes, want 2 immediate AI rounds", len(out))
		}
		for _, o := range out {
			if o.Partner != TargetAI || o.Intended != TargetAI || o.FellBack() {
				t.Fatalf("outcome %+v", o)
			}
			if d := o.RevealAt.Sub(o.QueuedAtA); d < DefaultRevealMin || d > DefaultRevealMax {
				t.Fatalf("AI reveal %v after queueing, want 2–5 s before data exists", d)
			}
		}
		m.SetTargetShare(0)
		synctest.Wait()
		enqueue(t, m, 3, 3)
		enqueue(t, m, 4, 4)
		if out := rec.all(); len(out) != 3 || out[2].Partner != TargetHuman {
			t.Fatalf("after SetTargetShare(0): %+v", out)
		}
	})
}

func TestStopAdmitting(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 0})
		enqueue(t, m, 1, 1)
		_ = m.StopAdmitting(context.Background())
		if err := m.Enqueue(context.Background(), Ticket{ID: 2, IPHash: 2}); !errors.Is(err, ErrStopped) {
			t.Fatalf("Enqueue while stopping = %v, want ErrStopped", err)
		}
		time.Sleep(time.Minute)
		if out := rec.all(); len(out) != 1 || !out[0].FellBack() {
			t.Fatalf("a waiting ticket must still get its outcome: %+v", out)
		}
	})
}

func TestRequeueGoesToTheHead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 0})
		start := time.Now()
		enqueue(t, m, 1, 1)
		enqueue(t, m, 2, 2) // pair 1+2; say 2 vanished before match_found
		time.Sleep(time.Second)
		enqueue(t, m, 3, 3) // waits
		if err := m.Requeue(context.Background(), Ticket{ID: 1, IPHash: 1}, start); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		enqueue(t, m, 4, 4)
		out := rec.all()
		// 1 came back and found 3 waiting: they pair at once (head first), and 4 waits.
		if len(out) != 2 || out[1].A.ID != 3 || out[1].B.ID != 1 || !out[1].QueuedAtB.Equal(start) {
			t.Fatalf("outcomes %+v", out)
		}
		if s := m.Stats(); s.QueueLen != 1 {
			t.Fatalf("queue %d, want 1 (ticket 4)", s.QueueLen)
		}
	})
}

func TestRequeuePastDeadlineFallsBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 0})
		if err := m.Requeue(context.Background(), Ticket{ID: 1, IPHash: 1}, time.Now().Add(-time.Minute)); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		time.Sleep(time.Millisecond)
		if out := rec.all(); len(out) != 1 || !out[0].FellBack() {
			t.Fatalf("outcomes %+v, want an immediate fallback", out)
		}
	})
}

// TestRealShareConvergesToTarget is the D1 acceptance: with steady human traffic the real AI share (fallbacks
// included) settles near the target, although some human-target tickets fall back.
func TestRealShareConvergesToTarget(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rate  float64 // arrivals per second
		share float64
	}{
		{"busy", 2, 0.5},
		{"quiet", 0.4, 0.5},
		{"low target", 1, 0.3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				rng := rand.New(rand.NewPCG(3, 4))
				m, rec := run(t, Config{TargetShare: tc.share, Rand: rand.New(rand.NewPCG(5, 6))})
				const n = 6000
				for i := range uint64(n) {
					time.Sleep(time.Duration(rng.ExpFloat64() / tc.rate * float64(time.Second)))
					if err := m.Enqueue(context.Background(), Ticket{ID: i + 1, IPHash: i + 1}); err != nil {
						t.Fatal(err)
					}
				}
				time.Sleep(time.Minute)
				out := rec.all()
				var ai, all, fell int
				for _, o := range out[len(out)/3:] { // after warm-up
					if o.Partner == TargetHuman {
						all += 2
					} else {
						ai++
						all++
						if o.FellBack() {
							fell++
						}
					}
				}
				share := float64(ai) / float64(all)
				t.Logf("real AI share %.3f (fallbacks %d of %d player-rounds)", share, fell, all)
				if math.Abs(share-tc.share) > 0.04 {
					t.Fatalf("real AI share %.3f, want %.2f ± 0.04", share, tc.share)
				}
				if fell == 0 {
					t.Fatal("the test needs some fallbacks to mean anything")
				}
			})
		})
	}
}

// FuzzInvariants drives random enqueues, cancels, requeues and waits, then checks: every ticket gets at most one
// outcome, a ticket cancelled while waiting gets none, same-IP tickets are never paired, and every ticket that
// wasn't cancelled gets exactly one outcome once all deadlines have passed.
func FuzzInvariants(f *testing.F) {
	f.Add([]byte{0, 1, 2, 3, 4, 5, 6, 7, 8, 9}, uint64(1))
	f.Add([]byte{0, 0, 0, 0, 64, 64, 128, 200, 1, 2}, uint64(2))
	f.Fuzz(func(t *testing.T, ops []byte, seed uint64) {
		if len(ops) > 400 {
			ops = ops[:400]
		}
		synctest.Test(t, func(t *testing.T) {
			m, rec := run(t, Config{TargetShare: 0.3, Rand: rand.New(rand.NewPCG(seed, seed^0x9e37))})
			var next uint64
			cancelled := map[uint64]bool{}
			delivered := map[uint64]int{}
			for _, op := range ops {
				switch op % 4 {
				case 0, 1: // enqueue, from one of 4 IPs so the same-IP guard is exercised
					next++
					if err := m.Enqueue(context.Background(), Ticket{ID: next, IPHash: uint64(op>>2) % 4}); err != nil {
						t.Fatal(err)
					}
				case 2: // cancel a random known ticket
					if next > 0 {
						id := uint64(op>>2)%next + 1
						synctest.Wait()
						countOutcomes(rec, delivered)
						if delivered[id] == 0 && !cancelled[id] {
							cancelled[id] = true
						}
						m.Cancel(id)
					}
				case 3:
					time.Sleep(time.Duration(op>>2) * 100 * time.Millisecond)
				}
				synctest.Wait()
			}
			time.Sleep(time.Minute)
			countOutcomes(rec, delivered)
			for _, o := range rec.all() {
				if o.Partner == TargetHuman && o.A.IPHash == o.B.IPHash {
					t.Fatalf("same-IP pair %+v", o)
				}
			}
			for id := uint64(1); id <= next; id++ {
				switch {
				case delivered[id] > 1:
					t.Fatalf("ticket %d got %d outcomes", id, delivered[id])
				case cancelled[id] && delivered[id] != 0:
					t.Fatalf("ticket %d was cancelled while waiting but got an outcome", id)
				case !cancelled[id] && delivered[id] != 1:
					t.Fatalf("ticket %d got %d outcomes, want 1", id, delivered[id])
				}
			}
			if s := m.Stats(); s.QueueLen != 0 {
				t.Fatalf("queue %d after every deadline passed", s.QueueLen)
			}
		})
	})
}

func countOutcomes(rec *recorder, delivered map[uint64]int) {
	clear(delivered)
	for _, o := range rec.all() {
		delivered[o.A.ID]++
		if o.Partner == TargetHuman {
			delivered[o.B.ID]++
		}
	}
}

// Plan §7.1: two tickets enqueued at the same instant (and many more at once) → disjoint pairs only.
func TestConcurrentEnqueues(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 0})
		var wg sync.WaitGroup
		for i := range uint64(200) {
			wg.Go(func() {
				if err := m.Enqueue(context.Background(), Ticket{ID: i + 1, IPHash: i + 1}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		synctest.Wait()
		seen := map[uint64]bool{}
		for _, o := range rec.all() {
			for _, id := range []uint64{o.A.ID, o.B.ID} {
				if seen[id] {
					t.Fatalf("ticket %d in two outcomes", id)
				}
				seen[id] = true
			}
		}
		if len(seen) != 200 {
			t.Fatalf("%d tickets paired, want all 200", len(seen))
		}
	})
}

// Plan §7.1: a fallback timer firing at the same instant as the pairing → one outcome per ticket.
func TestFallbackAtTheSameInstantAsPairing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, rec := run(t, Config{TargetShare: 0, FallbackMin: 5 * time.Second, FallbackMax: 5 * time.Second})
		enqueue(t, m, 1, 1)
		time.Sleep(5 * time.Second) // the timer for 1 fires now
		enqueue(t, m, 2, 2)
		time.Sleep(time.Minute)
		count := map[uint64]int{}
		for _, o := range rec.all() {
			count[o.A.ID]++
			if o.Partner == TargetHuman {
				count[o.B.ID]++
			}
		}
		if count[1] != 1 || count[2] != 1 {
			t.Fatalf("outcomes per ticket %v, want exactly one each", count)
		}
	})
}
