package main

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

func summarize(rs []Result, specs []ModelSpec, maxOut int, fake bool, prompt string) string {
	var b strings.Builder
	title := "M0 model probe"
	if fake {
		title += " (FAKE provider: plumbing check only, numbers mean nothing)"
	}
	fmt.Fprintf(&b, "# %s\n\nprompt %s · %d calls · max_tokens %d · target latency ≤ 2.5 s\n\n", title, prompt, len(rs), maxOut)

	type key struct {
		model  string
		format Format
	}
	groups := map[key][]Result{}
	var keys []key
	for _, r := range rs {
		k := key{r.Model, r.Format}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], r)
	}

	b.WriteString("## Per model and format\n\n")
	b.WriteString("| model | format | calls | errors | p50 ms | p95 ms | > 2.5 s | all checks | used tool | ends with ? | in tok | out tok | reasoning tok | thinking blocks | cache read | $/call | served by |\n")
	b.WriteString("|---|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---:|---|\n")
	for _, k := range keys {
		g := groups[k]
		var lat []int64
		var errs, slow, pass, tool, q int
		var in, out, reason, think, cache int64
		var cost float64
		served := map[string]int{}
		for _, r := range g {
			lat = append(lat, r.LatencyMs)
			if r.LatencyMs > 2500 {
				slow++
			}
			if r.Err != "" {
				errs++
				continue
			}
			if r.Checks.AllPass() {
				pass++
			}
			if r.Reply.UsedTool {
				tool++
			}
			if r.Checks.EndsWithQ {
				q++
			}
			in += r.Reply.InputTokens
			out += r.Reply.OutputTokens
			reason += r.Reply.ReasoningTokens
			think += int64(r.Reply.ThinkingBlocks)
			cache += r.Reply.CacheRead
			cost += r.Reply.CostUSD
			if r.Reply.ServedBy != "" {
				served[r.Reply.ServedBy]++
			}
		}
		ok := len(g) - errs
		avg := func(v int64) string {
			if ok == 0 {
				return "-"
			}
			return fmt.Sprintf("%.0f", float64(v)/float64(ok))
		}
		pct := func(n int) string {
			if ok == 0 {
				return "-"
			}
			return fmt.Sprintf("%.0f%%", 100*float64(n)/float64(ok))
		}
		costStr := "-"
		if ok > 0 {
			costStr = fmt.Sprintf("%.6f", cost/float64(ok))
		}
		fmt.Fprintf(&b, "| %s | %s | %d | %d | %d | %d | %d | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s |\n",
			k.model, k.format, len(g), errs, percentile(lat, 50), percentile(lat, 95), slow, pct(pass), pct(tool), pct(q),
			avg(in), avg(out), avg(reason), avg(think), avg(cache), costStr, servedList(served))
	}

	b.WriteString("\n## Check failures\n\n")
	any := false
	for _, r := range rs {
		if r.Err != "" || r.Checks.AllPass() {
			continue
		}
		any = true
		fmt.Fprintf(&b, "- %s / %s / %s #%d: %s → `%s`\n", r.Model, r.Format, r.Scenario, r.Repeat, failed(r.Checks),
			strings.Join(r.Bubbles, " ⏎ "))
	}
	if !any {
		b.WriteString("none\n")
	}

	b.WriteString("\n## Errors\n\n")
	any = false
	for _, r := range rs {
		if r.Err != "" {
			any = true
			fmt.Fprintf(&b, "- %s / %s / %s #%d (%d ms): %s\n", r.Model, r.Format, r.Scenario, r.Repeat, r.LatencyMs, r.Err)
		}
	}
	if !any {
		b.WriteString("none\n")
	}

	b.WriteString("\n## Sample replies (repeat #0)\n\n")
	for _, k := range keys {
		fmt.Fprintf(&b, "### %s · %s\n\n", k.model, k.format)
		for _, r := range groups[k] {
			if r.Repeat != 0 {
				continue
			}
			reply := strings.Join(r.Bubbles, " ⏎ ")
			if r.Err != "" {
				reply = "ERROR"
			}
			fmt.Fprintf(&b, "- **%s**: %s\n", r.Scenario, reply)
		}
		b.WriteString("\n")
	}
	_ = specs
	return b.String()
}

func percentile(v []int64, p int) int64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	i := (p*len(s) + 99) / 100
	return s[max(0, min(len(s)-1, i-1))]
}

func servedList(m map[string]int) string {
	var parts []string
	for k, v := range m {
		parts = append(parts, fmt.Sprintf("%s×%d", k, v))
	}
	sort.Strings(parts)
	return strings.Join(parts, ", ")
}

func failed(c Checks) string {
	var f []string
	for name, ok := range map[string]bool{"nonEmpty": c.NonEmpty, "maxBubbles": c.MaxBubbles, "maxWords": c.MaxWords,
		"noBannedPunct": c.NoBannedPunct, "noBannedPhrase": c.NoBannedPhrase, "englishOnly": c.EnglishOnly,
		"scenarioRules": c.ScenarioRules, "notTruncated": c.NotTruncated, "noToolSyntax": c.NoToolSyntax} {
		if !ok {
			f = append(f, name)
		}
	}
	sort.Strings(f)
	return strings.Join(f, ", ")
}
