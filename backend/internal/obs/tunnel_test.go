package obs

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const frontendDSN = "https://pub@o1.ingest.de.sentry.io/43"

func TestBrowserMonitorOffAnswers404(t *testing.T) {
	m, err := NewBrowserMonitor(BrowserMonitorOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, method := range []string{http.MethodGet, http.MethodPost} {
		rec := httptest.NewRecorder()
		m.ServeHTTP(rec, httptest.NewRequest(method, "/api/monitor", strings.NewReader("{}\n")))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d, want 404", method, rec.Code)
		}
	}
}

func TestBrowserMonitorConfig(t *testing.T) {
	m, _ := NewBrowserMonitor(BrowserMonitorOptions{DSN: frontendDSN, Environment: "production", Release: "humai@abc",
		TracesSampleRate: 0.1})
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/monitor", nil))
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got["dsn"] != frontendDSN ||
		got["tunnel"] != "/api/monitor" || got["release"] != "humai@abc" || got["tracesSampleRate"] != 0.1 {
		t.Fatalf("config = %s (%v)", rec.Body, err)
	}
}

// upstream records what the tunnel forwards.
func upstream(t *testing.T, got *[]string, headers *[]http.Header, status int) *http.Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*got = append(*got, r.URL.Path+"\n"+string(b))
		*headers = append(*headers, r.Header.Clone())
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	return &http.Client{Transport: rewriteHost{srv.URL}}
}

// rewriteHost sends every request to the test server, keeping the path.
type rewriteHost struct{ base string }

func (r rewriteHost) RoundTrip(req *http.Request) (*http.Response, error) {
	u := r.base + req.URL.Path
	out, _ := http.NewRequestWithContext(req.Context(), req.Method, u, req.Body)
	out.Header = req.Header
	return http.DefaultTransport.RoundTrip(out)
}

func TestTunnelForwardsScrubbedEnvelope(t *testing.T) {
	var got []string
	var headers []http.Header
	m, _ := NewBrowserMonitor(BrowserMonitorOptions{DSN: frontendDSN, Client: upstream(t, &got, &headers, 200)})

	event := `{"event_id":"e1","message":"said 'meet at 5'","user":{"ip_address":"{{auto}}","id":"u"},` +
		`"request":{"url":"https://humai.example/?mock=bot","headers":{"User-Agent":"UA","Referer":"https://x/?q=1","Cf-Connecting-Ip":"203.0.113.9"}},` +
		`"exception":{"values":[{"type":"SyntaxError","value":"Unexpected token 'h', \"hello there\" is not valid JSON"}]},` +
		`"breadcrumbs":{"values":[{"category":"console","message":"typed hello there"},{"category":"fetch","data":{"url":"/api/stats?x=1","method":"GET","status_code":200,"body":"x"}}]},` +
		`"extra":{"draft":"hello there"}}`
	replay := `{"replay_id":"r"}`
	env := `{"event_id":"e1","dsn":"https://evil@attacker.example/1","trace":{"user_segment":"vip"}}` + "\n" +
		`{"type":"event"}` + "\n" + event + "\n" +
		`{"type":"replay_event","length":` + itoa(len(replay)) + `}` + "\n" + replay + "\n" +
		`{"type":"feedback"}` + "\n" + `{"message":"hello there"}` + "\n"

	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/monitor", strings.NewReader(env)))
	if rec.Code != http.StatusOK || len(got) != 1 {
		t.Fatalf("status %d, forwarded %d", rec.Code, len(got))
	}
	fwd := got[0]
	if !strings.HasPrefix(fwd, "/api/43/envelope/\n") {
		t.Errorf("forwarded to %q", strings.SplitN(fwd, "\n", 2)[0])
	}
	for _, leak := range []string{"hello there", "meet at 5", "203.0.113.9", "evil@attacker", "user_segment",
		"replay", "Referer", "mock=bot", "x=1", `"user"`, "u\"", "console", `"body"`} {
		if strings.Contains(fwd, leak) {
			t.Errorf("forwarded envelope contains %q:\n%s", leak, fwd)
		}
	}
	for _, keep := range []string{frontendDSN, `"User-Agent":"UA"`, `"url":"/api/stats"`, `"SyntaxError"`, `"length":`} {
		if !strings.Contains(fwd, keep) {
			t.Errorf("forwarded envelope lacks %q:\n%s", keep, fwd)
		}
	}
	h := headers[0]
	if h.Get("X-Forwarded-For") != "" || !strings.Contains(h.Get("X-Sentry-Auth"), "sentry_key=pub") ||
		h.Get("Content-Type") != "application/x-sentry-envelope" {
		t.Errorf("upstream headers = %v", h)
	}
}

func TestTunnelDropsEnvelopesWithNothingAllowed(t *testing.T) {
	var got []string
	var headers []http.Header
	m, _ := NewBrowserMonitor(BrowserMonitorOptions{DSN: frontendDSN, Client: upstream(t, &got, &headers, 200)})
	env := `{}` + "\n" + `{"type":"replay_recording","length":3}` + "\n" + "abc" + "\n"
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/monitor", strings.NewReader(env)))
	if rec.Code != http.StatusOK || len(got) != 0 {
		t.Fatalf("status %d, forwarded %d; want 200 and nothing forwarded", rec.Code, len(got))
	}
}

func TestTunnelRejectsBadInput(t *testing.T) {
	var got []string
	var headers []http.Header
	m, _ := NewBrowserMonitor(BrowserMonitorOptions{DSN: frontendDSN, Client: upstream(t, &got, &headers, 200)})
	for name, body := range map[string]string{
		"not json":   "hello\n",
		"too large":  "{}\n" + strings.Repeat("x", tunnelMaxBytes),
		"bad length": `{}` + "\n" + `{"type":"event","length":99999999}` + "\n{}\n",
	} {
		rec := httptest.NewRecorder()
		m.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/monitor", strings.NewReader(body)))
		if rec.Code < 400 {
			t.Errorf("%s: status %d, want an error", name, rec.Code)
		}
	}
	if len(got) != 0 {
		t.Fatalf("forwarded %d envelopes from bad input", len(got))
	}
}

func TestTunnelRateLimit(t *testing.T) {
	var got []string
	var headers []http.Header
	now := time.Unix(0, 0)
	m, _ := NewBrowserMonitor(BrowserMonitorOptions{DSN: frontendDSN, PerMinute: 2, Now: func() time.Time { return now },
		Client: upstream(t, &got, &headers, 200)})
	post := func() int {
		rec := httptest.NewRecorder()
		env := `{}` + "\n" + `{"type":"event"}` + "\n" + `{"message":"x"}` + "\n"
		m.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/monitor", strings.NewReader(env)))
		return rec.Code
	}
	if a, b, c := post(), post(), post(); a != 200 || b != 200 || c != http.StatusTooManyRequests {
		t.Fatalf("statuses %d %d %d, want 200 200 429", a, b, c)
	}
	now = now.Add(time.Minute)
	if post() != 200 {
		t.Fatal("the next minute must allow again")
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestTunnelScrubsSpans(t *testing.T) {
	var got []string
	var headers []http.Header
	m, _ := NewBrowserMonitor(BrowserMonitorOptions{DSN: frontendDSN, Client: upstream(t, &got, &headers, 200)})
	spans := `{"items":[{"name":"GET /api/stats?x=1","attributes":{` +
		`"url.full":{"type":"string","value":"https://humai.example/?mock=bot"},` +
		`"user.ip_address":{"type":"string","value":"203.0.113.9"},"client.address":{"type":"string","value":"203.0.113.9"},` +
		`"document.referrer":{"type":"string","value":"https://elsewhere/?q"},` +
		`"user_agent.original":{"type":"string","value":"UA"},"sentry.op":{"type":"string","value":"pageload"}}}]}`
	env := `{}` + "\n" + `{"type":"span","item_count":1,"content_type":"application/vnd.sentry.items.span.v2+json"}` + "\n" + spans + "\n"
	rec := httptest.NewRecorder()
	m.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/monitor", strings.NewReader(env)))
	if rec.Code != 200 || len(got) != 1 {
		t.Fatalf("status %d, forwarded %d", rec.Code, len(got))
	}
	for _, leak := range []string{"203.0.113.9", "mock=bot", "x=1", "elsewhere"} {
		if strings.Contains(got[0], leak) {
			t.Errorf("forwarded spans contain %q:\n%s", leak, got[0])
		}
	}
	for _, keep := range []string{`"GET /api/stats"`, `"https://humai.example/"`, `"UA"`, `"pageload"`, `"item_count":1`} {
		if !strings.Contains(got[0], keep) {
			t.Errorf("forwarded spans lack %s:\n%s", keep, got[0])
		}
	}
}
