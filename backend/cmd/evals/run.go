package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/osamashtayat/humai/backend/internal/ai"
)

// Outcome is one scored run of one case.
type Outcome struct {
	Case      *Case
	Prompt    string
	Model     string
	Run       int
	Replies   []string
	Result    RunResult
	KnownSlip string
	Err       error // live only: the router gave up on a step
	CostUSD   float64
}

func (o Outcome) pass() bool { return o.Err == nil && o.Result.Pass() }

// Replay scores the recorded runs of every case, for the prompts and models given (empty means all). It returns
// the outcomes and the problems that should fail CI: a failing run that isn't a known slip, and a known slip that
// now passes (the mark is stale).
func Replay(cases []Case, promptsWanted, modelsWanted []string) ([]Outcome, []string) {
	var outs []Outcome
	var problems []string
	for i := range cases {
		c := &cases[i]
		n := map[string]int{}
		for _, r := range c.Recorded {
			if !wanted(promptsWanted, r.Prompt) || !wanted(modelsWanted, r.Model) {
				continue
			}
			key := r.Prompt + "/" + r.Model
			o := Outcome{Case: c, Prompt: r.Prompt, Model: r.Model, Run: n[key], Replies: r.Replies,
				Result: CheckRun(*c, r.Replies), KnownSlip: r.KnownSlip}
			n[key]++
			switch {
			case !o.pass() && o.KnownSlip == "":
				problems = append(problems, fmt.Sprintf("%s run %d (%s, %s) fails %s; fix the prompt, or mark the "+
					"recording with knownSlip and a reason", c.ID, o.Run, o.Prompt, o.Model, strings.Join(o.Result.Failed, ", ")))
			case o.pass() && o.KnownSlip != "":
				problems = append(problems, fmt.Sprintf("%s run %d (%s, %s) is marked knownSlip but passes every check; "+
					"remove the mark", c.ID, o.Run, o.Prompt, o.Model))
			}
			outs = append(outs, o)
		}
	}
	return outs, problems
}

func wanted(list []string, v string) bool { return len(list) == 0 || slices.Contains(list, v) }

// Live plays every case repeats times against one model through a router that knows only that model, so a
// failing call is an error here, never a silent failover to another model.
type Live struct {
	Router  *ai.Router
	System  ai.System
	Prompt  string
	Repeats int
	Workers int
	Seed    uint64
	Timeout time.Duration // per run, all steps
}

// Run returns one outcome per case and repeat, in case order. progress gets a dot per finished run.
func (l Live) Run(ctx context.Context, cases []Case, model string, progress io.Writer) []Outcome {
	type job struct {
		c   *Case
		run int
	}
	var jobs []job
	for i := range cases {
		for r := range l.Repeats {
			jobs = append(jobs, job{&cases[i], r})
		}
	}
	outs := make([]Outcome, len(jobs))
	sem := make(chan struct{}, max(1, l.Workers))
	var wg sync.WaitGroup
	var mu sync.Mutex // guards progress
	for i, j := range jobs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			outs[i] = l.play(ctx, j.c, model, j.run, l.Seed+uint64(i))
			mu.Lock()
			fmt.Fprint(progress, ".")
			mu.Unlock()
		}()
	}
	wg.Wait()
	fmt.Fprintln(progress)
	return outs
}

// play runs one case: the first reply, then each follow-up after the bot's bubbles, the way a room would build
// the history (only what the player saw: the reply's first three lines).
func (l Live) play(ctx context.Context, c *Case, model string, run int, seed uint64) Outcome {
	o := Outcome{Case: c, Prompt: l.Prompt, Model: model, Run: run}
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(l.Timeout, time.Minute))
	defer cancel()
	rng := rand.New(rand.NewPCG(seed, seed^0xe7a1))
	history := History(*c)
	for step := range c.Steps() {
		if step > 0 {
			history = append(history, ai.Turn{Role: ai.Player, Text: c.FollowUps[step-1]})
		}
		req := ai.Request{System: l.System, History: history, Session: fmt.Sprintf("evals-%s-%d", c.ID, run)}
		reply, err := l.Router.Complete(ctx, model, req, rng)
		if err != nil {
			o.Err = fmt.Errorf("step %d: %w", step, err)
			return o
		}
		o.CostUSD += reply.Usage.CostUSD
		o.Replies = append(o.Replies, reply.Raw)
		for _, b := range reply.Bubbles {
			history = append(history, ai.Turn{Role: ai.Bot, Text: b})
		}
	}
	o.Result = CheckRun(*c, o.Replies)
	return o
}

// History turns a case's history into router turns. An opener case gets ai.OpenerNote, as the bot driver sends.
func History(c Case) []ai.Turn {
	if c.Opener {
		return []ai.Turn{{Role: ai.Note, Text: ai.OpenerNote}}
	}
	h := make([]ai.Turn, 0, len(c.History)+len(c.FollowUps)*2)
	for _, t := range c.History {
		role := ai.Player
		if t.From == "bot" {
			role = ai.Bot
		}
		h = append(h, ai.Turn{Role: role, Text: t.Text})
	}
	return h
}

// Record stores live outcomes as the case's recordings for their prompt and model. A failing run is kept and
// marked as a known slip, so CI stays green and the failure shows up in the diff for someone to judge.
func Record(outs []Outcome, source string) []*Case {
	type key struct {
		c             *Case
		prompt, model string
	}
	byKey := map[key][]Recording{}
	var order []key
	for _, o := range outs {
		if o.Err != nil {
			continue // a call that never answered says nothing about the prompt
		}
		k := key{o.Case, o.Prompt, o.Model}
		if _, ok := byKey[k]; !ok {
			order = append(order, k)
		}
		r := Recording{Prompt: o.Prompt, Model: o.Model, Source: source, Replies: o.Replies}
		if !o.Result.Pass() {
			r.KnownSlip = "recorded failing " + strings.Join(o.Result.Failed, ", ") + "; review"
		}
		byKey[k] = append(byKey[k], r)
	}
	var changed []*Case
	for _, k := range order {
		k.c.SetRecordings(k.prompt, k.model, byKey[k])
		if !slices.Contains(changed, k.c) {
			changed = append(changed, k.c)
		}
	}
	return changed
}

// Report prints per-kind pass counts per prompt and model, then every failing run. live adds the error and cost
// columns, which replay doesn't have.
func Report(w io.Writer, title string, outs []Outcome, cases []Case, live bool) {
	type key struct {
		prompt, model string
		kind          Kind
	}
	type tally struct {
		cases               map[string]bool
		runs, passed, slips int
		errors              int
		cost                float64
	}
	tallies := map[key]*tally{}
	var keys []key
	for _, o := range outs {
		k := key{o.Prompt, o.Model, o.Case.Kind}
		t := tallies[k]
		if t == nil {
			t = &tally{cases: map[string]bool{}}
			tallies[k] = t
			keys = append(keys, k)
		}
		t.cases[o.Case.ID] = true
		t.runs++
		t.cost += o.CostUSD
		switch {
		case o.Err != nil:
			t.errors++
		case o.pass():
			t.passed++
		case o.KnownSlip != "":
			t.slips++
		}
	}
	slices.SortFunc(keys, func(a, b key) int {
		return cmp.Or(strings.Compare(a.prompt, b.prompt), strings.Compare(a.model, b.model),
			slices.Index(kinds, a.kind)-slices.Index(kinds, b.kind))
	})
	perKind := map[Kind]int{}
	for _, c := range cases {
		perKind[c.Kind]++
	}

	fmt.Fprintf(w, "# %s\n\n", title)
	if live {
		fmt.Fprintln(w, "| prompt | model | kind | cases | runs | passed | failed | errors | cost USD |")
		fmt.Fprintln(w, "|---|---|---|---:|---:|---:|---:|---:|---:|")
	} else {
		fmt.Fprintln(w, "| prompt | model | kind | cases recorded | runs | passed | known slips |")
		fmt.Fprintln(w, "|---|---|---|---:|---:|---:|---:|")
	}
	var total float64
	for _, k := range keys {
		t := tallies[k]
		total += t.cost
		if live {
			fmt.Fprintf(w, "| %s | %s | %s | %d | %d | %d | %d | %d | %.4f |\n", k.prompt, k.model, k.kind,
				len(t.cases), t.runs, t.passed, t.runs-t.passed-t.errors, t.errors, t.cost)
		} else {
			fmt.Fprintf(w, "| %s | %s | %s | %d of %d | %d | %d | %d |\n", k.prompt, k.model, k.kind,
				len(t.cases), perKind[k.kind], t.runs, t.passed, t.slips)
		}
	}
	if len(keys) == 0 {
		fmt.Fprintln(w, "\nNothing to score.")
	}
	if live {
		fmt.Fprintf(w, "\nTotal cost: $%.4f\n", total)
	}
	Variety(w, outs)

	var fails []Outcome
	for _, o := range outs {
		if !o.pass() {
			fails = append(fails, o)
		}
	}
	if len(fails) == 0 {
		return
	}
	fmt.Fprintln(w, "\n## Failing runs")
	fmt.Fprintln(w)
	for _, o := range fails {
		what := strings.Join(o.Result.Failed, ", ")
		if o.Err != nil {
			what = "error: " + o.Err.Error()
		}
		slip := ""
		if o.KnownSlip != "" {
			slip = " (known slip: " + o.KnownSlip + ")"
		}
		fmt.Fprintf(w, "- %s / %s / %s run %d: %s%s → `%s`\n", o.Prompt, o.Model, o.Case.ID, o.Run, what, slip,
			strings.ReplaceAll(strings.Join(o.Replies, " ┃ "), "\n", " ⏎ "))
	}
}

// Compare prints, per model and case, the pass rate of two prompt versions' recorded runs, and returns the cases
// where the new version does worse than the old one or wasn't recorded (BE-13: switch only if the new one is at
// least as good everywhere). Known slips count as failures here: a slip is accepted in CI, not in a comparison.
func Compare(w io.Writer, outs []Outcome, oldP, newP string) []string {
	type key struct{ model, id string }
	type rate struct{ passed, runs int }
	rates := map[key]map[string]*rate{}
	var keys []key
	for _, o := range outs {
		if o.Prompt != oldP && o.Prompt != newP {
			continue
		}
		k := key{o.Model, o.Case.ID}
		if rates[k] == nil {
			rates[k] = map[string]*rate{oldP: {}, newP: {}}
			keys = append(keys, k)
		}
		r := rates[k][o.Prompt]
		r.runs++
		if o.pass() {
			r.passed++
		}
	}
	slices.SortFunc(keys, func(a, b key) int { return cmp.Or(strings.Compare(a.model, b.model), strings.Compare(a.id, b.id)) })
	fmt.Fprintf(w, "\n## %s vs %s\n\n| model | case | %s | %s | |\n|---|---|---:|---:|---|\n", oldP, newP, oldP, newP)
	var worse []string
	for _, k := range keys {
		o, n := rates[k][oldP], rates[k][newP]
		verdict := ""
		switch {
		case n.runs == 0:
			verdict = "no " + newP + " recording"
			worse = append(worse, fmt.Sprintf("%s on %s has no %s recording to compare", k.id, k.model, newP))
		case o.runs == 0:
			verdict = "new case"
		case n.passed*o.runs < o.passed*n.runs: // new pass rate < old pass rate
			verdict = "worse"
			worse = append(worse, fmt.Sprintf("%s on %s: %d/%d with %s, %d/%d with %s", k.id, k.model,
				o.passed, o.runs, oldP, n.passed, n.runs, newP))
		case n.passed*o.runs > o.passed*n.runs:
			verdict = "better"
		}
		fmt.Fprintf(w, "| %s | %s | %d/%d | %d/%d | %s |\n", k.model, k.id, o.passed, o.runs, n.passed, n.runs, verdict)
	}
	return worse
}
