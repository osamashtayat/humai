package ai

import (
	"log/slog"
	"sync"
	"time"
)

// shareDropAt is the fraction of the hour's allowance at which the AI share starts to drop (plan §5.3).
const shareDropAt = 0.8

// Budget is the AI spend and capacity guard (BE-09, plan §5.3, D8): a port of Ithaca's AiBudget. It counts model
// spend per UTC hour and day in memory (a restart resets it, which is accepted: the providers' dashboard limits are the
// hard backstop) and caps running AI rooms. It is safe for concurrent use.
//
// The hour's allowance is what is left of the day spread over the hours left in it, so a quiet morning leaves more
// for the evening and the day's total never exceeds the daily budget.
type Budget struct {
	daily    float64
	maxRooms int
	now      func() time.Time
	log      *slog.Logger

	mu        sync.Mutex
	day       time.Time // UTC midnight of the day being counted
	hour      time.Time // start of the hour being counted
	dayUSD    float64   // spent today, this hour included
	hourUSD   float64   // spent this hour
	allowance float64   // this hour's allowance, fixed when the hour starts
	rooms     int
	warned    map[string]bool // limits already logged this hour; reset with it
}

// BudgetOptions configures NewBudget.
type BudgetOptions struct {
	DailyUSD float64 // must be > 0
	MaxRooms int     // must be >= 1
	Now      func() time.Time
	Logger   *slog.Logger
}

// NewBudget returns a budget with nothing spent.
func NewBudget(o BudgetOptions) *Budget {
	b := &Budget{daily: o.DailyUSD, maxRooms: o.MaxRooms, now: o.Now, log: o.Logger, warned: map[string]bool{}}
	if b.now == nil {
		b.now = time.Now
	}
	if b.log == nil {
		b.log = slog.New(slog.DiscardHandler)
	}
	b.roll(b.now())
	return b
}

// roll starts a new hour or day when now has passed into one. The caller holds b.mu (or is NewBudget).
func (b *Budget) roll(now time.Time) {
	now = now.UTC()
	hour := now.Truncate(time.Hour)
	if hour.Equal(b.hour) {
		return
	}
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	if !day.Equal(b.day) {
		b.day, b.dayUSD = day, 0
	}
	b.hour, b.hourUSD = hour, 0
	hoursLeft := day.Add(24 * time.Hour).Sub(hour).Hours()
	b.allowance = max(0, b.daily-b.dayUSD) / hoursLeft
	clear(b.warned)
}

// Spend records what a model call cost. The router calls it after every reply.
func (b *Budget) Spend(usd float64) {
	if usd <= 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roll(b.now())
	b.dayUSD += usd
	b.hourUSD += usd
	switch {
	case b.dayUSD >= b.daily:
		b.warnOnce("day", "AI daily budget reached: no new AI rounds until midnight UTC", b.dayUSD)
	case b.hourUSD >= b.allowance:
		b.warnOnce("hour", "AI hourly allowance reached: no new AI rounds until the next hour", b.hourUSD)
	case b.hourUSD >= shareDropAt*b.allowance:
		b.warnOnce("share", "AI spend at 80% of the hour's allowance: lowering the AI share", b.hourUSD)
	}
}

func (b *Budget) warnOnce(limit, msg string, spent float64) {
	if b.warned[limit] {
		return
	}
	b.warned[limit] = true
	b.log.Warn(msg, "spentUSD", spent, "hourAllowanceUSD", b.allowance, "dailyBudgetUSD", b.daily)
}

// exhausted reports whether no new AI room may start, and when that changes. The caller holds b.mu.
func (b *Budget) exhausted() (bool, time.Time) {
	if b.dayUSD >= b.daily {
		return true, b.day.Add(24 * time.Hour)
	}
	if b.hourUSD >= b.allowance {
		return true, b.hour.Add(time.Hour)
	}
	return false, time.Time{}
}

// ShareFactor scales the configured AI target share: 1 below 80% of the hour's allowance, falling linearly to 0 at
// 100%, and 0 while the budget is exhausted or every AI room is taken (so AI-target tickets pair with humans instead).
func (b *Budget) ShareFactor() float64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roll(b.now())
	if out, _ := b.exhausted(); out || b.rooms >= b.maxRooms {
		return 0
	}
	f := b.hourUSD / b.allowance
	if f < shareDropAt {
		return 1
	}
	return (1 - f) / (1 - shareDropAt)
}

// Acquire takes an AI room slot. ok is false when the budget is exhausted (retryAfter is then the time until it
// resets) or every slot is taken (retryAfter 0: the caller's default). release returns the slot; call it once.
func (b *Budget) Acquire() (release func(), retryAfter time.Duration, ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	b.roll(now)
	if out, until := b.exhausted(); out {
		return nil, until.Sub(now.UTC()), false
	}
	if b.rooms >= b.maxRooms {
		b.warnOnce("rooms", "AI room cap reached: no new AI rounds until one ends", b.hourUSD)
		return nil, 0, false
	}
	b.rooms++
	var once sync.Once
	return func() {
		once.Do(func() {
			b.mu.Lock()
			b.rooms--
			b.mu.Unlock()
		})
	}, 0, true
}

// BudgetStats is a snapshot for /metrics.
type BudgetStats struct {
	DayUSD, HourUSD, HourAllowanceUSD float64
	Rooms                             int
	Exhausted                         bool
}

// Stats returns the current counters.
func (b *Budget) Stats() BudgetStats {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.roll(b.now())
	out, _ := b.exhausted()
	return BudgetStats{DayUSD: b.dayUSD, HourUSD: b.hourUSD, HourAllowanceUSD: b.allowance, Rooms: b.rooms, Exhausted: out}
}
