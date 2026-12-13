package analytics

import (
	"bytes"
	"context"
	"io"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/osamashtayat/humai/backend/internal/protocol"
)

// fill writes outcomes straight through a writer and waits until they are committed.
func fill(t *testing.T, db *DB, os ...Outcome) {
	t.Helper()
	w := NewWriter(db, WriterOptions{})
	for _, o := range os {
		w.Record(o)
	}
	go w.Run()
	if err := w.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st := w.Stats(); st.Written != uint64(len(os)) {
		t.Fatalf("writer %+v", st)
	}
}

func outcome(partner Kind, guess Kind, model, prompt string) Outcome {
	return Outcome{Start: time.Now(), Partner: partner, Intended: partner, Guess: guess, ModelID: model,
		PromptVersion: prompt, EndReason: EndTimeout}
}

func times(n int, o Outcome) []Outcome {
	out := make([]Outcome, n)
	for i := range out {
		out[i] = o
	}
	return out
}

func TestStatsNumbers(t *testing.T) {
	db, _ := openTest(t)
	var rows []Outcome
	rows = append(rows, times(30, outcome(Human, Human, "", ""))...)             // right
	rows = append(rows, times(10, outcome(Human, AI, "", ""))...)                // wrong
	rows = append(rows, times(5, outcome(Human, "", "", ""))...)                 // no vote: not in accuracy (D12)
	rows = append(rows, times(20, outcome(AI, Human, "haiku", "partner.v2"))...) // fooled
	rows = append(rows, times(40, outcome(AI, AI, "haiku", "partner.v2"))...)
	rows = append(rows, times(49, outcome(AI, Human, "deepseek", "partner.v2"))...) // n = 49: hidden
	rows = append(rows, times(6, outcome(AI, "", "haiku", "partner.v2"))...)        // no vote
	fill(t, db, rows...)

	s := NewStats(db, StatsOptions{})
	got, err := s.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	check := func(name string, r protocol.Rate, want float64, n int) {
		t.Helper()
		if r.N != n || r.Rate == nil || *r.Rate < want-1e-9 || *r.Rate > want+1e-9 {
			t.Errorf("%s = %v/%d, want %v/%d", name, r.Rate, r.N, want, n)
		}
	}
	check("accuracy", got.Accuracy, float64(30+40)/float64(40+60+49), 40+60+49)
	check("human", got.AccuracyByPartner.Human, 30.0/40, 40)
	check("ai", got.AccuracyByPartner.AI, 40.0/(60+49), 60+49)
	check("aiShare", got.AIShare, float64(20+40+49+6)/float64(len(rows)), len(rows))
	if len(got.Models) != 1 || got.Models[0] != (protocol.ModelStats{Model: "haiku", PromptVersion: "partner.v2",
		FooledRate: 20.0 / 60, N: 60}) {
		t.Errorf("models = %+v", got.Models)
	}
	if got.UpdatedAt == 0 {
		t.Error("updatedAt not set")
	}
	validateStats(t, got)
}

func TestStatsEmpty(t *testing.T) {
	for name, db := range map[string]*DB{"empty table": nil, "analytics off": nil} {
		if name == "empty table" {
			db, _ = openTest(t)
		}
		s := NewStats(db, StatsOptions{})
		got, err := s.Get(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if got.Accuracy.Rate != nil || got.AIShare.N != 0 || s.GlobalAccuracy() != nil {
			t.Errorf("%s: %+v", name, got)
		}
		body, _ := protocol.EncodeStats(got)
		if !bytes.Contains(body, []byte(`"models":[]`)) {
			t.Errorf("%s: models not [] in %s", name, body)
		}
		validateStats(t, got)
	}
}

// TestStatsSingleFlight: many requests on a cold or stale cache run one query; fresh hits run none.
func TestStatsSingleFlight(t *testing.T) {
	db, _ := openTest(t)
	fill(t, db, outcome(Human, Human, "", ""))
	var now atomic.Int64
	now.Store(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).UnixNano())
	s := NewStats(db, StatsOptions{Now: func() time.Time { return time.Unix(0, now.Load()) }})
	hammer := func() {
		var wg sync.WaitGroup
		for range 50 {
			wg.Go(func() {
				if r, err := s.Get(context.Background()); err != nil || r.Accuracy.N != 1 {
					t.Errorf("Get = %+v, %v", r, err)
				}
			})
		}
		wg.Wait()
	}
	hammer()
	if n := s.runs.Load(); n != 1 {
		t.Fatalf("cold cache: %d queries, want 1", n)
	}
	now.Add(int64(10 * time.Second))
	hammer()
	if n := s.runs.Load(); n != 1 {
		t.Fatalf("fresh cache: %d queries, want still 1", n)
	}
	now.Add(int64(25 * time.Second)) // 35 s: stale
	hammer()
	if n := s.runs.Load(); n != 2 {
		t.Fatalf("stale cache: %d queries, want 2", n)
	}
}

func TestGlobalAccuracyNeverWaits(t *testing.T) {
	db, _ := openTest(t)
	fill(t, db, outcome(Human, Human, "", ""))
	s := NewStats(db, StatsOptions{})
	if s.GlobalAccuracy() != nil { // cold: nothing yet, a refresh starts in the background
		t.Fatal("value before any refresh")
	}
	s.Wait()
	if a := s.GlobalAccuracy(); a == nil || *a != 1 {
		t.Fatalf("GlobalAccuracy = %v", a)
	}
}

func TestStatsHTTP(t *testing.T) {
	db, _ := openTest(t)
	fill(t, db, outcome(AI, AI, "haiku", "partner.v2"))
	rec := httptest.NewRecorder()
	NewStats(db, StatsOptions{}).ServeHTTP(rec, httptest.NewRequest("GET", "/api/stats", nil))
	body, _ := io.ReadAll(rec.Body)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("%d %s", rec.Code, body)
	}
	validateJSON(t, body)
}

func validateStats(t *testing.T, r protocol.StatsResponse) {
	t.Helper()
	body, err := protocol.EncodeStats(r)
	if err != nil {
		t.Fatal(err)
	}
	validateJSON(t, body)
}

func validateJSON(t *testing.T, body []byte) {
	t.Helper()
	raw, err := os.ReadFile("../../../contracts/protocol.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("protocol.schema.json", doc); err != nil {
		t.Fatal(err)
	}
	schema, err := c.Compile("protocol.schema.json#/$defs/StatsResponse")
	if err != nil {
		t.Fatal(err)
	}
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(v); err != nil {
		t.Fatalf("%s fails the StatsResponse schema: %v", body, err)
	}
}
