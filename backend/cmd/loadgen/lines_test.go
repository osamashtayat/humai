package main

import (
	"math/rand/v2"
	"testing"

	"github.com/osamashtayat/humai/backend/internal/moderation"
	"github.com/osamashtayat/humai/backend/internal/protocol"
)

// Every line passes the server's filters, so a rejection in a run points at the server, not the script.
func TestLinesPassTheFilters(t *testing.T) {
	f, err := moderation.New(moderation.Options{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	rng := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		seen[pickLine(rng)] = true
	}
	if len(seen) < 30 {
		t.Fatalf("only %d distinct lines", len(seen))
	}
	for line := range seen {
		if r := f.Check(line); r != moderation.RuleNone {
			t.Errorf("%q blocked by %s", line, r)
		}
		if protocol.HasNonLatinLetters(line) || len(line) > protocol.MaxTextBytes {
			t.Errorf("%q breaks a text rule", line)
		}
	}
}
