package ai

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.uber.org/goleak"
)

func TestMain(m *testing.M) { goleak.VerifyTestMain(m) }

func TestParseLines(t *testing.T) {
	got := ParseLines("  heyy \n\n lol\nwait\nfour\n")
	if !slices.Equal(got, []string{"heyy", "lol", "wait"}) {
		t.Fatalf("got %q", got)
	}
	if ParseLines(" \n ") != nil {
		t.Fatal("blank reply should have no bubbles")
	}
}

func TestGroupedAndValidate(t *testing.T) {
	g := Grouped([]Turn{{Bot, "hey"}, {Bot, "you there"}, {Player, "yo"}, {Player, "sup"}, {Note, "[cue]"}})
	want := []Turn{{Player, OpenerNote}, {Bot, "hey\nyou there"}, {Player, "yo\nsup\n[cue]"}}
	if !slices.Equal(g, want) {
		t.Fatalf("Grouped = %q, want %q", g, want)
	}
	if (Request{History: []Turn{{Player, "hi"}, {Bot, "hey"}}}).Validate() == nil {
		t.Fatal("history ending on the bot (prefill) accepted")
	}
	if (Request{}).Validate() == nil {
		t.Fatal("empty history accepted")
	}
	if err := (Request{System: System{Static: "s"}, History: []Turn{{Note, OpenerNote}}}).Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestParseModels(t *testing.T) {
	ms, err := ParseModels("")
	if err != nil || len(ms) != 1 || ms[0].ID != "deepseek-v4.1-flash" || ms[0].Provider != ProviderOpenRouter {
		t.Fatalf("defaults: %+v %v", ms, err)
	}
	ok := `[{"id":"h","provider":"anthropic","model":"claude-haiku-5-5","weight":1,"thinking":"disabled"}]`
	if _, err := ParseModels(ok); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string]string{
		"thinking on":     `[{"id":"h","provider":"anthropic","model":"m","weight":1}]`,
		"reasoning on":    `[{"id":"d","provider":"openrouter","model":"m","weight":1,"reasoningEffort":"low"}]`,
		"unknown field":   `[{"id":"h","provider":"anthropic","model":"m","weight":1,"thinking":"disabled","temperature":1}]`,
		"no weight":       `[{"id":"h","provider":"anthropic","model":"m","weight":0,"thinking":"disabled"}]`,
		"duplicate id":    `[{"id":"h","provider":"anthropic","model":"m","weight":1,"thinking":"disabled"},{"id":"h","provider":"anthropic","model":"m","weight":1,"thinking":"disabled"}]`,
		"unknown provide": `[{"id":"g","provider":"zai","model":"m","weight":1}]`,
		"not json":        `deepseek`,
		"empty array":     `[]`,
	} {
		if _, err := ParseModels(bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// stub is a scriptable provider.
type stub struct {
	mu    sync.Mutex
	calls []string
	fn    func(ctx context.Context, m ModelSpec) (Reply, error)
}

func (s *stub) Complete(ctx context.Context, m ModelSpec, _ Request) (Reply, error) {
	s.mu.Lock()
	s.calls = append(s.calls, m.ID)
	s.mu.Unlock()
	return s.fn(ctx, m)
}

func ok(context.Context, ModelSpec) (Reply, error) {
	return Reply{Bubbles: []string{"hey"}, Raw: "hey"}, nil
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time      { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *clock) add(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

func models() []ModelSpec {
	return []ModelSpec{
		{ID: "a", Provider: ProviderOpenRouter, Model: "a", Weight: 55, ReasoningEffort: "none", DataCollection: "deny"},
		{ID: "b", Provider: ProviderAnthropic, Model: "b", Weight: 45, Thinking: "disabled"},
	}
}

func router(t *testing.T, s *stub, c *clock) *Router {
	t.Helper()
	r, err := NewRouter(RouterOptions{Models: models(), Providers: map[string]Provider{ProviderOpenRouter: s, ProviderAnthropic: s},
		Timeout: 100 * time.Millisecond, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

var req = Request{System: System{Static: "rules"}, History: []Turn{{Player, "hi"}}, Session: "room1"}

func rng() *rand.Rand { return rand.New(rand.NewPCG(1, 2)) }

func TestPickByWeight(t *testing.T) {
	r := router(t, &stub{fn: ok}, &clock{t: time.Unix(0, 0)})
	g := rng()
	n := map[string]int{}
	for range 10000 {
		id, err := r.Pick(g)
		if err != nil {
			t.Fatal(err)
		}
		n[id]++
	}
	if share := float64(n["a"]) / 10000; share < 0.52 || share > 0.58 {
		t.Fatalf("model a picked %.3f of rooms, want ~0.55", share)
	}
}

func TestSuccess(t *testing.T) {
	s := &stub{fn: func(context.Context, ModelSpec) (Reply, error) {
		return Reply{Bubbles: []string{"hey"}, Usage: Usage{CostUSD: 0.00005}}, nil
	}}
	r := router(t, s, &clock{t: time.Unix(0, 0)})
	reply, err := r.Complete(context.Background(), "b", req, rng())
	if err != nil || reply.Model != "b" || reply.FailedOver {
		t.Fatalf("%+v %v", reply, err)
	}
	if st := r.Stats()["b"]; st.Calls != 1 || st.CostUSD != 0.00005 {
		t.Fatalf("stats %+v", st)
	}
}

func TestFailoverOnceAndBreakerOpens(t *testing.T) {
	c := &clock{t: time.Unix(0, 0)}
	s := &stub{fn: func(_ context.Context, m ModelSpec) (Reply, error) {
		if m.ID == "a" {
			return Reply{}, ErrUnavailable
		}
		return Reply{Bubbles: []string{"hey"}}, nil
	}}
	r := router(t, s, c)
	for i := range breakerConsecutive {
		reply, err := r.Complete(context.Background(), "a", req, rng())
		if err != nil || reply.Model != "b" || !reply.FailedOver {
			t.Fatalf("call %d: %+v %v, want a failover to b", i, reply, err)
		}
	}
	st := r.Stats()["a"]
	if !st.BreakerOpen || st.Failures != breakerConsecutive || st.Failovers != breakerConsecutive {
		t.Fatalf("stats after %d failures: %+v", breakerConsecutive, st)
	}
	// Open: rooms aren't given a, and a call routed to a goes straight to b without trying a.
	for range 50 {
		if id, _ := r.Pick(rng()); id != "b" {
			t.Fatal("picked a model with an open breaker")
		}
	}
	s.calls = nil
	if _, err := r.Complete(context.Background(), "a", req, rng()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.calls, []string{"b"}) {
		t.Fatalf("calls %v, want only b while a's breaker is open", s.calls)
	}
	// After 30 s, one half-open probe; it succeeds and the breaker closes.
	c.add(breakerOpenFor)
	s.fn = ok
	s.calls = nil
	if reply, err := r.Complete(context.Background(), "a", req, rng()); err != nil || reply.Model != "a" {
		t.Fatalf("%+v %v", reply, err)
	}
	if r.Stats()["a"].BreakerOpen {
		t.Fatal("breaker still open after a successful probe")
	}
}

func TestFailureRateOpensBreaker(t *testing.T) {
	c := &clock{t: time.Unix(0, 0)}
	i := 0
	s := &stub{fn: func(_ context.Context, m ModelSpec) (Reply, error) {
		if m.ID == "a" {
			i++
			if i%2 == 0 {
				return Reply{}, ErrInvalidOutput
			}
		}
		return Reply{Bubbles: []string{"hey"}}, nil
	}}
	r := router(t, s, c)
	for range breakerMinCalls {
		_, _ = r.Complete(context.Background(), "a", req, rng())
	}
	if !r.Stats()["a"].BreakerOpen {
		t.Fatal("50% failures over 10 calls didn't open the breaker")
	}
}

func TestBothFail(t *testing.T) {
	s := &stub{fn: func(context.Context, ModelSpec) (Reply, error) { return Reply{}, ErrRefused }}
	r := router(t, s, &clock{t: time.Unix(0, 0)})
	if _, err := r.Complete(context.Background(), "a", req, rng()); !errors.Is(err, ErrRefused) {
		t.Fatalf("err = %v, want ErrRefused", err)
	}
	if len(s.calls) != 2 || s.calls[0] == s.calls[1] {
		t.Fatalf("calls %v, want exactly one failover to the other model", s.calls)
	}
}

func TestBadRequestDoesNotFailOver(t *testing.T) {
	s := &stub{fn: func(context.Context, ModelSpec) (Reply, error) { return Reply{}, ErrBadRequest }}
	r := router(t, s, &clock{t: time.Unix(0, 0)})
	if _, err := r.Complete(context.Background(), "a", req, rng()); !errors.Is(err, ErrBadRequest) || len(s.calls) != 1 {
		t.Fatalf("err %v calls %v", err, s.calls)
	}
	if r.Stats()["a"].Failures != 0 {
		t.Fatal("our own bad request counted against the model")
	}
}

func TestEmptyReplyIsInvalid(t *testing.T) {
	s := &stub{fn: func(_ context.Context, m ModelSpec) (Reply, error) {
		if m.ID == "a" {
			return Reply{}, nil
		}
		return Reply{Bubbles: []string{"hey"}}, nil
	}}
	r := router(t, s, &clock{t: time.Unix(0, 0)})
	if reply, err := r.Complete(context.Background(), "a", req, rng()); err != nil || reply.Model != "b" {
		t.Fatalf("%+v %v", reply, err)
	}
}

func TestTimeoutFailsOver(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, m ModelSpec) (Reply, error) {
		if m.ID == "a" {
			<-ctx.Done()
			return Reply{}, ctx.Err() // an adapter that forgot to wrap: the router still sees a timeout
		}
		return Reply{Bubbles: []string{"hey"}}, nil
	}}
	r := router(t, s, &clock{t: time.Unix(0, 0)})
	start := time.Now()
	reply, err := r.Complete(context.Background(), "a", req, rng())
	if err != nil || reply.Model != "b" || time.Since(start) > time.Second {
		t.Fatalf("%+v %v after %v", reply, err, time.Since(start))
	}
}

func TestCallerCancelAbortsWithoutBlame(t *testing.T) {
	s := &stub{fn: func(ctx context.Context, _ ModelSpec) (Reply, error) {
		<-ctx.Done()
		return Reply{}, ctx.Err()
	}}
	r, _ := NewRouter(RouterOptions{Models: models(), Providers: map[string]Provider{ProviderOpenRouter: s, ProviderAnthropic: s},
		Timeout: time.Minute})
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(20*time.Millisecond, cancel)
	_, err := r.Complete(ctx, "a", req, rng())
	if !errors.Is(err, context.Canceled) || len(s.calls) != 1 {
		t.Fatalf("err %v calls %v: a cancelled turn must not fail over", err, s.calls)
	}
	if st := r.Stats()["a"]; st.Failures != 0 || st.BreakerOpen {
		t.Fatalf("stats %+v", st)
	}
}

func TestErrorsNeverCarryPlayerText(t *testing.T) {
	secret := "my phone number is 555"
	s := &stub{fn: func(context.Context, ModelSpec) (Reply, error) { return Reply{}, ErrUnavailable }}
	r := router(t, s, &clock{t: time.Unix(0, 0)})
	_, err := r.Complete(context.Background(), "a", Request{System: System{Static: "rules"}, History: []Turn{{Player, secret}}}, rng())
	if err == nil || strings.Contains(err.Error(), "555") {
		t.Fatalf("err %v", err)
	}
}

func TestNoHealthyModel(t *testing.T) {
	c := &clock{t: time.Unix(0, 0)}
	s := &stub{fn: func(context.Context, ModelSpec) (Reply, error) { return Reply{}, ErrUnavailable }}
	r := router(t, s, c)
	for range 10 {
		_, _ = r.Complete(context.Background(), "a", req, rng())
	}
	if _, err := r.Pick(rng()); !errors.Is(err, ErrNoModel) {
		t.Fatalf("Pick with every breaker open = %v", err)
	}
}

func TestValidateNeedsStaticPrompt(t *testing.T) {
	if err := (Request{History: []Turn{{Player, "hi"}}}).Validate(); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("err = %v, want ErrBadRequest", err)
	}
}

func TestHaikuModelIsValid(t *testing.T) {
	if err := ValidateModels([]ModelSpec{HaikuModel()}); err != nil {
		t.Fatal(err)
	}
}

func TestModelsNeedDataCollectionDeny(t *testing.T) {
	m := DefaultModels()
	m[0].DataCollection = ""
	if err := ValidateModels(m); err == nil || !strings.Contains(err.Error(), "dataCollection") {
		t.Fatalf("err = %v", err)
	}
}

// A half-open probe that comes back as our own bad request must free the probe slot, not strand the model.
func TestBadRequestProbeDoesNotStrandModel(t *testing.T) {
	clk := &clock{t: time.Unix(0, 0)}
	var mode atomicErr
	mode.set(ErrUnavailable)
	s := &stub{fn: func(context.Context, ModelSpec) (Reply, error) {
		if err := mode.get(); err != nil {
			return Reply{}, err
		}
		return Reply{Bubbles: []string{"ok"}}, nil
	}}
	r := router(t, s, clk)
	b := r.breakers["a"]
	for range breakerConsecutive {
		b.record(clk.now(), true, false)
	}
	if !b.isOpen() {
		t.Fatal("breaker should be open")
	}
	clk.add(breakerOpenFor + time.Second)
	mode.set(ErrBadRequest)
	if _, err := r.call(context.Background(), "a", req); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("probe err = %v", err)
	}
	mode.set(nil)
	if _, err := r.call(context.Background(), "a", req); err != nil {
		t.Fatalf("after a bad-request probe the next call must be allowed as a new probe: %v", err)
	}
	if b.isOpen() || !b.healthy(clk.now()) {
		t.Fatal("a successful probe should close the breaker")
	}
}

// A call that started before the breaker tripped must not decide the half-open state when it returns late.
func TestStaleResultDoesNotDecideProbe(t *testing.T) {
	var b breaker
	now := time.Unix(0, 0)
	ok, probe := b.allow(now) // a slow call starts while closed
	if !ok || probe {
		t.Fatal("closed breaker should allow a non-probe call")
	}
	b.trip(now)
	now = now.Add(breakerOpenFor)
	if ok, p := b.allow(now); !ok || !p {
		t.Fatal("want the half-open probe")
	}
	b.record(now, false, false) // the stale call succeeds
	if !b.isOpen() {
		t.Fatal("a stale success closed the breaker")
	}
	b.release(false)
	if ok, _ := b.allow(now); ok {
		t.Fatal("a stale release let a second probe through")
	}
}

type atomicErr struct {
	mu  sync.Mutex
	err error
}

func (a *atomicErr) set(err error) { a.mu.Lock(); a.err = err; a.mu.Unlock() }
func (a *atomicErr) get() error    { a.mu.Lock(); defer a.mu.Unlock(); return a.err }
