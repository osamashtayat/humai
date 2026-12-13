package obs

import (
	"bufio"
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Registry holds the server's metrics and writes them in the Prometheus text format (version 0.0.4). It is
// written by hand: the format is small, and the server needs a handful of counters and gauges, not a client library.
//
// Packages don't import obs to count things. They keep their own counters or Stats() snapshots, and main wires
// them here with the *Func forms, so the metric names live in one place (main.go) and the packages stay free of
// observability plumbing. Counter and CounterVec exist for counts that have no other home.
type Registry struct {
	mu      sync.Mutex
	metrics map[string]*family
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{metrics: make(map[string]*family)} }

type family struct {
	name, help, typ string
	collect         func() []sample
}

type sample struct {
	label, value string // label is `name="value"`, already escaped; empty for none
	v            float64
}

var (
	metricName = regexp.MustCompile(`^[a-zA-Z_:][a-zA-Z0-9_:]*$`)
	labelName  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
)

func (r *Registry) add(name, help, typ string, collect func() []sample) {
	if !metricName.MatchString(name) {
		panic("obs: invalid metric name " + name)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, dup := r.metrics[name]; dup {
		panic("obs: metric registered twice: " + name)
	}
	r.metrics[name] = &family{name: name, help: help, typ: typ, collect: collect}
}

// GaugeFunc registers a gauge read from f at scrape time. f runs on the scrape goroutine and must be cheap, safe
// for concurrent use and never block: it reads atomics the owner publishes (as matchmaker.Stats does). It must not
// ask an actor over a channel, which would hang the scrape once the actor has stopped. The same holds for every
// *Func form.
func (r *Registry) GaugeFunc(name, help string, f func() float64) {
	r.add(name, help, "gauge", func() []sample { return []sample{{v: f()}} })
}

// CounterFunc registers a counter that another package keeps (it must only go up).
func (r *Registry) CounterFunc(name, help string, f func() float64) {
	r.add(name, help, "counter", func() []sample { return []sample{{v: f()}} })
}

// GaugeVecFunc registers a gauge with one label; f returns label value → gauge value.
func (r *Registry) GaugeVecFunc(name, help, label string, f func() map[string]float64) {
	r.vecFunc(name, help, "gauge", label, f)
}

// CounterVecFunc registers a counter with one label kept by another package.
func (r *Registry) CounterVecFunc(name, help, label string, f func() map[string]float64) {
	r.vecFunc(name, help, "counter", label, f)
}

func (r *Registry) vecFunc(name, help, typ, label string, f func() map[string]float64) {
	mustLabel(label)
	r.add(name, help, typ, func() []sample {
		m := f()
		out := make([]sample, 0, len(m))
		for k, v := range m {
			out = append(out, sample{label: label, value: k, v: v})
		}
		return out
	})
}

// Counter registers and returns a counter.
func (r *Registry) Counter(name, help string) *Counter {
	c := &Counter{}
	r.add(name, help, "counter", func() []sample { return []sample{{v: float64(c.n.Load())}} })
	return c
}

// CounterVec registers and returns a counter with one label.
func (r *Registry) CounterVec(name, help, label string) *CounterVec {
	mustLabel(label)
	cv := &CounterVec{}
	r.add(name, help, "counter", func() []sample {
		var out []sample
		cv.m.Range(func(k, v any) bool {
			out = append(out, sample{label: label, value: k.(string), v: float64(v.(*Counter).n.Load())})
			return true
		})
		return out
	})
	return cv
}

// Counter is a monotonically increasing count, safe for concurrent use.
type Counter struct{ n atomic.Uint64 }

// Inc adds one.
func (c *Counter) Inc() { c.n.Add(1) }

// Add adds n.
func (c *Counter) Add(n uint64) { c.n.Add(n) }

// CounterVec is a family of counters keyed by one label value. Label values must come from a small fixed set
// (a model id, an error code), never from player input.
type CounterVec struct{ m sync.Map }

// With returns the counter for a label value, creating it on first use.
func (cv *CounterVec) With(value string) *Counter {
	if c, ok := cv.m.Load(value); ok {
		return c.(*Counter)
	}
	c, _ := cv.m.LoadOrStore(value, &Counter{})
	return c.(*Counter)
}

func mustLabel(l string) {
	if !labelName.MatchString(l) || strings.HasPrefix(l, "__") {
		panic("obs: invalid label name " + l)
	}
}

// ServeHTTP writes every metric, sorted by name, with samples sorted by label value.
func (r *Registry) ServeHTTP(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	bw := bufio.NewWriter(w)
	r.WriteText(bw)
	_ = bw.Flush()
}

// WriteText writes the exposition text (for tests and ServeHTTP).
func (r *Registry) WriteText(w *bufio.Writer) {
	r.mu.Lock()
	fams := make([]*family, 0, len(r.metrics))
	for _, f := range r.metrics {
		fams = append(fams, f)
	}
	r.mu.Unlock()
	slices.SortFunc(fams, func(a, b *family) int { return strings.Compare(a.name, b.name) })

	for _, f := range fams {
		samples := f.collect()
		slices.SortFunc(samples, func(a, b sample) int { return strings.Compare(a.value, b.value) })
		fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s %s\n", f.name, escapeHelp(f.help), f.name, f.typ)
		for _, s := range samples {
			w.WriteString(f.name)
			if s.label != "" {
				fmt.Fprintf(w, `{%s="%s"}`, s.label, escapeLabel(strings.ToValidUTF8(s.value, "\uFFFD")))
			}
			w.WriteByte(' ')
			w.WriteString(formatValue(s.v))
			w.WriteByte('\n')
		}
	}
}

func escapeHelp(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`).Replace(s)
}

func escapeLabel(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`).Replace(s)
}

func formatValue(v float64) string {
	switch {
	case math.IsNaN(v):
		return "NaN"
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}
