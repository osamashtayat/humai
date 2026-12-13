package anthropic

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

var haiku = ai.ModelSpec{ID: "haiku", Provider: ai.ProviderAnthropic, Model: "claude-haiku-5-5", Weight: 1,
	Thinking: "disabled", InPerM: 1, OutPerM: 5, CacheReadPerM: 0.1, CacheWritePerM: 1.25}

var req = ai.Request{
	System:  ai.System{Static: "STATIC RULES", Persona: "PERSONA"},
	History: []ai.Turn{{Role: ai.Player, Text: "hi"}, {Role: ai.Player, Text: "are you a bot"}},
	Session: "room-1",
}

const okBody = `{"id":"msg_1","type":"message","role":"assistant","model":"claude-haiku-5-5",
"content":[{"type":"text","text":"lol no\nare you"}],"stop_reason":"end_turn",
"usage":{"input_tokens":300,"output_tokens":8,"cache_read_input_tokens":1000,"cache_creation_input_tokens":0}}`

func server(t *testing.T, status int, body string, seen *map[string]any) *Provider {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if seen != nil {
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, seen); err != nil {
				t.Errorf("request body is not JSON: %v", err)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return New("test-key", srv.URL, srv.Client())
}

// The request body is the contract with the API: thinking disabled, cache_control on the static block only,
// no sampling parameters, the 120-token cap, and the player's grouped turns as one user message.
func TestRequestBody(t *testing.T) {
	var seen map[string]any
	p := server(t, 200, okBody, &seen)
	reply, err := p.Complete(context.Background(), haiku, req)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := json.Marshal(seen["thinking"]); string(got) != `{"type":"disabled"}` {
		t.Errorf("thinking = %s", got)
	}
	if seen["max_tokens"] != float64(ai.DefaultMaxOut) || seen["model"] != "claude-haiku-5-5" {
		t.Errorf("max_tokens %v model %v", seen["max_tokens"], seen["model"])
	}
	for _, k := range []string{"temperature", "top_p", "top_k"} {
		if _, ok := seen[k]; ok {
			t.Errorf("%s sent; Haiku 5.5 rejects it", k)
		}
	}
	sys, _ := seen["system"].([]any)
	if len(sys) != 2 {
		t.Fatalf("system = %v, want two blocks", seen["system"])
	}
	first, second := sys[0].(map[string]any), sys[1].(map[string]any)
	if first["text"] != "STATIC RULES" || first["cache_control"] == nil {
		t.Errorf("static block %v, want cache_control", first)
	}
	if second["text"] != "PERSONA" || second["cache_control"] != nil {
		t.Errorf("persona block %v, want no cache_control", second)
	}
	msgs, _ := seen["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("messages = %v, want the two player bubbles grouped into one", msgs)
	}
	if last := msgs[0].(map[string]any); last["role"] != "user" {
		t.Errorf("last message role %v", last["role"])
	}

	if strings.Join(reply.Bubbles, "|") != "lol no|are you" {
		t.Errorf("bubbles %q", reply.Bubbles)
	}
	u := reply.Usage
	if u.InputTokens != 1300 || u.CacheReadTokens != 1000 || u.OutputTokens != 8 {
		t.Errorf("usage %+v", u)
	}
	if want := (300*1 + 8*5 + 1000*0.1) / 1e6; u.CostUSD < want*0.999 || u.CostUSD > want*1.001 {
		t.Errorf("cost %v, want %v", u.CostUSD, want)
	}
}

func TestRefusalFailsOver(t *testing.T) {
	body := strings.Replace(okBody, `"end_turn"`, `"refusal"`, 1)
	if _, err := server(t, 200, body, nil).Complete(context.Background(), haiku, req); !errors.Is(err, ai.ErrRefused) {
		t.Fatalf("err = %v, want ErrRefused", err)
	}
}

func TestEmptyTextIsInvalid(t *testing.T) {
	body := strings.Replace(okBody, `"lol no\nare you"`, `"  "`, 1)
	if _, err := server(t, 200, body, nil).Complete(context.Background(), haiku, req); !errors.Is(err, ai.ErrInvalidOutput) {
		t.Fatalf("err = %v, want ErrInvalidOutput", err)
	}
}

func TestStatusMapping(t *testing.T) {
	const errBody = `{"type":"error","error":{"type":"x","message":"the player said something"}}`
	for _, tc := range []struct {
		status int
		want   error
	}{
		{429, ai.ErrUnavailable}, {500, ai.ErrUnavailable}, {529, ai.ErrUnavailable},
		{400, ai.ErrBadRequest}, {401, ai.ErrBadRequest},
	} {
		_, err := server(t, tc.status, errBody, nil).Complete(context.Background(), haiku, req)
		if !errors.Is(err, tc.want) {
			t.Errorf("%d: err = %v, want %v", tc.status, err, tc.want)
		}
		if err != nil && strings.Contains(err.Error(), "player said") {
			t.Errorf("%d: error carries the API message: %v", tc.status, err)
		}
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
	p := New("k", srv.URL, srv.Client())
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := p.Complete(ctx, haiku, req)
	if !errors.Is(err, ai.ErrUnavailable) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatal("call outlived its context")
	}
}
