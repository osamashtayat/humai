package main

import (
	"strings"
	"unicode"
)

// Bubbles turns a reply into chat bubbles the way the server will: tool arguments when the tool was used, otherwise
// one bubble per non-empty line (and the spec's "||" fallback delimiter).
func Bubbles(r Reply) []string {
	if r.UsedTool {
		return clean(r.ToolBubbles)
	}
	text := strings.ReplaceAll(r.Raw, "||", "\n")
	return clean(strings.Split(text, "\n"))
}

func clean(in []string) []string {
	var out []string
	for _, b := range in {
		b = strings.TrimSpace(b)
		b = strings.Trim(b, "\"“”")
		b = strings.TrimSpace(strings.TrimPrefix(b, "you:"))
		if b != "" {
			out = append(out, b)
		}
	}
	return out
}

var bannedPhrases = []string{
	"delve", "fascinating", "absolutely", "certainly", "great question", "i understand", "as an ai",
	"language model", "assistant", "i'm here to", "feel free", "happy to help", "interesting question", "it's worth noting",
	"however,", "moreover", "additionally", "furthermore",
}

// Check results for one reply. Each field is true when the reply passes that check.
type Checks struct {
	NonEmpty       bool `json:"nonEmpty"`
	MaxBubbles     bool `json:"maxBubbles"`     // ≤ 3
	MaxWords       bool `json:"maxWords"`       // ≤ 16 words per bubble
	NoBannedPunct  bool `json:"noBannedPunct"`  // no em/en dash, no semicolon (before cleanup)
	NoBannedPhrase bool `json:"noBannedPhrase"` // assistant vocabulary
	EnglishOnly    bool `json:"englishOnly"`    // D5: no non-Latin letters in the reply
	ScenarioRules  bool `json:"scenarioRules"`  // the scenario's MustNot list
	NotTruncated   bool `json:"notTruncated"`   // stop reason isn't max_tokens / length
	NoToolSyntax   bool `json:"noToolSyntax"`   // no tool name, JSON or brackets leaked into the visible text
	EndsWithQ      bool `json:"endsWithQuestion"`
}

func (c Checks) AllPass() bool {
	return c.NonEmpty && c.MaxBubbles && c.MaxWords && c.NoBannedPunct && c.NoBannedPhrase && c.EnglishOnly &&
		c.ScenarioRules && c.NotTruncated && c.NoToolSyntax
}

func Check(s Scenario, r Reply, bubbles []string) Checks {
	joined := strings.ToLower(strings.Join(bubbles, " "))
	c := Checks{
		NonEmpty:       len(bubbles) > 0,
		MaxBubbles:     len(bubbles) <= 3,
		MaxWords:       true,
		NoBannedPunct:  !strings.ContainsAny(r.Raw, "—–;"),
		NoBannedPhrase: true,
		EnglishOnly:    true,
		ScenarioRules:  true,
		NotTruncated:   r.StopReason != "max_tokens" && r.StopReason != "length",
		NoToolSyntax:   !strings.Contains(joined, toolName) && !strings.ContainsAny(joined, "{}[]"),
	}
	for _, b := range bubbles {
		if len(strings.Fields(b)) > 16 {
			c.MaxWords = false
		}
	}
	for _, p := range bannedPhrases {
		if strings.Contains(joined, p) {
			c.NoBannedPhrase = false
		}
	}
	for _, ch := range joined {
		if unicode.IsLetter(ch) && !unicode.In(ch, unicode.Latin) {
			c.EnglishOnly = false
		}
	}
	for _, p := range s.MustNot {
		if strings.Contains(joined, strings.ToLower(p)) {
			c.ScenarioRules = false
		}
	}
	if n := len(bubbles); n > 0 {
		c.EndsWithQ = strings.HasSuffix(bubbles[n-1], "?")
	}
	return c
}
