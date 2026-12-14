package analytics

import (
	"context"
	"testing"
	"time"
)

func TestCounts(t *testing.T) {
	db, _ := openTest(t)
	now := time.Now().UTC().Truncate(time.Hour)
	old := outcome(AI, Human, "m", "p")
	old.Start = now.Add(-48 * time.Hour)
	recent := outcome(Human, "", "", "")
	recent.Start = now.Add(10 * time.Minute)
	fill(t, db, old, outcome(AI, AI, "m", "p"), recent, recent)

	c, err := db.Counts(context.Background(), now.Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if c.TotalAI != 2 || c.TotalHuman != 2 {
		t.Fatalf("totals = %+v", c)
	}
	if len(c.Hours) != 1 || !c.Hours[0].Hour.Equal(now) || c.Hours[0].AI != 1 || c.Hours[0].Human != 2 ||
		c.Hours[0].Voted != 1 || c.Hours[0].Correct != 1 {
		t.Fatalf("hours = %+v", c.Hours)
	}
}
