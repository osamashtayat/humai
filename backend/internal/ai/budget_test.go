package ai

import (
	"context"
	"math"
	"sync"
	"testing"
	"time"
)

// at is a UTC wall clock the tests move by hand.
type at struct {
	mu sync.Mutex
	t  time.Time
}

func (c *at) now() time.Time  { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *at) set(t time.Time) { c.mu.Lock(); c.t = t; c.mu.Unlock() }

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

// With the fake provider's tiny costs and a tiny budget: the share drops at 80%, AI rooms stop at 100%, a new hour
// and a new day reset (the backlog's acceptance).
func TestBudgetHour(t *testing.T) {
	c := &at{t: time.Date(2026, 12, 14, 0, 10, 0, 0, time.UTC)}
	b := NewBudget(BudgetOptions{DailyUSD: 2.4, MaxRooms: 100, Now: c.now}) // 0.10 per hour at midnight
	if st := b.Stats(); !near(st.HourAllowanceUSD, 0.1) {
		t.Fatalf("allowance %v", st.HourAllowanceUSD)
	}
	b.Spend(0.07)
	if f := b.ShareFactor(); f != 1 {
		t.Fatalf("factor %v at 70%%", f)
	}
	b.Spend(0.01)
	if f := b.ShareFactor(); !near(f, 1) {
		t.Fatalf("factor %v at 80%%", f)
	}
	b.Spend(0.01)
	if f := b.ShareFactor(); !near(f, 0.5) {
		t.Fatalf("factor %v at 90%%", f)
	}
	if _, _, ok := b.Acquire(); !ok {
		t.Fatal("refused below 100%")
	}
	b.Spend(0.01)
	if f := b.ShareFactor(); f != 0 {
		t.Fatalf("factor %v at 100%%", f)
	}
	_, retry, ok := b.Acquire()
	if ok || retry != 50*time.Minute {
		t.Fatalf("at 100%%: ok %v, retry %v", ok, retry)
	}

	// The next hour: the rest of the day spread over 23 hours.
	c.set(time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC))
	if st := b.Stats(); st.HourUSD != 0 || !near(st.HourAllowanceUSD, (2.4-0.1)/23) || st.Exhausted {
		t.Fatalf("new hour %+v", st)
	}
	if _, _, ok := b.Acquire(); !ok {
		t.Fatal("refused in a new hour")
	}
}

// A quiet morning leaves more for the evening; the day never goes over its budget.
func TestBudgetCarriesOverAndCapsTheDay(t *testing.T) {
	c := &at{t: time.Date(2026, 12, 14, 22, 0, 0, 0, time.UTC)}
	b := NewBudget(BudgetOptions{DailyUSD: 24, MaxRooms: 100, Now: c.now})
	if st := b.Stats(); !near(st.HourAllowanceUSD, 12) { // nothing spent today: 24 over the last 2 hours
		t.Fatalf("allowance %v", st.HourAllowanceUSD)
	}
	b.Spend(12)
	c.set(time.Date(2026, 12, 14, 23, 30, 0, 0, time.UTC))
	b.Spend(11.99)
	if _, _, ok := b.Acquire(); !ok {
		t.Fatal("refused under the day's budget")
	}
	b.Spend(0.01)
	_, retry, ok := b.Acquire()
	if ok || retry != 30*time.Minute {
		t.Fatalf("day spent: ok %v, retry %v", ok, retry)
	}
	c.set(time.Date(2026, 12, 15, 0, 0, 0, 1, time.UTC)) // a new day
	if st := b.Stats(); st.DayUSD != 0 || !near(st.HourAllowanceUSD, 1) || st.Exhausted {
		t.Fatalf("new day %+v", st)
	}
}

// A time in another zone counts by its UTC hour and day.
func TestBudgetUsesUTC(t *testing.T) {
	zone := time.FixedZone("Amman", 3*3600)
	c := &at{t: time.Date(2026, 12, 15, 1, 0, 0, 0, zone)} // 22:00 UTC on the 14th
	b := NewBudget(BudgetOptions{DailyUSD: 24, MaxRooms: 1, Now: c.now})
	if st := b.Stats(); !near(st.HourAllowanceUSD, 12) {
		t.Fatalf("allowance %v", st.HourAllowanceUSD)
	}
}

func TestBudgetRoomCap(t *testing.T) {
	b := NewBudget(BudgetOptions{DailyUSD: 20, MaxRooms: 8})
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		got     []func()
		refused int
	)
	for range 50 {
		wg.Go(func() {
			release, retry, ok := b.Acquire()
			mu.Lock()
			defer mu.Unlock()
			if !ok {
				if retry != 0 {
					t.Errorf("room cap retry %v, want the caller's default", retry)
				}
				refused++
				return
			}
			got = append(got, release)
		})
	}
	wg.Wait()
	if len(got) != 8 || refused != 42 || b.ShareFactor() != 0 {
		t.Fatalf("acquired %d, refused %d, factor %v", len(got), refused, b.ShareFactor())
	}
	got[0]()
	got[0]() // a second release is a no-op
	if b.Stats().Rooms != 7 || b.ShareFactor() != 1 {
		t.Fatalf("after release: %+v", b.Stats())
	}
	if _, _, ok := b.Acquire(); !ok {
		t.Fatal("a released slot can't be taken again")
	}
	for _, r := range got[1:] {
		r()
	}
}

func TestRouterReportsSpend(t *testing.T) {
	var spent float64
	s := &stub{fn: func(context.Context, ModelSpec) (Reply, error) {
		return Reply{Bubbles: []string{"hey"}, Usage: Usage{CostUSD: 0.00005}}, nil
	}}
	r, err := NewRouter(RouterOptions{Models: models(), Providers: map[string]Provider{ProviderOpenRouter: s, ProviderAnthropic: s},
		OnSpend: func(usd float64) { spent += usd }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Complete(context.Background(), "a", req, rng()); err != nil {
		t.Fatal(err)
	}
	if spent != 0.00005 {
		t.Fatalf("spent %v", spent)
	}
}
