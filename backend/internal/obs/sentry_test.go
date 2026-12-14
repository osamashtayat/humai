package obs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"
)

const chatText = "meet me at 5 my number is 0790000000"

func TestRedactQuoted(t *testing.T) {
	for in, want := range map[string]string{
		`invalid character 'h' looking for beginning of value`:  `invalid character "[redacted]" looking for beginning of value`,
		`Unexpected token 'h', "hello there" is not valid JSON`: `Unexpected token "[redacted]", "[redacted]" is not valid JSON`,
		`bad value "a \"quoted\" word"`:                         `bad value "[redacted]"`,
		"no quotes here":                                        "no quotes here",
	} {
		if got := RedactQuoted(in); got != want {
			t.Errorf("RedactQuoted(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStripQuery(t *testing.T) {
	if got := StripQuery("https://u:p@humai.example/api/stats?x=1#y"); got != "https://humai.example/api/stats" {
		t.Fatalf("StripQuery = %q", got)
	}
}

func TestDisabledSentryIsANoOp(t *testing.T) {
	s, err := StartSentry(SentryOptions{})
	if err != nil || s.Enabled() || s.LogHandler() != nil {
		t.Fatalf("StartSentry without a DSN = %v, %v; want a disabled client", s, err)
	}
	var nilS *Sentry
	if nilS.Enabled() || nilS.Flush(context.Background()) != nil {
		t.Fatal("a nil *Sentry must be disabled")
	}
}

// The whole server path: an error log becomes a Sentry issue with no player text, no quoted strings, no user and a
// generic server name, and the JSON log still gets the line (its own rules are unchanged).
func TestErrorLogBecomesScrubbedIssue(t *testing.T) {
	tr := &sentry.MockTransport{}
	s, err := StartSentry(SentryOptions{DSN: "https://key@o1.ingest.de.sentry.io/42", Environment: "test",
		Release: "humai@test", Transport: tr})
	if err != nil {
		t.Fatal(err)
	}
	defer sentry.CurrentHub().BindClient(nil)
	var out bytes.Buffer
	logger := NewLogger(&out, slog.LevelInfo, s.LogHandler()).With("room", "r1")
	sentry.ConfigureScope(func(sc *sentry.Scope) { sc.SetUser(sentry.User{IPAddress: "203.0.113.9", ID: "x"}) })
	defer sentry.ConfigureScope(func(sc *sentry.Scope) { sc.SetUser(sentry.User{}) })

	logger.Error("relay failed", "text", chatText,
		"err", fmt.Errorf("decode %q: %w", chatText, errors.New("boom")), "seat", 2)
	logger.Debug("not sent", "seat", 1)
	if err := s.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}

	var issues []*sentry.Event
	var logs []sentry.Log
	for _, e := range tr.Events() {
		switch e.Type {
		case "":
			issues = append(issues, e)
		case "log":
			logs = append(logs, e.Logs...)
		}
	}
	if len(logs) != 1 || logs[0].Body != "relay failed" {
		t.Fatalf("logs = %+v, want the one error line (debug is under LOG_LEVEL)", logs)
	}
	if raw, _ := json.Marshal(logs); strings.Contains(string(raw), "0790000000") || !strings.Contains(string(raw), "[redacted]") {
		t.Fatalf("log leaks player text: %s", raw)
	}
	if len(issues) != 1 {
		t.Fatalf("got %d issues, want 1", len(issues))
	}
	e := issues[0]
	raw, _ := json.Marshal(e)
	if strings.Contains(string(raw), "0790000000") || strings.Contains(string(raw), "203.0.113.9") {
		t.Fatalf("event leaks player text or an IP: %s", raw)
	}
	if e.Message != "relay failed" || e.ServerName != SentryServerName || e.Release != "humai@test" {
		t.Errorf("message %q, server %q, release %q", e.Message, e.ServerName, e.Release)
	}
	if len(e.Exception) == 0 || !strings.Contains(e.Exception[len(e.Exception)-1].Value, `decode "[redacted]"`) {
		t.Errorf("exception = %+v, want the error with its quoted text redacted", e.Exception)
	}
	log := e.Contexts["log"]
	if log["text"] != Redacted || log["room"] != "r1" || log["seat"] != "2" {
		t.Errorf("log context = %v", log)
	}
	if e.User.IPAddress != "" || e.User.ID != "" {
		t.Errorf("user = %+v, want empty", e.User)
	}
	if !strings.Contains(out.String(), `"msg":"relay failed"`) || strings.Contains(out.String(), "not sent") {
		t.Errorf("JSON log line = %s", out.String())
	}
}

func TestScrubEventRequest(t *testing.T) {
	e := scrubEvent(&sentry.Event{Request: &sentry.Request{Method: "GET", URL: "https://h/api/stats?a=b",
		Headers: map[string]string{"Cf-Connecting-Ip": "203.0.113.9"}, Data: chatText, Cookies: "c=1",
		Env: map[string]string{"REMOTE_ADDR": "203.0.113.9"}}})
	if r := e.Request; r.Method != "GET" || r.URL != "https://h/api/stats" || r.Headers != nil || r.Data != "" ||
		r.Cookies != "" || r.Env != nil || r.QueryString != "" {
		t.Fatalf("request = %+v", e.Request)
	}
}
