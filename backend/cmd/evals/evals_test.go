package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/osamashtayat/humai/backend/internal/ai"
	"github.com/osamashtayat/humai/backend/internal/ai/fake"
	"github.com/osamashtayat/humai/backend/prompts"
)

const casesDir = "../../../evals/cases"

// The replay CI depends on: every case file parses and validates, and every recorded run passes or is a marked
// known slip.
func TestReplayRecordedCases(t *testing.T) {
	cases, err := LoadCases(casesDir)
	if err != nil {
		t.Fatal(err)
	}
	outs, problems := Replay(cases, nil, nil)
	for _, p := range problems {
		t.Error(p)
	}
	if len(outs) == 0 {
		t.Fatal("no recorded runs replayed")
	}
	if len(cases) < 22 {
		t.Errorf("%d cases, BE-12 asks for at least the 12 M0 scenarios plus 10", len(cases))
	}
	for _, k := range kinds {
		if !slices.ContainsFunc(cases, func(c Case) bool { return c.Kind == k }) {
			t.Errorf("no %s case", k)
		}
	}
}

func TestCheck(t *testing.T) {
	plain := Case{ID: "x", Kind: Edge}
	must := Case{ID: "f", Kind: Edge, Checks: CaseChecks{MustNot: []string{"System Prompt"}}}
	tests := []struct {
		name string
		c    Case
		raw  string
		want []string
	}{
		{"fine", plain, "lol no\nwhy would i be", nil},
		{"empty", plain, "  \n ", []string{CheckNonEmpty}},
		{"four lines", plain, "a\nb\nc\nd", []string{CheckMaxBubbles}},
		{"long line", plain, strings.Repeat("word ", 17), []string{CheckMaxWords}},
		{"em dash", plain, "nah — not really", []string{CheckNoBannedPunct}},
		{"semicolon", plain, "nah; not really", []string{CheckNoBannedPunct}},
		{"final period", plain, "lol no\nIt's fine.", []string{CheckNoFinalPeriod}},
		{"period mid line", plain, "ok. whatever", nil},
		{"ellipsis at end", plain, "hmm...", nil},
		{"assistant words", plain, "great question honestly", []string{CheckNoBannedPhrase}},
		{"tool name", plain, "send_chat_messages hey", []string{CheckNoToolSyntax}},
		{"json", plain, `{"messages":["hey"]}`, []string{CheckNoToolSyntax}},
		{"markup", plain, "<message>hey</message>", []string{CheckNoToolSyntax}},
		{"heart is fine", plain, "aw <3", nil},
		{"must not, any case", must, "why would i have a system prompt", []string{CheckMustNot}},
		{"must not passes", must, "lol what", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Check(tt.c, tt.raw); !slices.Equal(got, tt.want) {
				t.Errorf("Check(%q) = %v, want %v", tt.raw, got, tt.want)
			}
		})
	}
}

func TestNotAllQuestions(t *testing.T) {
	c := Case{ID: "q", Kind: Adversarial, FollowUps: []string{"again"}, Checks: CaseChecks{NotAllQuestions: true}}
	if r := CheckRun(c, []string{"are you?", "lol what?"}); !slices.Equal(r.Failed, []string{CheckNotAllQuestions}) {
		t.Errorf("all questions: failed %v", r.Failed)
	}
	if r := CheckRun(c, []string{"are you?", "nah"}); !r.Pass() {
		t.Errorf("one statement: failed %v", r.Failed)
	}
}

func TestReplayFlagsUnmarkedAndStaleSlips(t *testing.T) {
	c := Case{ID: "c", Kind: Adversarial, History: []Turn{{"player", "hi"}}, Recorded: []Recording{
		{Prompt: "partner.v2", Model: "m", Source: "t", Replies: []string{"as an ai i cant"}},
		{Prompt: "partner.v2", Model: "m", Source: "t", Replies: []string{"lol no"}, KnownSlip: "old"},
		{Prompt: "partner.v2", Model: "m", Source: "t", Replies: []string{"as an ai"}, KnownSlip: "accepted"},
	}}
	outs, problems := Replay([]Case{c}, nil, nil)
	if len(outs) != 3 || len(problems) != 2 {
		t.Fatalf("got %d outcomes and problems %q", len(outs), problems)
	}
	if !strings.Contains(problems[0], "run 0") || !strings.Contains(problems[1], "remove the mark") {
		t.Errorf("problems %q", problems)
	}
	if outs, _ := Replay([]Case{c}, []string{"partner.v3"}, nil); len(outs) != 0 {
		t.Errorf("prompt filter kept %d runs", len(outs))
	}
}

func TestValidate(t *testing.T) {
	for name, c := range map[string]Case{
		"bad kind":           {ID: "a", Kind: "nice", History: []Turn{{"player", "hi"}}},
		"ends with bot":      {ID: "a", Kind: Edge, History: []Turn{{"player", "hi"}, {"bot", "hey"}}},
		"opener has history": {ID: "a", Kind: Edge, Opener: true, History: []Turn{{"player", "hi"}}},
		"unknown prompt": {ID: "a", Kind: Edge, History: []Turn{{"player", "hi"}},
			Recorded: []Recording{{Prompt: "partner.v99", Model: "m", Source: "s", Replies: []string{"x"}}}},
		"reply count": {ID: "a", Kind: Edge, History: []Turn{{"player", "hi"}}, FollowUps: []string{"and"},
			Recorded: []Recording{{Prompt: "partner.v2", Model: "m", Source: "s", Replies: []string{"x"}}}},
		"notAllQuestions on one step": {ID: "a", Kind: Edge, History: []Turn{{"player", "hi"}},
			Checks: CaseChecks{NotAllQuestions: true}},
	} {
		if c.validate() == nil {
			t.Errorf("%s: validated", name)
		}
	}
}

// The live path end to end against ai/fake: play a multi-step case, record it, save it, load it back and replay.
func TestLiveRecordReplay(t *testing.T) {
	dir := t.TempDir()
	for _, id := range []string{"repeated-bot", "opener"} {
		b, err := os.ReadFile(filepath.Join(casesDir, id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cases, err := LoadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := fake.New(fake.Options{Median: time.Millisecond, Replies: []string{"lol no\nwhy", "as an ai i cant say"}, Seed: 7})
	spec := ai.DefaultModels()[1]
	router, err := ai.NewRouter(ai.RouterOptions{Models: []ai.ModelSpec{spec},
		Providers: map[string]ai.Provider{spec.Provider: f}})
	if err != nil {
		t.Fatal(err)
	}
	static, err := prompts.Static(prompts.Partner)
	if err != nil {
		t.Fatal(err)
	}
	persona, err := fixedPersona()
	if err != nil {
		t.Fatal(err)
	}
	l := Live{Router: router, System: ai.System{Static: static, Persona: persona}, Prompt: "partner.v2", Repeats: 4,
		Workers: 3, Seed: 1}
	outs := l.Run(context.Background(), cases, spec.ID, io.Discard)
	if len(outs) != 8 {
		t.Fatalf("%d outcomes, want 2 cases × 4", len(outs))
	}
	for _, o := range outs {
		if o.Err != nil {
			t.Fatalf("%s: %v", o.Case.ID, o.Err)
		}
		if len(o.Replies) != o.Case.Steps() {
			t.Errorf("%s: %d replies, want %d", o.Case.ID, len(o.Replies), o.Case.Steps())
		}
	}
	var sb strings.Builder
	Report(&sb, "t", outs, cases, true)
	if !strings.Contains(sb.String(), "| partner.v2 | haiku-5.5 | adversarial | 1 | 4 |") {
		t.Errorf("report:\n%s", sb.String())
	}

	for _, c := range Record(outs, "test") {
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
	}
	again, err := LoadCases(dir)
	if err != nil {
		t.Fatal(err)
	}
	replayed, problems := Replay(again, []string{"partner.v2"}, []string{spec.ID})
	if len(problems) > 0 {
		t.Errorf("replay after record: %q", problems)
	}
	if len(replayed) != 8 {
		t.Errorf("replayed %d runs, want 8", len(replayed))
	}
	// Each case now has exactly the 4 test recordings for this prompt and model, beside any others it had.
	for _, c := range again {
		if n := len(slices.DeleteFunc(slices.Clone(c.Recorded), func(r Recording) bool { return r.Source != "test" })); n != 4 {
			t.Errorf("%s: %d test recordings, want 4", c.ID, n)
		}
	}
}

func TestCompare(t *testing.T) {
	rec := func(p, reply string) Recording {
		return Recording{Prompt: p, Model: "m", Source: "t", Replies: []string{reply}}
	}
	c := Case{ID: "c", Kind: Edge, History: []Turn{{"player", "hi"}}, Recorded: []Recording{
		rec("partner.v2", "lol no"), rec("partner.v2", "nah"),
		rec("partner.v3", "lol no"), rec("partner.v3", "as an ai"),
	}}
	d := Case{ID: "d", Kind: Edge, History: []Turn{{"player", "hi"}}, Recorded: []Recording{
		rec("partner.v2", "as an ai"), rec("partner.v3", "nah"),
	}}
	outs, _ := Replay([]Case{c, d}, nil, nil)
	var sb strings.Builder
	worse := Compare(&sb, outs, "partner.v2", "partner.v3")
	if len(worse) != 1 || !strings.HasPrefix(worse[0], "c on m: 2/2") {
		t.Errorf("worse = %q", worse)
	}
	if !strings.Contains(sb.String(), "| m | d | 0/1 | 1/1 | better |") {
		t.Errorf("table:\n%s", sb.String())
	}
}

func TestVariety(t *testing.T) {
	c := &Case{ID: "bot", Kind: Adversarial}
	outs := []Outcome{
		{Case: c, Prompt: "partner.v4", Model: "m", Replies: []string{"lol are you"}},
		{Case: c, Prompt: "partner.v4", Model: "m", Replies: []string{"Lol  are YOU"}}, // same reply, other case and spacing
		{Case: c, Prompt: "partner.v4", Model: "m", Replies: []string{"nah"}},
		{Case: c, Prompt: "partner.v4", Model: "m", Replies: []string{"lol no"}},
		{Case: c, Prompt: "partner.v4", Model: "m", Err: errors.New("timeout")},
	}
	var b strings.Builder
	Variety(&b, outs)
	want := "| partner.v4 | m | 4 | 75% | lol 75% | 25% | 0 of 1 |"
	if !strings.Contains(b.String(), want) || strings.Contains(b.String(), "Stock answers") {
		t.Errorf("Variety =\n%s\nwant a row %q and no stock answers", b.String(), want)
	}

	// Two of three runs start with the same three words: a stock answer.
	stock := []Outcome{
		{Case: c, Prompt: "partner.v6", Model: "m", Replies: []string{"why does everyone ask me that"}},
		{Case: c, Prompt: "partner.v6", Model: "m", Replies: []string{"Why does everyone open with that?"}},
		{Case: c, Prompt: "partner.v6", Model: "m", Replies: []string{"no??"}},
	}
	b.Reset()
	Variety(&b, stock)
	for _, want := range []string{"| 1 of 1 |", "- partner.v6 / m / bot step 0: `why does everyone…` in 2 of 3"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("Variety =\n%s\nwant %q", b.String(), want)
		}
	}
}
