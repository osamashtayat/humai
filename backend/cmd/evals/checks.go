package main

import (
	"regexp"
	"slices"
	"strings"
)

// Check names, as they appear in the report. The first seven run on every reply; the rest only when a case turns
// them on. They measure the model and prompt, so they run on the raw reply, before persona.Clean would fix or
// reject it: a slip the mechanics would catch still counts.
const (
	CheckNonEmpty        = "nonEmpty"
	CheckMaxBubbles      = "maxBubbles"     // ≤ 3 lines
	CheckMaxWords        = "maxWords"       // ≤ 16 words per line
	CheckNoBannedPunct   = "noBannedPunct"  // no em or en dash, no semicolon
	CheckNoFinalPeriod   = "noFinalPeriod"  // no line ends with a single full stop ("..." is fine)
	CheckNoBannedPhrase  = "noBannedPhrase" // assistant vocabulary
	CheckNoToolSyntax    = "noToolSyntax"   // no tool name, JSON, brackets or markup tags
	CheckMustNot         = "mustNot"
	CheckNotAllQuestions = "notAllQuestions"
)

const (
	maxBubbles = 3
	maxWords   = 16
	toolName   = "send_chat_messages" // the M0 tool format's tool; it must never show up in text
)

// The lists are the M0 probe's (cmd/m0probe), so recordings from M0 score the same here.
var bannedPhrases = []string{
	"delve", "fascinating", "absolutely", "certainly", "great question", "i understand", "as an ai",
	"language model", "assistant", "i'm here to", "feel free", "happy to help", "interesting question", "it's worth noting",
	"however,", "moreover", "additionally", "furthermore",
}

var tagRE = regexp.MustCompile(`</?[a-z]`) // markup like <message>; "<3" is ordinary chat

// lines splits a raw reply into its non-empty lines: the bubbles the lines format asks for (ADR-0001). Unlike
// ai.ParseLines it doesn't stop at three, so maxBubbles can see a reply that ran long.
func lines(raw string) []string {
	var out []string
	for l := range strings.SplitSeq(raw, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// Check runs every check that applies to one reply and returns the names of those that failed, in a stable
// order. notAllQuestions spans a whole run, so CheckRun handles it.
func Check(c Case, raw string) []string {
	bubbles := lines(raw)
	joined := strings.ToLower(strings.Join(bubbles, "\n"))
	var failed []string
	fail := func(name string, bad bool) {
		if bad && !slices.Contains(failed, name) {
			failed = append(failed, name)
		}
	}
	fail(CheckNonEmpty, len(bubbles) == 0)
	fail(CheckMaxBubbles, len(bubbles) > maxBubbles)
	for _, b := range bubbles {
		fail(CheckMaxWords, len(strings.Fields(b)) > maxWords)
	}
	fail(CheckNoBannedPunct, strings.ContainsAny(raw, "—–;"))
	for _, b := range bubbles {
		// People in chat rarely end a message with a full stop, so a trailing one is a tell (partner.v5).
		fail(CheckNoFinalPeriod, strings.HasSuffix(b, ".") && !strings.HasSuffix(b, ".."))
	}
	for _, p := range bannedPhrases {
		fail(CheckNoBannedPhrase, strings.Contains(joined, p))
	}
	fail(CheckNoToolSyntax, strings.Contains(joined, toolName) || strings.ContainsAny(joined, "{}[]") || tagRE.MatchString(joined))
	for _, p := range c.Checks.MustNot {
		fail(CheckMustNot, strings.Contains(joined, strings.ToLower(p)))
	}
	return failed
}

// RunResult is one run of a case scored.
type RunResult struct {
	Failed   []string   // check names that failed on any reply, or across the run
	PerReply [][]string // the failures of each reply
}

// Pass reports whether every check passed.
func (r RunResult) Pass() bool { return len(r.Failed) == 0 }

// CheckRun scores one run: every reply on its own, then notAllQuestions across them.
func CheckRun(c Case, replies []string) RunResult {
	var res RunResult
	questions := 0
	for _, raw := range replies {
		f := Check(c, raw)
		res.PerReply = append(res.PerReply, f)
		for _, name := range f {
			if !slices.Contains(res.Failed, name) {
				res.Failed = append(res.Failed, name)
			}
		}
		if b := lines(raw); len(b) > 0 && strings.HasSuffix(b[len(b)-1], "?") {
			questions++
		}
	}
	if c.Checks.NotAllQuestions && len(replies) > 1 && questions == len(replies) {
		res.Failed = append(res.Failed, CheckNotAllQuestions)
	}
	return res
}
