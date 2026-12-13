package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/osamashtayat/humai/backend/internal/ai"
	"github.com/osamashtayat/humai/backend/internal/obs"
)

// shareEvery is how often the budget guard re-reads the spend and steers the matchmaker's AI share.
const shareEvery = 5 * time.Second

// steerShare keeps the matchmaker's target share at base × the budget's factor (BE-09, plan §5.3): lower near the
// hour's allowance, 0 when it is spent or every AI room is taken, and back to base when a new hour starts. It sets the
// share only when it changes, and returns when ctx ends.
func steerShare(ctx context.Context, b *ai.Budget, set func(context.Context, float64) error, base float64,
	every time.Duration, log *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	last := base // the matchmaker starts at base
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		share := base * b.ShareFactor()
		if share == last {
			continue
		}
		if err := set(ctx, share); err != nil {
			if ctx.Err() == nil {
				log.Warn("set AI target share", "err", err)
			}
			continue
		}
		if share < last && last == base {
			log.Info("AI share lowered by the budget guard", "share", share, "base", base)
		}
		last = share
	}
}

func registerBudgetMetrics(reg *obs.Registry, b *ai.Budget) {
	reg.GaugeFunc("humai_ai_spend_usd_today", "Model spend so far this UTC day (in memory; resets on restart).",
		func() float64 { return b.Stats().DayUSD })
	reg.GaugeFunc("humai_ai_spend_usd_hour", "Model spend so far this UTC hour.", func() float64 { return b.Stats().HourUSD })
	reg.GaugeFunc("humai_ai_hour_allowance_usd", "This hour's allowance: what is left of the day over the hours left.",
		func() float64 { return b.Stats().HourAllowanceUSD })
	reg.GaugeFunc("humai_ai_rooms_open", "Running AI rounds (capped by AI_MAX_CONCURRENT_ROOMS).",
		func() float64 { return float64(b.Stats().Rooms) })
	reg.GaugeFunc("humai_ai_budget_exhausted", "1 while no new AI round may start because of the budget.", func() float64 {
		if b.Stats().Exhausted {
			return 1
		}
		return 0
	})
}
