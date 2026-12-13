package obs

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

const playerText = "hello this is what the player typed"

type textValuer struct{}

func (textValuer) LogValue() slog.Value {
	return slog.GroupValue(slog.String("text", playerText), slog.Int("len", len(playerText)))
}

// TestNoPlayerTextInLogs is the log guard from BE-02: every way an attribute named like player text can reach the
// logger must come out redacted, and other attributes must pass through untouched.
func TestNoPlayerTextInLogs(t *testing.T) {
	cases := []struct {
		name string
		log  func(l *slog.Logger)
	}{
		{"top-level text", func(l *slog.Logger) { l.Info("relay", "text", playerText) }},
		{"top-level message", func(l *slog.Logger) { l.Warn("relay", slog.String("message", playerText)) }},
		{"mixed case", func(l *slog.Logger) { l.Error("relay", "Text", playerText, "MESSAGE", playerText) }},
		{"content and body", func(l *slog.Logger) { l.Info("relay", "content", playerText, "body", playerText) }},
		{"non-string value", func(l *slog.Logger) { l.Info("relay", "text", []byte(playerText)) }},
		{"nested group", func(l *slog.Logger) {
			l.Info("relay", slog.Group("chat", slog.Group("last", slog.String("text", playerText))))
		}},
		{"With attrs", func(l *slog.Logger) { l.With("message", playerText).Info("relay") }},
		{"WithGroup", func(l *slog.Logger) { l.WithGroup("room").Info("relay", "text", playerText) }},
		{"LogValuer", func(l *slog.Logger) { l.Info("relay", "event", textValuer{}) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			tc.log(NewLogger(&buf, slog.LevelDebug))
			if strings.Contains(buf.String(), "player typed") {
				t.Fatalf("player text reached the log: %s", buf.String())
			}
			if !strings.Contains(buf.String(), Redacted) {
				t.Fatalf("expected %q in %s", Redacted, buf.String())
			}
			var line map[string]any
			if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
				t.Fatalf("not one JSON line: %v: %s", err, buf.String())
			}
		})
	}
}

func TestGuardKeepsOtherAttributes(t *testing.T) {
	var buf bytes.Buffer
	NewLogger(&buf, slog.LevelInfo).Info("round ended", "roomId", "r1", slog.Group("seat", slog.Int("messages", 3)))
	var line map[string]any
	if err := json.Unmarshal(buf.Bytes(), &line); err != nil {
		t.Fatal(err)
	}
	if line["msg"] != "round ended" || line["roomId"] != "r1" || line["seat"].(map[string]any)["messages"] != 3.0 {
		t.Fatalf("attributes changed: %s", buf.String())
	}
}

func TestLevel(t *testing.T) {
	var buf bytes.Buffer
	l := NewLogger(&buf, slog.LevelWarn)
	l.Info("hidden")
	if buf.Len() != 0 {
		t.Fatalf("info logged at warn level: %s", buf.String())
	}
}
