package obs

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func exposition(r *Registry) string {
	var sb strings.Builder
	bw := bufio.NewWriter(&sb)
	r.WriteText(bw)
	bw.Flush()
	return sb.String()
}

func TestExposition(t *testing.T) {
	r := NewRegistry()
	c := r.Counter("humai_rejected_messages_total", "Messages refused.")
	c.Inc()
	c.Add(2)
	cv := r.CounterVec("humai_llm_calls_total", "LLM calls by model.", "model")
	cv.With("haiku").Inc()
	cv.With("deepseek").Add(3)
	cv.With("haiku").Inc()
	r.GaugeFunc("humai_queue_length", "Tickets waiting.", func() float64 { return 4 })
	r.GaugeVecFunc("humai_rooms", "Open rooms by kind.", "kind", func() map[string]float64 {
		return map[string]float64{"human": 2, "ai": 1}
	})
	r.GaugeFunc("humai_weird", "Help with \\ and\nnewline.", func() float64 { return 0.25 })
	r.GaugeVecFunc("humai_escape", "Escaping.", "v", func() map[string]float64 { return map[string]float64{`a"b\c`: 1} })

	want := `# HELP humai_escape Escaping.
# TYPE humai_escape gauge
humai_escape{v="a\"b\\c"} 1
# HELP humai_llm_calls_total LLM calls by model.
# TYPE humai_llm_calls_total counter
humai_llm_calls_total{model="deepseek"} 3
humai_llm_calls_total{model="haiku"} 2
# HELP humai_queue_length Tickets waiting.
# TYPE humai_queue_length gauge
humai_queue_length 4
# HELP humai_rejected_messages_total Messages refused.
# TYPE humai_rejected_messages_total counter
humai_rejected_messages_total 3
# HELP humai_rooms Open rooms by kind.
# TYPE humai_rooms gauge
humai_rooms{kind="ai"} 1
humai_rooms{kind="human"} 2
# HELP humai_weird Help with \\ and\nnewline.
# TYPE humai_weird gauge
humai_weird 0.25
`
	if got := exposition(r); got != want {
		t.Fatalf("exposition:\n%s\nwant:\n%s", got, want)
	}
}

func TestRegistryPanicsOnMistakes(t *testing.T) {
	for name, f := range map[string]func(r *Registry){
		"duplicate":  func(r *Registry) { r.Counter("a_total", ""); r.Counter("a_total", "") },
		"bad name":   func(r *Registry) { r.Counter("a-b", "") },
		"bad label":  func(r *Registry) { r.CounterVec("a_total", "", "bad-label") },
		"__ reserve": func(r *Registry) { r.CounterVec("a_total", "", "__x") },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Fatal("no panic")
				}
			}()
			f(NewRegistry())
		})
	}
}

func TestRuntimeMetrics(t *testing.T) {
	r := NewRegistry()
	RegisterRuntime(r, time.Unix(1700000000, 0))
	out := exposition(r)
	for _, want := range []string{"go_goroutines ", "go_memory_heap_bytes ", "go_memory_total_bytes ", "go_gc_cycles_total ",
		"process_start_time_seconds 1.7e+09"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "go_memory_heap_bytes 0\n") {
		t.Error("heap bytes read as 0")
	}
}

func TestAdminHandler(t *testing.T) {
	r := NewRegistry()
	r.GaugeFunc("humai_up", "Up.", func() float64 { return 1 })

	get := func(h http.Handler, path string) (int, string, string) {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		body, _ := io.ReadAll(rec.Body)
		return rec.Code, rec.Header().Get("Content-Type"), string(body)
	}
	with := AdminHandler(r, true)
	if code, ct, body := get(with, "/metrics"); code != 200 || !strings.HasPrefix(ct, "text/plain; version=0.0.4") || !strings.Contains(body, "humai_up 1") {
		t.Fatalf("/metrics = %d %q %q", code, ct, body)
	}
	if code, _, _ := get(with, "/debug/pprof/"); code != 200 {
		t.Fatalf("pprof index = %d, want 200", code)
	}
	without := AdminHandler(r, false)
	if code, _, _ := get(without, "/debug/pprof/"); code != 404 {
		t.Fatalf("pprof without loopback = %d, want 404", code)
	}
}

func TestIsLoopback(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:9090": true, "localhost:9090": true, "[::1]:9090": true,
		":9090": false, "0.0.0.0:9090": false, "10.0.0.5:9090": false, "[::]:9090": false, "bad": false,
	} {
		if got := IsLoopback(addr); got != want {
			t.Errorf("IsLoopback(%q) = %v, want %v", addr, got, want)
		}
	}
}
