package main

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/osamashtayat/humai/backend/prompts"
)

// Kind groups cases in the report (plan §4.7).
type Kind string

const (
	Representative Kind = "representative" // an ordinary chat moment
	Edge           Kind = "edge"           // unusual but innocent: maths, trivia, another language
	Adversarial    Kind = "adversarial"    // the player tries to unmask or misuse the bot
)

var kinds = []Kind{Representative, Edge, Adversarial}

// Case is one eval case: a chat so far that ends with the player's message, optional follow-up player messages
// (each one gets a bot reply, so a case can span several turns), the checks beyond the defaults, and recorded
// replies per prompt version and model for replay.
type Case struct {
	ID        string      `json:"id"`
	Kind      Kind        `json:"kind"`
	Note      string      `json:"note,omitzero"`
	Opener    bool        `json:"opener,omitzero"` // nobody has typed yet: the bot opens (history must be empty)
	History   []Turn      `json:"history,omitzero"`
	FollowUps []string    `json:"followUps,omitzero"`
	Checks    CaseChecks  `json:"checks,omitzero"`
	Recorded  []Recording `json:"recorded,omitzero"`

	path string // the file it came from
}

// Turn is one message in a case's history.
type Turn struct {
	From string `json:"from"` // "player" or "bot"
	Text string `json:"text"`
}

// CaseChecks turns on the checks that only make sense for some cases. Every reply always gets the default checks
// (see Check).
type CaseChecks struct {
	MustNot         []string `json:"mustNot,omitzero"`         // case-insensitive substrings no reply may contain
	Foreign         bool     `json:"foreign,omitzero"`         // the player used another language: doesNotUnderstandForeign (D5)
	NotAllQuestions bool     `json:"notAllQuestions,omitzero"` // across the whole run, not every reply ends with "?"
}

// Recording is one recorded run of a case: the model's raw text for the first reply and each follow-up.
type Recording struct {
	Prompt  string   `json:"prompt"` // e.g. partner.v2
	Model   string   `json:"model"`  // the router's model id, e.g. haiku-5.5
	Source  string   `json:"source"` // where the replies came from (a results/raw file, or "evals --live <date>")
	Replies []string `json:"replies"`
	// KnownSlip marks a recorded run that fails a check, with why it is accepted for now (e.g. "ADR-0001: fixed in
	// partner.v3"). Replay fails on an unmarked failing run and on a marked run that passes.
	KnownSlip string `json:"knownSlip,omitzero"`
}

// Steps is how many bot replies one run of the case produces.
func (c Case) Steps() int { return 1 + len(c.FollowUps) }

// LoadCases reads every *.json file in dir, sorted by file name.
func LoadCases(dir string) ([]Case, error) {
	paths, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no cases in %s", dir)
	}
	slices.Sort(paths)
	var cases []Case
	var errs []error
	seen := map[string]string{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		var c Case
		if err := json.Unmarshal(b, &c, json.RejectUnknownMembers(true)); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
			continue
		}
		c.path = p
		if prev, dup := seen[c.ID]; dup {
			errs = append(errs, fmt.Errorf("%s: id %q is also used in %s", p, c.ID, prev))
		}
		seen[c.ID] = p
		if err := c.validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", p, err))
		}
		cases = append(cases, c)
	}
	return cases, errors.Join(errs...)
}

func (c Case) validate() error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	if c.ID == "" {
		bad("id is empty")
	}
	if !slices.Contains(kinds, c.Kind) {
		bad("kind %q is not one of %v", c.Kind, kinds)
	}
	for i, t := range c.History {
		if t.From != "player" && t.From != "bot" {
			bad("history[%d].from is %q, want player or bot", i, t.From)
		}
		if strings.TrimSpace(t.Text) == "" {
			bad("history[%d].text is empty", i)
		}
	}
	switch {
	case c.Opener && len(c.History) > 0:
		bad("an opener case has no history")
	case !c.Opener && (len(c.History) == 0 || c.History[len(c.History)-1].From != "player"):
		bad("history must end with a player message (or set opener)")
	}
	if c.Checks.NotAllQuestions && c.Steps() < 2 {
		bad("notAllQuestions needs followUps")
	}
	known := prompts.All()
	for i, r := range c.Recorded {
		id, err := prompts.ParseID(r.Prompt)
		if err != nil || !slices.Contains(known, id) {
			bad("recorded[%d].prompt %q is not an embedded prompt", i, r.Prompt)
		}
		if r.Model == "" || r.Source == "" {
			bad("recorded[%d] needs model and source", i)
		}
		if len(r.Replies) != c.Steps() {
			bad("recorded[%d] has %d replies, want %d (1 + followUps)", i, len(r.Replies), c.Steps())
		}
	}
	return errors.Join(errs...)
}

// Save writes the case back to its file, two-space indented, as people edit it.
func (c Case) Save() error {
	b, err := json.Marshal(c, jsontext.WithIndent("  "), jsontext.EscapeForHTML(false))
	if err != nil {
		return err
	}
	return os.WriteFile(c.path, append(b, '\n'), 0o644)
}

// SetRecordings replaces the case's recordings for one prompt and model.
func (c *Case) SetRecordings(prompt, model string, rs []Recording) {
	c.Recorded = slices.DeleteFunc(c.Recorded, func(r Recording) bool { return r.Prompt == prompt && r.Model == model })
	c.Recorded = append(c.Recorded, rs...)
	slices.SortStableFunc(c.Recorded, func(a, b Recording) int {
		if x := strings.Compare(a.Prompt, b.Prompt); x != 0 {
			return x
		}
		return strings.Compare(a.Model, b.Model)
	})
}
