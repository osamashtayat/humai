package main

import (
	"slices"
	"strconv"
	"testing"
)

// TestFixture runs every rule over testdata/fixture, which breaks each one on purpose and also holds the
// allowed forms (sentinel errors, var _ checks, slog.New(slog.DiscardHandler), env reads in config and
// cmd/*/main.go, ai/fake in a test, an allow comment with a reason).
func TestFixture(t *testing.T) {
	got, err := Check("testdata/fixture")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"cmd/tool/main.go:11: logger",
		"cmd/tool/other.go:6: env-access",
		"cmd/tool/other.go:7: process-exit",
		"internal/bot/bot.go:4: imports",
		"internal/matchmaker/mm.go:1: package-doc",
		"internal/matchmaker/mm.go:9: allow-reason",
		"internal/matchmaker/mm.go:10: package-state",
		"internal/matchmaker/mm.go:12: allow-unused",
		"internal/protocol/p.go:4: imports",
		"internal/ws/ws.go:6: logger",
		"internal/ws/ws.go:10: imports",
		"internal/ws/ws.go:18: package-state",
		"internal/ws/ws.go:20: init-func",
		"internal/ws/ws.go:24: env-access",
		"internal/ws/ws.go:25: process-exit",
		"internal/ws/ws.go:27: logger",
	}
	var short []string
	for _, p := range got {
		short = append(short, p.File+":"+strconv.Itoa(p.Line)+": "+p.Rule)
	}
	if !slices.Equal(short, want) {
		t.Errorf("problems:\n got %q\nwant %q", short, want)
		for _, p := range got {
			t.Log(p)
		}
	}
}

// TestBackend keeps this module itself clean, so `go test ./...` fails on a new rule break as CI does.
func TestBackend(t *testing.T) {
	got, err := Check("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range got {
		t.Errorf("%s (rules: docs/architecture.md)", p)
	}
}

func TestMatches(t *testing.T) {
	for _, c := range []struct {
		pattern, dir string
		want         bool
	}{
		{"internal/ai/...", "internal/ai", true},
		{"internal/ai/...", "internal/ai/fake", true},
		{"internal/ai/...", "internal/aim", false},
		{"internal/ws", "internal/ws", true},
		{"internal/ws", "internal/ws/sub", false},
	} {
		if got := matches(c.pattern, c.dir); got != c.want {
			t.Errorf("matches(%q, %q) = %v, want %v", c.pattern, c.dir, got, c.want)
		}
	}
}
