// Package obs holds the server's observability setup: the JSON logger (log.go), the Prometheus /metrics registry
// (metrics.go), the admin listener that serves /metrics and, on loopback only, pprof (admin.go), and error tracking:
// the Sentry client with its privacy scrubbing (sentry.go) and the browser's same-origin tunnel (tunnel.go), OPS-12.
package obs

import (
	"context"
	"io"
	"log/slog"
	"strings"
)

// Redacted replaces the value of any attribute whose key could carry player text.
const Redacted = "[redacted]"

// forbiddenKeys are attribute keys that must never reach a log line with a value (AGENTS.md: never log player
// message text). Matching ignores case. slog's own message key is "msg", which is not on this list.
//
//archcheck:allow package-state: read-only lookup table, never written
var forbiddenKeys = map[string]bool{
	"text":    true,
	"message": true,
	"content": true,
	"body":    true,
}

// NewLogger returns the server logger: slog JSON to w at level, behind the text guard. Each extra handler (Sentry's,
// OPS-12; nil ones are skipped) gets the same records, also behind the guard.
func NewLogger(w io.Writer, level slog.Leveler, extra ...slog.Handler) *slog.Logger {
	var h slog.Handler = slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})
	all := fanout{h}
	for _, e := range extra {
		if e != nil {
			all = append(all, levelFloor{e, level})
		}
	}
	if len(all) > 1 {
		h = all
	}
	return slog.New(NewGuard(h))
}

// levelFloor keeps records under the configured LOG_LEVEL away from an extra handler too.
type levelFloor struct {
	slog.Handler
	min slog.Leveler
}

func (l levelFloor) Enabled(ctx context.Context, lv slog.Level) bool {
	return lv >= l.min.Level() && l.Handler.Enabled(ctx, lv)
}
func (l levelFloor) WithAttrs(a []slog.Attr) slog.Handler {
	return levelFloor{l.Handler.WithAttrs(a), l.min}
}
func (l levelFloor) WithGroup(n string) slog.Handler {
	return levelFloor{l.Handler.WithGroup(n), l.min}
}

// NewGuard wraps h so that attributes named like player text (text, message, content, body; any case, at any
// group depth, including attributes added with With) are logged as Redacted. It's the last line of defence:
// code must not pass player text to a logger at all. It matches keys only: an error whose string wraps player or
// bot text would pass straight through, so errors must never include message text (protocol errors already don't).
func NewGuard(h slog.Handler) slog.Handler { return guard{h} }

type guard struct{ inner slog.Handler }

func (g guard) Enabled(ctx context.Context, l slog.Level) bool { return g.inner.Enabled(ctx, l) }

func (g guard) Handle(ctx context.Context, r slog.Record) error {
	clean := slog.NewRecord(r.Time, r.Level, r.Message, r.PC)
	r.Attrs(func(a slog.Attr) bool {
		clean.AddAttrs(scrub(a))
		return true
	})
	return g.inner.Handle(ctx, clean)
}

func (g guard) WithAttrs(attrs []slog.Attr) slog.Handler {
	clean := make([]slog.Attr, len(attrs))
	for i, a := range attrs {
		clean[i] = scrub(a)
	}
	return guard{g.inner.WithAttrs(clean)}
}

func (g guard) WithGroup(name string) slog.Handler { return guard{g.inner.WithGroup(name)} }

func scrub(a slog.Attr) slog.Attr {
	if forbiddenKeys[strings.ToLower(a.Key)] {
		return slog.String(a.Key, Redacted)
	}
	v := a.Value.Resolve()
	if v.Kind() != slog.KindGroup {
		return slog.Attr{Key: a.Key, Value: v}
	}
	group := v.Group()
	clean := make([]slog.Attr, len(group))
	for i, ga := range group {
		clean[i] = scrub(ga)
	}
	return slog.Attr{Key: a.Key, Value: slog.GroupValue(clean...)}
}
