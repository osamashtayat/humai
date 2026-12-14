package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/osamashtayat/humai/backend/internal/config"
)

func TestMain(m *testing.M) {
	if os.Getenv("HUMAI_TEST_MAIN") == "1" { // child process of TestSIGTERM: run the real server, skip leak checks
		os.Exit(m.Run())
	}
	goleak.VerifyTestMain(m)
}

func testConfig(grace time.Duration) config.Config {
	cfg, err := config.Load(func(string) string { return "" })
	if err != nil {
		panic(err)
	}
	cfg.ShutdownGrace = grace
	return cfg
}

func startServer(t *testing.T, s *server) (url string, cancel context.CancelFunc, done <-chan error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	errc := make(chan error, 1)
	go func() { errc <- s.serve(ctx, ln) }()
	t.Cleanup(cancel)
	return "http://" + ln.Addr().String(), cancel, errc
}

func health(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url + "/healthz")
	if err != nil {
		t.Fatalf("GET /healthz: %v", err)
	}
	defer resp.Body.Close()
	var body struct{ Status string }
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, body.Status
}

func TestHealthz(t *testing.T) {
	url, _, _ := startServer(t, newServer(testConfig(time.Second), slog.New(slog.DiscardHandler)))
	if code, status := health(t, url); code != 200 || status != "ok" {
		t.Fatalf("healthz = %d %q, want 200 ok", code, status)
	}
	resp, err := http.Post(url+"/healthz", "text/plain", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST /healthz = %d, want 405", resp.StatusCode)
	}
}

// TestShutdownOrder checks plan §3.5: stop admitting, drain while still serving (healthz says draining), close HTTP,
// then flush, and a clean exit.
func TestShutdownOrder(t *testing.T) {
	s := newServer(testConfig(5*time.Second), slog.New(slog.DiscardHandler))
	var mu sync.Mutex
	var order []string
	record := func(name string) { mu.Lock(); order = append(order, name); mu.Unlock() }

	url := ""
	s.onStopAdmitting("matchmaker", func(context.Context) error { record("stop"); return nil })
	s.onDrain("rooms", func(context.Context) error {
		// Players can still reach the server (to resume) while rooms drain, and the proxy is told to stop routing.
		// This runs on the serve goroutine, so report with Errorf, never Fatal.
		resp, err := http.Get(url + "/healthz")
		if err != nil {
			t.Errorf("GET /healthz while draining: %v", err)
		} else {
			resp.Body.Close()
			if resp.StatusCode != http.StatusServiceUnavailable {
				t.Errorf("healthz while draining = %d, want 503", resp.StatusCode)
			}
		}
		record("drain")
		return nil
	})
	s.onFlush("analytics", func(context.Context) error {
		if _, err := http.Get(url + "/healthz"); err == nil {
			t.Error("listener still open during flush")
		}
		record("flush")
		return nil
	})

	u, cancel, done := startServer(t, s)
	url = u
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve returned %v, want nil", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("shutdown did not finish")
	}
	if want := []string{"stop", "drain", "flush"}; !slices.Equal(order, want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
}

// TestShutdownGraceBoundsDrain: a room that never finishes is cut off at SHUTDOWN_GRACE, and the error is reported.
func TestShutdownGraceBoundsDrain(t *testing.T) {
	s := newServer(testConfig(50*time.Millisecond), slog.New(slog.DiscardHandler))
	s.onDrain("rooms", func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	flushed := false
	s.onFlush("analytics", func(context.Context) error { flushed = true; return nil })

	_, cancel, done := startServer(t, s)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) || !strings.Contains(err.Error(), "rooms") {
			t.Fatalf("serve returned %v, want the drain deadline naming rooms", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("drain was not bounded by the grace")
	}
	if !flushed {
		t.Fatal("flush skipped after a failed drain")
	}
}

func TestRunFailsFastOnBadConfig(t *testing.T) {
	err := run(context.Background(), func(k string) string {
		if k == config.KeyShutdownGrace {
			return "soon"
		}
		return ""
	}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), config.KeyShutdownGrace) {
		t.Fatalf("run = %v, want an error naming %s", err, config.KeyShutdownGrace)
	}
}

func TestRunRejectsBadModels(t *testing.T) {
	for _, raw := range []string{`not json`, `[{"id":"h","provider":"anthropic","model":"claude-haiku-5-5","weight":1}]`} {
		err := run(context.Background(), func(k string) string {
			if k == config.KeyAIModels {
				return raw
			}
			return ""
		}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), config.KeyAIModels) {
			t.Fatalf("%s: run = %v, want an error naming %s", raw, err, config.KeyAIModels)
		}
	}
}

// Live with only the OpenRouter key is fine for the default model, but an Anthropic model in AI_MODELS needs its key.
func TestRunNeedsTheKeyOfEveryModel(t *testing.T) {
	env := map[string]string{
		config.KeyAIProvider:       "live",
		config.KeyOpenRouterAPIKey: "o",
		config.KeyAIModels:         `[{"id":"h","provider":"anthropic","model":"claude-haiku-5-5","weight":1,"thinking":"disabled"}]`,
	}
	err := run(context.Background(), func(k string) string { return env[k] }, io.Discard)
	if err == nil || !strings.Contains(err.Error(), config.KeyAnthropicAPIKey) {
		t.Fatalf("run = %v, want an error naming %s", err, config.KeyAnthropicAPIKey)
	}
}

func TestRunRejectsBadPromptWeights(t *testing.T) {
	err := run(context.Background(), func(k string) string {
		if k == config.KeyPromptWeights {
			return "partner.v99=1"
		}
		return ""
	}, io.Discard)
	if err == nil || !strings.Contains(err.Error(), config.KeyPromptWeights) {
		t.Fatalf("run = %v, want an error naming %s", err, config.KeyPromptWeights)
	}
}

// TestSIGTERM runs the real main in a child process: it starts with defaults (address overridden to a free port),
// serves /healthz, and exits 0 on SIGTERM.
func TestSIGTERM(t *testing.T) {
	if os.Getenv("HUMAI_TEST_MAIN") == "1" {
		main()
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestSIGTERM$")
	cmd.Env = append(os.Environ(), "HUMAI_TEST_MAIN=1", "HTTP_ADDR=127.0.0.1:0", "SHUTDOWN_GRACE=1s",
		"METRICS_ADDR=127.0.0.1:0", "ANALYTICS_DB="+filepath.Join(t.TempDir(), "analytics.db"),
		"OWNER_TOKEN="+ownerToken, "OWNER_TIMEZONE=Asia/Amman")
	var stderr strings.Builder
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })

	lines := bufio.NewScanner(stdout)
	var addr, admin string
	for addr == "" && lines.Scan() {
		var line struct {
			Msg, Addr string
			Pprof     bool
		}
		if json.Unmarshal(lines.Bytes(), &line) != nil {
			continue
		}
		switch line.Msg {
		case "server starting":
			addr = line.Addr
		case "admin listener":
			admin = line.Addr
			if !line.Pprof {
				t.Error("pprof should be on for a loopback admin address")
			}
		}
	}
	if addr == "" || admin == "" {
		t.Fatalf("no 'server starting' / 'admin listener' log lines with addresses (%q, %q)", addr, admin)
	}
	go func() { _, _ = io.Copy(io.Discard, stdout) }()

	if code, _ := health(t, "http://"+addr); code != 200 {
		t.Fatalf("healthz = %d", code)
	}
	resp, err := http.Get("http://" + admin + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "humai_draining 0") || !strings.Contains(string(body), "humai_connections_open 0") || !strings.Contains(string(body), "humai_analytics_dropped_total 0") || !strings.Contains(string(body), "go_goroutines ") ||
		!strings.Contains(string(body), `humai_llm_calls_total{model="deepseek-v4.1-flash"} 0`) {
		t.Fatalf("/metrics = %d:\n%s", resp.StatusCode, body)
	}
	for _, path := range []string{"/metrics", "/debug/pprof/"} {
		resp, err := http.Get("http://" + addr + path)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body) // read to the end so the connection goes idle, not half-used
		resp.Body.Close()
		if resp.StatusCode != 404 {
			t.Fatalf("%s on the public port = %d, want 404", path, resp.StatusCode)
		}
	}
	checkOwnerPage(t, "http://"+addr)
	http.DefaultClient.CloseIdleConnections()
	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("server exited with %v, want 0; stderr: %s", err, stderr.String())
		}
	case <-time.After(10 * time.Second):
		t.Fatal("server did not exit after SIGTERM")
	}
}

const ownerToken = "0123456789abcdef0123456789abcdef0123456789abcdef"

// checkOwnerPage: on the real mux, the owner page answers strangers exactly like a path that doesn't exist (no 405, no
// extra header), and the token path opens it (BE-27).
func checkOwnerPage(t *testing.T, base string) {
	t.Helper()
	noRedirect := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(method, path, cookie string) (*http.Response, string) {
		t.Helper()
		req, _ := http.NewRequest(method, base+path, nil)
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		resp, err := noRedirect.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		resp.Header.Del("Date")
		return resp, string(body)
	}
	for _, method := range []string{"GET", "POST", "PUT"} {
		want, wantBody := get(method, "/api/no-such-route", "")
		for _, path := range []string{"/api/owner", "/api/owner/", "/api/owner/wrong-token"} {
			got, body := get(method, path, "")
			if got.StatusCode != want.StatusCode || body != wantBody || fmt.Sprint(got.Header) != fmt.Sprint(want.Header) {
				t.Errorf("%s %s = %d %v %q, want %d %v %q", method, path, got.StatusCode, got.Header, body,
					want.StatusCode, want.Header, wantBody)
			}
		}
	}
	resp, _ := get("GET", "/api/owner/"+ownerToken, "")
	cookies := resp.Cookies()
	if resp.StatusCode != http.StatusSeeOther || len(cookies) != 1 {
		t.Fatalf("token path = %d %v", resp.StatusCode, cookies)
	}
	resp, body := get("GET", "/api/owner", cookies[0].Name+"="+cookies[0].Value)
	if resp.StatusCode != 200 || !strings.Contains(body, "players on the site") || !strings.Contains(body, "Asia/Amman") {
		t.Fatalf("owner page = %d %s", resp.StatusCode, body)
	}
}
