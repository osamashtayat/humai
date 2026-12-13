package openaicompat

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/goleak"

	"github.com/osamashtayat/humai/backend/internal/ai"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

var deepseek = ai.ModelSpec{ID: "deepseek", Provider: ai.ProviderOpenRouter, Model: "deepseek/deepseek-v4.1-flash",
	Weight: 1, ReasoningEffort: "none", ProviderOrder: []string{"deepinfra/fp8", "fireworks"}, AllowFallbacks: true,
	DataCollection: "deny", InPerM: 0.1, OutPerM: 0.4}

var req = ai.Request{
	System:  ai.System{Static: "STATIC", Persona: "PERSONA"},
	History: []ai.Turn{{Role: ai.Bot, Text: "hey"}, {Role: ai.Player, Text: "hi"}},
	Session: "room-1",
}

const okBody = `{"provider":"DeepInfra","choices":[{"finish_reason":"stop","message":{"content":"nah\nwhy"}}],
"usage":{"prompt_tokens":1200,"completion_tokens":6,"cost":0.00012,"prompt_tokens_details":{"cached_tokens":1000}}}`

func server(t *testing.T, status int, body string, seen *map[string]any, auth *string) *Provider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/chat/completions" {
			t.Errorf("path %s", r.URL.Path)
		}
		if auth != nil {
			*auth = r.Header.Get("Authorization")
		}
		if seen != nil {
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, seen); err != nil {
				t.Errorf("request body is not JSON: %v", err)
			}
		}
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return New("test-key", srv.URL, srv.Client())
}

func TestRequestBody(t *testing.T) {
	var seen map[string]any
	var auth string
	reply, err := server(t, 200, okBody, &seen, &auth).Complete(context.Background(), deepseek, req)
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer test-key" {
		t.Errorf("auth header %q", auth)
	}
	got, _ := json.Marshal(map[string]any{"reasoning": seen["reasoning"], "provider": seen["provider"],
		"usage": seen["usage"], "max_tokens": seen["max_tokens"], "user": seen["user"]}, json.Deterministic(true))
	want := `{"max_tokens":120,"provider":{"allow_fallbacks":true,"data_collection":"deny","order":["deepinfra/fp8","fireworks"]},` +
		`"reasoning":{"effort":"none"},"usage":{"include":true},"user":"room-1"}`
	if string(got) != want {
		t.Errorf("body\n got %s\nwant %s", got, want)
	}
	for _, k := range []string{"temperature", "top_p"} {
		if _, ok := seen[k]; ok {
			t.Errorf("%s sent", k)
		}
	}
	msgs, _ := seen["messages"].([]any)
	roles := []string{}
	for _, m := range msgs {
		roles = append(roles, m.(map[string]any)["role"].(string))
	}
	// System first; a history that opens with the bot gets the opener note so it never starts on "assistant".
	if strings.Join(roles, ",") != "system,user,assistant,user" {
		t.Errorf("roles %v", roles)
	}
	if c := msgs[0].(map[string]any)["content"].(string); !strings.HasPrefix(c, "STATIC") || !strings.HasSuffix(c, "PERSONA") {
		t.Errorf("system message %q: static part must come first for the prefix cache", c)
	}

	if strings.Join(reply.Bubbles, "|") != "nah|why" || reply.ServedBy != "DeepInfra" {
		t.Errorf("reply %+v", reply)
	}
	if reply.Usage.CostUSD != 0.00012 || reply.Usage.CacheReadTokens != 1000 {
		t.Errorf("usage %+v", reply.Usage)
	}
}

func TestStatusMapping(t *testing.T) {
	for _, tc := range []struct {
		status int
		body   string
		want   error
	}{
		{429, `{}`, ai.ErrUnavailable},
		{502, `{}`, ai.ErrUnavailable},
		{402, `{}`, ai.ErrUnavailable},
		{400, `{}`, ai.ErrBadRequest},
		{200, `{"error":{"code":503}}`, ai.ErrUnavailable}, // upstream failure reported inside a 200
		{200, `{"error":{"code":400}}`, ai.ErrBadRequest},
		{200, `not json`, ai.ErrInvalidOutput},
		{200, `{"choices":[]}`, ai.ErrInvalidOutput},
		{200, `{"choices":[{"message":{"content":null}}]}`, ai.ErrInvalidOutput},
		{200, `{"choices":[{"message":{"content":"   "}}]}`, ai.ErrInvalidOutput},
	} {
		_, err := server(t, tc.status, tc.body, nil, nil).Complete(context.Background(), deepseek, req)
		if !errors.Is(err, tc.want) {
			t.Errorf("%d %s: err = %v, want %v", tc.status, tc.body, err, tc.want)
		}
	}
}

func TestCostFallsBackToPrices(t *testing.T) {
	body := strings.Replace(okBody, `"cost":0.00012,`, ``, 1)
	reply, err := server(t, 200, body, nil, nil).Complete(context.Background(), deepseek, req)
	if err != nil {
		t.Fatal(err)
	}
	if want := (1200*0.1 + 6*0.4) / 1e6; reply.Usage.CostUSD < want*0.999 || reply.Usage.CostUSD > want*1.001 {
		t.Errorf("cost %v, want %v", reply.Usage.CostUSD, want)
	}
}

func TestCancelAbortsCall(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := New("k", srv.URL, srv.Client()).Complete(ctx, deepseek, req)
	if !errors.Is(err, ai.ErrUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("call outlived its context")
	}
}
