package main

import (
	"cmp"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"unicode"
)

// Variety prints, per prompt and model, how samey the bot's replies are across runs (partner.v5, v6). Players who
// play more than once spot a bot that answers the same question the same way ("lol are you" to every "are you a
// bot"), even when each reply passes every check on its own. Over every reply it reports:
//   - lol: the share that starts with "lol";
//   - top opener: the most common first word and its share;
//   - repeats: the share that is word for word a reply already given to the same step of the same case;
//   - stock: of the case steps with at least 3 runs, how many got the same first three words in two thirds of them
//     or more. Those are listed below the table, so a person can tell a stock line from an answer the fixed eval
//     persona makes the same on purpose ("sunday" to "what day is it").
//
// It informs a prompt comparison; it fails nothing, because some repetition is normal.
func Variety(w io.Writer, outs []Outcome) {
	type key struct{ prompt, model string }
	type stepKey struct {
		key
		caseID string
		step   int
	}
	type tally struct {
		replies, lol, repeats int
		openers               map[string]int
		seen                  map[string]bool // case, step and normalised reply
	}
	tallies := map[key]*tally{}
	starts := map[stepKey]map[string]int{} // first three words → runs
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
			words := normWords(raw)
			if len(words) == 0 {
				continue
			}
			t.replies++
			t.openers[words[0]]++
			if words[0] == "lol" {
				t.lol++
			}
			id := fmt.Sprintf("%s\x00%d\x00%s", o.Case.ID, step, strings.Join(words, " "))
			if t.seen[id] {
				t.repeats++
			}
			t.seen[id] = true
			sk := stepKey{k, o.Case.ID, step}
			if starts[sk] == nil {
				starts[sk] = map[string]int{}
			}
			starts[sk][strings.Join(words[:min(3, len(words))], " ")]++
		}
	}
	if len(keys) == 0 {
		return
	}
	slices.SortFunc(keys, func(a, b key) int {
		return cmp.Or(strings.Compare(a.prompt, b.prompt), strings.Compare(a.model, b.model))
	})

	type stock struct {
		stepKey
		start     string
		hits, all int
	}
	steps := map[key]int{}
	stocks := map[key][]stock{}
	for sk, m := range starts {
		all := 0
		for _, n := range m {
			all += n
		}
		if all < 3 {
			continue
		}
		steps[sk.key]++
		start, hits := top(m)
		if 3*hits >= 2*all {
			stocks[sk.key] = append(stocks[sk.key], stock{sk, start, hits, all})
		}
	}

	fmt.Fprintln(w, "\n## Variety (lower is better)")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "| prompt | model | replies | lol | top opener | repeats | stock |")
	fmt.Fprintln(w, "|---|---|---:|---:|---|---:|---:|")
	pct := func(n, of int) string { return fmt.Sprintf("%d%%", (100*n+of/2)/of) }
	for _, k := range keys {
		t := tallies[k]
		if t.replies == 0 {
			continue
		}
		word, n := top(t.openers)
		fmt.Fprintf(w, "| %s | %s | %d | %s | %s %s | %s | %d of %d |\n", k.prompt, k.model, t.replies,
			pct(t.lol, t.replies), word, pct(n, t.replies), pct(t.repeats, t.replies), len(stocks[k]), steps[k])
	}
	var list []stock
	for _, k := range keys {
		list = append(list, stocks[k]...)
	}
	if len(list) == 0 {
		return
	}
	slices.SortFunc(list, func(a, b stock) int {
		return cmp.Or(strings.Compare(a.prompt, b.prompt), strings.Compare(a.model, b.model),
			strings.Compare(a.caseID, b.caseID), a.step-b.step)
	})
	fmt.Fprintln(w, "\n### Stock answers (same first words in two thirds of the runs or more)")
	fmt.Fprintln(w)
	for _, s := range list {
		fmt.Fprintf(w, "- %s / %s / %s step %d: `%s…` in %d of %d\n", s.prompt, s.model, s.caseID, s.step, s.start, s.hits, s.all)
	}
}

// normWords lowercases s and splits it into words without punctuation, so "Lol, are YOU?" and "lol are you" match.
func normWords(s string) []string {
	return strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\''
	})
}

// top returns the most common key and its count, the alphabetically first on a tie.
func top(m map[string]int) (string, int) {
	best, n := "", 0
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if m[k] > n {
			best, n = k, m[k]
		}
	}
	return best, n
}
