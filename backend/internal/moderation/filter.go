package moderation

import (
	_ "embed"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"unicode"
)

//go:embed lists/blocked.txt
var blockedList string

// Rule names which check blocked a message, for /metrics. The text itself is never recorded.
type Rule string

const (
	RuleNone       Rule = ""
	RuleWord       Rule = "word"       // a slur, abuse or harassment from the list
	RuleLink       Rule = "link"       // a URL or domain
	RuleContact    Rule = "contact"    // an e-mail address, phone number or social handle
	RuleSpam       Rule = "spam"       // one letter or word repeated over and over
	RuleClassifier Rule = "classifier" // the optional external classifier
)

// Rules lists every rule that can block, for metrics labels.
func Rules() []Rule { return []Rule{RuleWord, RuleLink, RuleContact, RuleSpam, RuleClassifier} }

// Classifier is an optional second opinion after the built-in rules pass (off by default). Blocked runs on the room
// goroutine for every message, so it must answer fast and fail open; a remote model belongs behind a local cache or
// queue, not here.
type Classifier interface {
	Blocked(text string) bool
}

// Options configures a Filter.
type Options struct {
	Classifier Classifier // nil: none
}

type entry struct {
	words  [][]run // one for a word, several for a phrase
	prefix bool    // the last word may go on ("nigger*")
}

// Filter checks chat text. It is safe for concurrent use: after New it only reads its lists and adds to counters.
type Filter struct {
	entries    []entry
	classifier Classifier
	blocked    map[Rule]*atomic.Uint64
}

// New parses the embedded word list.
func New(o Options) (*Filter, error) {
	f := &Filter{classifier: o.Classifier, blocked: map[Rule]*atomic.Uint64{}}
	for _, r := range Rules() {
		f.blocked[r] = new(atomic.Uint64)
	}
	for i, line := range strings.Split(blockedList, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		e := entry{}
		if p, ok := strings.CutSuffix(line, "*"); ok {
			e.prefix, line = true, p
		}
		for _, w := range strings.Fields(line) {
			for _, r := range w {
				if r < 'a' || r > 'z' {
					return nil, fmt.Errorf("moderation: blocked.txt line %d: %q is not lower-case a-z", i+1, w)
				}
			}
			e.words = append(e.words, runs(w))
		}
		f.entries = append(f.entries, e)
	}
	return f, nil
}

// Allow reports whether text may be relayed. It implements session.Moderator.
func (f *Filter) Allow(text string) bool {
	r := f.Check(text)
	if r != RuleNone {
		f.blocked[r].Add(1)
	}
	return r == RuleNone
}

// Blocked returns how many messages each rule has blocked since start.
func (f *Filter) Blocked() map[Rule]uint64 {
	out := make(map[Rule]uint64, len(f.blocked))
	for r, n := range f.blocked {
		out[r] = n.Load()
	}
	return out
}

// Check returns the first rule text breaks, or RuleNone. It doesn't count.
func (f *Filter) Check(text string) Rule {
	folded := fold(text)
	switch {
	case f.hasListed(folded):
		return RuleWord
	case hasContact(folded): // before links: an e-mail address has a domain in it
		return RuleContact
	case hasLink(folded):
		return RuleLink
	case isSpam(folded):
		return RuleSpam
	case f.classifier != nil && f.classifier.Blocked(text):
		return RuleClassifier
	}
	return RuleNone
}

func (f *Filter) hasListed(folded string) bool {
	ws := words(folded)
	cand := make([][][]run, 0, len(ws)+2)
	for _, readings := range ws {
		rs := make([][]run, len(readings))
		for i, r := range readings {
			rs[i] = runs(r)
		}
		cand = append(cand, rs)
	}
	// Spaced-out letters ("n i g g e r", "n.i.g.g.e.r") read as one word, and so do two halves ("nig ger").
	var extra [][][]run
	var letters strings.Builder
	singles := 0
	endSingles := func() {
		if singles >= 3 {
			extra = append(extra, [][]run{runs(letters.String())})
		}
		letters.Reset()
		singles = 0
	}
	for i, readings := range ws {
		if len([]rune(readings[0])) == 1 {
			letters.WriteString(readings[0])
			singles++
		} else {
			endSingles()
		}
		if prev := ws[max(i-1, 0)][0]; i > 0 && len([]rune(prev)) >= 3 && len([]rune(readings[0])) >= 3 {
			extra = append(extra, [][]run{runs(prev + readings[0])}) // "go ok" stays two words
		}
	}
	endSingles()

	for _, e := range f.entries {
		if len(e.words) == 1 {
			for _, c := range cand {
				if anyMatch(c, e.words[0], e.prefix) {
					return true
				}
			}
			for _, c := range extra { // joined halves only count as a whole listed word
				if anyMatch(c, e.words[0], false) {
					return true
				}
			}
			continue
		}
		for i := 0; i+len(e.words) <= len(cand); i++ {
			ok := true
			for j, w := range e.words {
				last := j == len(e.words)-1
				if !anyMatch(cand[i+j], w, e.prefix && last) {
					ok = false
					break
				}
			}
			if ok {
				return true
			}
		}
	}
	return false
}

func anyMatch(readings [][]run, entry []run, prefix bool) bool {
	for _, w := range readings {
		if matches(w, entry, prefix) {
			return true
		}
	}
	return false
}

var (
	urlRe = regexp.MustCompile(`https?\s*:\s*/\s*/|\bwww\s*\.|` +
		`\b[a-z0-9][a-z0-9-]*\s?(?:\.|\(\s*dot\s*\)|\[\s*dot\s*\])\s?` +
		`(?:com|net|org|io|gg|xyz|ru|tv|ly|app|link|site|info|biz|uk|de|online|shop|live|club|top|cc|to|be|cn)\b`)
	// "example dot com": the word before must not be a filler ("the dot com bubble").
	dotWordRe = regexp.MustCompile(`\b([a-z0-9-]{2,})\s+dot\s+(?:com|net|org|io|gg|xyz|ru)\b`)
	emailRe   = regexp.MustCompile(`[a-z0-9._%+-]+\s?(?:@|\(\s*at\s*\)|\[\s*at\s*\])\s?[a-z0-9-]+\s?(?:\.|\bdot\b)\s?[a-z]{2,}`)
	phoneRe   = regexp.MustCompile(`\+?\d(?:[\s\-.()/]{0,2}\d){6,}`)
	handleRe  = regexp.MustCompile(`(?:^|\s)@[a-z0-9_.]{3,}`)
	platforms = regexp.MustCompile(`\b(?:snap|snapchat|insta|instagram|ig|telegram|tg|whatsapp|discord|kik|tiktok|onlyfans|twitter|x|reddit|wechat|line|signal|threads|bsky|bluesky)\b`)
)

func hasLink(folded string) bool {
	if urlRe.MatchString(folded) {
		return true
	}
	for _, m := range dotWordRe.FindAllStringSubmatch(folded, -1) {
		switch m[1] {
		case "the", "a", "an", "that", "this", "of", "and", "or":
		default:
			return true
		}
	}
	return false
}

func hasContact(folded string) bool {
	if emailRe.MatchString(folded) || phoneRe.MatchString(folded) {
		return true
	}
	// An @handle is only contact info next to a platform name ("my insta is @x"); "@you" alone is just chat.
	return handleRe.MatchString(folded) && platforms.MatchString(folded)
}

// Spam thresholds: far past what people type for emphasis ("hahahaha", "nooooo", "no no no").
const (
	maxRuneRun  = 15
	maxWordRuns = 8
)

func isSpam(folded string) bool {
	var last rune
	n := 0
	for _, r := range folded {
		if unicode.IsSpace(r) {
			continue
		}
		if r == last {
			n++
			if n >= maxRuneRun {
				return true
			}
			continue
		}
		last, n = r, 1
	}
	prev, same := "", 0
	for _, w := range strings.Fields(folded) {
		if w == prev {
			same++
			if same >= maxWordRuns {
				return true
			}
			continue
		}
		prev, same = w, 1
	}
	return false
}
