package analytics

import (
	"context"
	"fmt"
	"time"
)

// HourCount is one UTC hour of round outcomes, for the owner's stats page (BE-27). Every row is one player's round, so
// a human pair adds 2 to Human and an AI round adds 1 to AI.
type HourCount struct {
	Hour    time.Time // UTC, to the hour
	AI      int       // player-rounds with an AI partner
	Human   int       // player-rounds with a human partner
	Voted   int       // of those, rounds where the player guessed
	Correct int       // of those, right guesses
}

// Counts is what the owner page shows from the database: per-hour rows since a time, and all-time totals.
type Counts struct {
	Hours      []HourCount // oldest first; hours with no rounds are left out
	TotalAI    int
	TotalHuman int
}

// Counts reads per-hour counts from since (rounded down to the hour) and the all-time totals. It uses the read pool,
// so it never waits for the writer. Counts only: nothing here is about one player.
func (d *DB) Counts(ctx context.Context, since time.Time) (Counts, error) {
	var out Counts
	rows, err := d.r.QueryContext(ctx, `SELECT created_hour, sum(partner_type = 'ai'), sum(partner_type = 'human'),
		count(player_guess), coalesce(sum(is_correct), 0)
		FROM round_outcomes WHERE created_hour >= ? GROUP BY created_hour ORDER BY created_hour`,
		since.UTC().Format(HourFormat))
	if err != nil {
		return out, fmt.Errorf("counts: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var h string
		var c HourCount
		if err := rows.Scan(&h, &c.AI, &c.Human, &c.Voted, &c.Correct); err != nil {
			return out, fmt.Errorf("counts: %w", err)
		}
		if c.Hour, err = time.Parse(HourFormat, h); err != nil {
			return out, fmt.Errorf("counts: hour %q: %w", h, err)
		}
		out.Hours = append(out.Hours, c)
	}
	if err := rows.Err(); err != nil {
		return out, fmt.Errorf("counts: %w", err)
	}
	if err := d.r.QueryRowContext(ctx, `SELECT coalesce(sum(partner_type = 'ai'), 0),
		coalesce(sum(partner_type = 'human'), 0) FROM round_outcomes`).Scan(&out.TotalAI, &out.TotalHuman); err != nil {
		return out, fmt.Errorf("counts: totals: %w", err)
	}
	return out, nil
}
