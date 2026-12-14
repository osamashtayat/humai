package obs

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/getsentry/sentry-go"
)

// Limits of the browser tunnel. An envelope with an error and its breadcrumbs is a few tens of KB.
const (
	tunnelMaxBytes       = 512 << 10
	tunnelDefaultPerMin  = 120
	tunnelForwardTimeout = 5 * time.Second
)

// BrowserMonitorOptions configures the browser's error tracking endpoint (OPS-12).
type BrowserMonitorOptions struct {
	DSN              string // the frontend project's DSN; empty: every request gets 404 and the SPA doesn't load Sentry
	Environment      string
	Release          string
	TracesSampleRate float64
	// PerMinute caps forwarded envelopes for the whole server, so a script can't burn the Sentry quota. Default 120.
	PerMinute int
	Client    *http.Client // default: a client with a 5 s timeout
	Logger    *slog.Logger
	Now       func() time.Time
}

// BrowserMonitor serves /api/monitor. GET returns the SPA's Sentry settings (404 when off). POST is a Sentry tunnel
// (https://docs.sentry.io/platforms/javascript/troubleshooting/#using-the-tunnel-option): the browser sends its
// envelopes here, same origin, and the server forwards them to the configured project. So the player's browser never
// connects to Sentry (its IP stays with us, and the CSP stays 'self'), and the server drops item types that could
// carry player text (replays, attachments, feedback, profiles) and scrubs the rest before forwarding.
type BrowserMonitor struct {
	opts     BrowserMonitorOptions
	dsn      *sentry.Dsn
	endpoint string

	mu          sync.Mutex
	windowStart time.Time
	inWindow    int
}

// NewBrowserMonitor validates the DSN. A zero DSN gives a monitor that answers 404.
func NewBrowserMonitor(opts BrowserMonitorOptions) (*BrowserMonitor, error) {
	if opts.PerMinute <= 0 {
		opts.PerMinute = tunnelDefaultPerMin
	}
	if opts.Client == nil {
		opts.Client = &http.Client{Timeout: tunnelForwardTimeout}
	}
	if opts.Logger == nil {
		opts.Logger = slog.New(slog.DiscardHandler)
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	m := &BrowserMonitor{opts: opts}
	if opts.DSN == "" {
		return m, nil
	}
	dsn, err := sentry.NewDsn(opts.DSN)
	if err != nil {
		return nil, errors.New("sentry frontend DSN does not parse") // without the DSN itself
	}
	m.dsn, m.endpoint = dsn, dsn.GetAPIURL().String()
	return m, nil
}

// Enabled reports whether the tunnel forwards anything.
func (m *BrowserMonitor) Enabled() bool { return m.dsn != nil }

func (m *BrowserMonitor) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if !m.Enabled() {
		http.NotFound(w, r)
		return
	}
	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"dsn":              m.opts.DSN, // a DSN's key is public by design; the browser needs it for the envelope
			"tunnel":           "/api/monitor",
			"environment":      m.opts.Environment,
			"release":          m.opts.Release,
			"tracesSampleRate": m.opts.TracesSampleRate,
		})
	case http.MethodPost:
		m.forward(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (m *BrowserMonitor) forward(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, tunnelMaxBytes))
	if err != nil {
		http.Error(w, "envelope too large", http.StatusRequestEntityTooLarge)
		return
	}
	out, err := m.rewrite(body)
	if err != nil {
		http.Error(w, "bad envelope", http.StatusBadRequest)
		return
	}
	if out == nil { // nothing left after filtering
		w.WriteHeader(http.StatusOK)
		return
	}
	if !m.allow() {
		http.Error(w, "too many envelopes", http.StatusTooManyRequests)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), tunnelForwardTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.endpoint, bytes.NewReader(out))
	if err != nil {
		http.Error(w, "tunnel error", http.StatusInternalServerError)
		return
	}
	// Only these headers: nothing from the player's request (no X-Forwarded-For, no User-Agent of theirs).
	req.Header.Set("Content-Type", "application/x-sentry-envelope")
	req.Header.Set("X-Sentry-Auth", "Sentry sentry_version=7, sentry_client=humai-tunnel/1, sentry_key="+m.dsn.GetPublicKey())
	resp, err := m.opts.Client.Do(req)
	if err != nil {
		m.opts.Logger.Warn("sentry tunnel: forward failed", "err", err)
		http.Error(w, "upstream error", http.StatusBadGateway)
		return
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests {
		w.WriteHeader(http.StatusTooManyRequests) // the SDK backs off
		return
	}
	w.WriteHeader(http.StatusOK)
}

// allow is a fixed one-minute window for the whole server.
func (m *BrowserMonitor) allow() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.opts.Now()
	if now.Sub(m.windowStart) >= time.Minute {
		m.windowStart, m.inWindow = now, 0
	}
	if m.inWindow >= m.opts.PerMinute {
		return false
	}
	m.inWindow++
	return true
}

// tunnelItemType reports whether an envelope item is forwarded. "span" is how SDK 11 sends traces (span streaming). Everything else (replay_event, replay_recording, attachment,
// feedback, profile, user_report, check_in…) is dropped: those can carry what's on screen or typed text.
func tunnelItemType(t string) bool {
	switch t {
	case "event", "transaction", "span", "log", "session", "sessions", "client_report":
		return true
	}
	return false
}

// rewrite parses an envelope, replaces its DSN with the configured one (so the tunnel can't be pointed at another
// project), keeps the allowed items and scrubs them. It returns nil when no item is left.
func (m *BrowserMonitor) rewrite(body []byte) ([]byte, error) {
	rd := bufio.NewReader(bytes.NewReader(body))
	headerLine, err := readLine(rd)
	if err != nil {
		return nil, err
	}
	var header map[string]any
	if err := json.Unmarshal(headerLine, &header); err != nil {
		return nil, fmt.Errorf("envelope header: %w", err)
	}
	header["dsn"] = m.opts.DSN
	if dsc, ok := header["trace"].(map[string]any); ok { // dynamic sampling context: keep the trace, not the user
		for _, k := range []string{"user_id", "user_segment", "replay_id", "transaction"} {
			delete(dsc, k)
		}
	}
	var out bytes.Buffer
	if err := json.NewEncoder(&out).Encode(header); err != nil {
		return nil, err
	}
	items := 0
	for {
		line, err := readLine(rd)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var ih map[string]any
		if err := json.Unmarshal(line, &ih); err != nil {
			return nil, fmt.Errorf("item header: %w", err)
		}
		var payload []byte
		if n, ok := ih["length"].(float64); ok {
			if n < 0 || int(n) > tunnelMaxBytes {
				return nil, errors.New("item length out of range")
			}
			payload = make([]byte, int(n))
			if _, err := io.ReadFull(rd, payload); err != nil {
				return nil, fmt.Errorf("item payload: %w", err)
			}
			_, _ = rd.ReadByte() // the newline after a sized payload, if any
		} else {
			payload, err = readLine(rd)
			if err != nil && !errors.Is(err, io.EOF) {
				return nil, err
			}
		}
		typ, _ := ih["type"].(string)
		if !tunnelItemType(typ) {
			continue
		}
		clean, err := scrubItem(typ, payload)
		if err != nil {
			continue // drop what we can't scrub
		}
		ih["length"] = len(clean)
		if err := json.NewEncoder(&out).Encode(ih); err != nil {
			return nil, err
		}
		out.Write(clean)
		out.WriteByte('\n')
		items++
	}
	if items == 0 {
		return nil, nil
	}
	return out.Bytes(), nil
}

// readLine reads up to the next newline, without it. io.EOF only when nothing was read.
func readLine(rd *bufio.Reader) ([]byte, error) {
	line, err := rd.ReadBytes('\n')
	if len(line) > 0 {
		return bytes.TrimSuffix(line, []byte("\n")), nil
	}
	return nil, err
}

// scrubItem removes personal data from a browser item, whatever the SDK put in: the user, every request header but
// User-Agent, cookies, bodies and query strings, IP addresses, and quoted strings in messages.
func scrubItem(typ string, payload []byte) ([]byte, error) {
	switch typ {
	case "client_report":
		return payload, nil // counts of dropped events only
	}
	var v map[string]any
	if err := json.Unmarshal(payload, &v); err != nil {
		return nil, err
	}
	switch typ {
	case "event", "transaction":
		scrubBrowserEvent(v)
	case "log", "span":
		if items, ok := v["items"].([]any); ok {
			for _, it := range items {
				if l, ok := it.(map[string]any); ok {
					if b, ok := l["body"].(string); ok {
						l["body"] = RedactQuoted(b)
					}
					if n, ok := l["name"].(string); ok {
						l["name"] = cutQuery(RedactQuoted(n)) // span names can be "GET /path?query"
					}
					if attrs, ok := l["attributes"].(map[string]any); ok {
						scrubAttributes(attrs)
					}
				}
			}
		}
	case "session", "sessions":
		delete(v, "did")
		if attrs, ok := v["attrs"].(map[string]any); ok {
			delete(attrs, "ip_address")
		}
	}
	return json.Marshal(v)
}

// scrubAttributes cleans log and span attributes ({"type":…,"value":…} each): no user or client address fields,
// no referrer, no query strings in URLs, no quoted text in strings. user_agent.original stays (it isn't user.*).
func scrubAttributes(attrs map[string]any) {
	for k, a := range attrs {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "user.") || strings.HasPrefix(lk, "client.") ||
			strings.Contains(lk, "ip_address") || strings.HasSuffix(lk, ".query") || strings.Contains(lk, "referrer") ||
			strings.Contains(lk, "referer") {
			delete(attrs, k)
			continue
		}
		am, ok := a.(map[string]any)
		if !ok {
			continue
		}
		if s, ok := am["value"].(string); ok {
			s = RedactQuoted(s)
			if strings.Contains(lk, "url") || strings.Contains(lk, "uri") || strings.Contains(lk, "route") {
				s = cutQuery(s)
			}
			am["value"] = s
		}
	}
}

// cutQuery drops everything from the first ? or #, for strings that may or may not be URLs.
func cutQuery(s string) string {
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		return s[:i]
	}
	return s
}

func scrubBrowserEvent(v map[string]any) {
	delete(v, "user")
	delete(v, "server_name")
	if req, ok := v["request"].(map[string]any); ok {
		clean := map[string]any{}
		if u, ok := req["url"].(string); ok {
			clean["url"] = StripQuery(u)
		}
		if h, ok := req["headers"].(map[string]any); ok {
			for k, val := range h {
				if strings.EqualFold(k, "User-Agent") {
					clean["headers"] = map[string]any{"User-Agent": val}
				}
			}
		}
		v["request"] = clean
	}
	if m, ok := v["message"].(string); ok {
		v["message"] = RedactQuoted(m)
	}
	if m, ok := v["message"].(map[string]any); ok {
		for _, k := range []string{"message", "formatted"} {
			if s, ok := m[k].(string); ok {
				m[k] = RedactQuoted(s)
			}
		}
		delete(m, "params")
	}
	if ex, ok := v["exception"].(map[string]any); ok {
		if values, ok := ex["values"].([]any); ok {
			for _, e := range values {
				if e, ok := e.(map[string]any); ok {
					if s, ok := e["value"].(string); ok {
						e["value"] = RedactQuoted(s)
					}
				}
			}
		}
	}
	if bc, ok := v["breadcrumbs"].(map[string]any); ok {
		if values, ok := bc["values"].([]any); ok {
			v["breadcrumbs"] = map[string]any{"values": scrubBreadcrumbs(values)}
		}
	} else if values, ok := v["breadcrumbs"].([]any); ok {
		v["breadcrumbs"] = scrubBreadcrumbs(values)
	}
	delete(v, "extra")
}

// scrubBreadcrumbs drops console breadcrumbs, redacts messages and keeps only URL-free data (minus queries).
func scrubBreadcrumbs(values []any) []any {
	out := values[:0]
	for _, b := range values {
		bm, ok := b.(map[string]any)
		if !ok || bm["category"] == "console" {
			continue
		}
		if s, ok := bm["message"].(string); ok {
			bm["message"] = RedactQuoted(s)
		}
		if data, ok := bm["data"].(map[string]any); ok {
			clean := map[string]any{}
			for _, k := range []string{"method", "status_code"} {
				if val, ok := data[k]; ok {
					clean[k] = val
				}
			}
			for _, k := range []string{"url", "from", "to"} {
				if s, ok := data[k].(string); ok {
					clean[k] = StripQuery(s)
				}
			}
			bm["data"] = clean
		}
		out = append(out, bm)
	}
	return out
}
