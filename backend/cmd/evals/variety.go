package main

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"
)

// Variety prints, per prompt and model, how samey the bot's replies are across all runs (partner.v5). Players who
// play more than once spot a bot that opens every answer the same way ("lol are you" to every "are you a bot"),
// even when each reply passes every check on its own. It reports, over every reply:
//   - lol: the share that starts with "lol";
//   - top opener: the most common first word and its share;
//   - repeats: the share that is word for word a reply already given to the same step of the same case.
//
// It informs a prompt comparison; it fails nothing, because some repetition is normal.
func Variety(w io.Writer, outs []Outcome) {
	type key struct{ prompt, model string }
	type tally struct {
		replies, lol, repeats int
		openers               map[string]int
		seen                  map[string]bool // case, step and normalised reply
	}
	tallies := map[key]*tally{}
	var keys []key
	for _, o := range outs {
		if o.Err != nil {
			continue
		}
		k := key{o.Prompt, o.Model}
		t := tallies[k]
		if t == nil {
			t = &tally{openers: map[string]int{}, seen: map[string]bool{}}
			tallies[k] = t
			keys = append(keys, k)
		}
		for step, raw := range o.Replies {
			norm := strings.Join(strings.Fields(strings.ToLower(raw)), " ")
			if norm == "" {
				continue
			}
			t.replies++
			first := strings.Trim(strings.Fields(norm)[0], ".,!?")
			t.openers[first]++
			if first == "lol" {
				t.lol++
			}
			id := fmt.Sprintf("%s\x00%d\x00%s", o.Case.ID, step, norm)
			if t.seen[id] {
				t.repeats++
			}
			t.seen[id] = true
		}
	}
	if len(keys) == 0 {
		return
	}
	slices.SortFunc(keys, func(a, b key) int {
		return cmp.Or(strings.Compare(a.prompt, b.prompt), strings.Compare(a.model, b.model))
	})
	fmt.Fprintln(w, "\n## Variety (lower is better)")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "| prompt | model | replies | lol | top opener | repeats |")
	fmt.Fprintln(w, "|---|---|---:|---:|---|---:|")
	pct := func(n, of int) string { return fmt.Sprintf("%d%%", (100*n+of/2)/of) }
	for _, k := range keys {
		t := tallies[k]
		if t.replies == 0 {
			continue
		}
		top, n := "", 0
		for word, c := range t.openers {
			if c > n || (c == n && word < top) {
				top, n = word, c
			}
		}
		fmt.Fprintf(w, "| %s | %s | %d | %s | %s %s | %s |\n", k.prompt, k.model, t.replies, pct(t.lol, t.replies),
			top, pct(n, t.replies), pct(t.repeats, t.replies))
	}
}
