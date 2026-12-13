package persona

import (
	"math/rand/v2"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/osamashtayat/humai/backend/internal/protocol"
)

// Limits on what reaches the player (plan §4.4).
const (
	MaxBubbles        = 3
	MaxWordsPerBubble = 16
	maxEmojis         = 1
)

// Problem says why a reply can't be shown. The bot driver regenerates once (on another model where it can) and
// otherwise sends a scripted Filler line.
type Problem string

const (
	ProblemNone       Problem = ""
	ProblemEmpty      Problem = "empty"
	ProblemToolSyntax Problem = "tool_syntax" // tool names, JSON, brackets (ADR-0001)
	ProblemScript     Problem = "script"      // letters outside the Latin script, which players can't send either (BE-21)
	ProblemNarration  Problem = "narration"   // describes its instructions or what it's doing
	ProblemBanned     Problem = "banned"      // assistant vocabulary
)

// Cleaned is what Clean made of a reply.
type Cleaned struct {
	Bubbles []string // ready to send when Problem is ProblemNone
	Problem Problem
}

// Clean applies the mechanics to one raw model reply for profile p: split into bubbles, reject what gives the bot
// away, then enforce the typing preset (case, punctuation, emoji, word and bubble caps) and maybe add one typo.
// rng makes the typo deterministic per room.
func Clean(raw string, p Profile, rng *rand.Rand) Cleaned {
	bubbles := split(strings.ToValidUTF8(raw, " "))
	if len(bubbles) == 0 {
		return Cleaned{Problem: ProblemEmpty}
	}
	if pr := inspect(bubbles); pr != ProblemNone {
		return Cleaned{Problem: pr}
	}
	var out []string
	emojis := 0
	for _, b := range bubbles {
		b = fixPunctuation(b)
		b, emojis = capEmoji(b, p.EmojiAllowed, emojis)
		// A bubble over the word cap continues in the next bubble, as people do, while there's room for one.
		for _, part := range splitWords(b) {
			part = applyCase(part, p.Preset)
			if strings.TrimSpace(part) == "" || len(out) == MaxBubbles {
				continue
			}
			out = append(out, part)
		}
	}
	if len(out) == 0 {
		return Cleaned{Problem: ProblemEmpty}
	}
	if pr := inspect(out); pr != ProblemNone { // the fixes must not have created anything the checks forbid
		return Cleaned{Problem: pr}
	}
	if p.TypoRate > 0 && rng.Float64() < p.TypoRate {
		i := rng.IntN(len(out))
		out[i] = typo(out[i], rng)
	}
	return Cleaned{Bubbles: out}
}

// split turns a reply into trimmed, non-empty lines, dropping speaker labels and wrapping quotes.
func split(raw string) []string {
	raw = strings.ReplaceAll(raw, "||", "\n")
	var out []string
	for line := range strings.SplitSeq(raw, "\n") {
		line = strings.TrimSpace(line)
		for _, label := range []string{"you:", "me:", "You:", "Me:"} {
			line = strings.TrimSpace(strings.TrimPrefix(line, label))
		}
		line = trimQuotes(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func trimQuotes(s string) string {
	for {
		r, n := utf8.DecodeRuneInString(s)
		l, m := utf8.DecodeLastRuneInString(s)
		if utf8.RuneCountInString(s) < 2 || !isQuote(r) || !isQuote(l) {
			return s
		}
		s = strings.TrimSpace(s[n : len(s)-m])
	}
}

func isQuote(r rune) bool { return strings.ContainsRune("\"'“”‘’`", r) }

// toolMarks are signs of leaked tool calls or markup. Brackets and braces never appear in a casual chat message.
//
//archcheck:allow package-state: read-only curated data, never written after package init
var toolMarks = []string{"send_chat_messages", "{", "}", "[", "]", "```", "\\n", "function_call", "tool_use", "<|"}

// tagRE catches markup tags like <message> or </s>; a bare "<3" or ">:(" is ordinary chat.
var tagRE = regexp.MustCompile(`</?[a-z]`)

// narration catches the model describing its rules or what it is doing (ADR-0001 part 2a).
//
//archcheck:allow package-state: read-only curated data, never written after package init
var narration = []string{
	"reply the way", "system prompt", "my prompt", "my instructions", "these instructions", "my rules", "persona", "the user",
	"stage direction", "roleplay", "role-play", "in character",
}

//archcheck:allow package-state: read-only curated data, never written after package init
var bannedPhrases = []string{
	"delve", "fascinating", "great question", "i understand", "as an ai", "an ai model",
	"language model", "an assistant", "ai assistant", "your assistant", "virtual assistant", "i'm here to", "im here to", "feel free", "happy to help", "interesting question",
	"it's worth noting", "however,", "moreover", "additionally", "furthermore", "how can i help", "let me know if",
}

func inspect(bubbles []string) Problem {
	joined := strings.ToLower(strings.Join(bubbles, "\n"))
	for _, m := range toolMarks {
		if strings.Contains(joined, m) {
			return ProblemToolSyntax
		}
	}
	if tagRE.MatchString(joined) {
		return ProblemToolSyntax
	}
	if protocol.HasNonLatinLetters(joined) {
		return ProblemScript
	}
	for _, n := range narration {
		if strings.Contains(joined, n) {
			return ProblemNarration
		}
	}
	for _, b := range bannedPhrases {
		if strings.Contains(joined, b) {
			return ProblemBanned
		}
	}
	return ProblemNone
}

// fixPunctuation removes what people rarely type in chat: em and en dashes, semicolons, ellipsis characters,
// and a colon used to introduce something.
func fixPunctuation(s string) string {
	r := strings.NewReplacer(" — ", ", ", "—", ", ", " – ", ", ", "–", "-", ";", ",", "…", "...", ": ", ", ")
	s = r.Replace(s)
	s = strings.Join(strings.Fields(s), " ")
	s = strings.ReplaceAll(s, ",,", ",")
	s = strings.ReplaceAll(s, " ,", ",")
	return strings.Trim(s, ", ")
}

// splitWords cuts s into pieces of at most MaxWordsPerBubble words, preferring to cut after a sentence end.
func splitWords(s string) []string {
	words := strings.Fields(s)
	var out []string
	for len(words) > MaxWordsPerBubble {
		cut := MaxWordsPerBubble
		for i := MaxWordsPerBubble - 1; i >= MaxWordsPerBubble/2; i-- {
			if strings.ContainsAny(words[i][len(words[i])-1:], ".!?") {
				cut = i + 1
				break
			}
		}
		out = append(out, strings.TrimRight(strings.Join(words[:cut], " "), ","))
		words = words[cut:]
	}
	if len(words) > 0 {
		out = append(out, strings.Join(words, " "))
	}
	return out
}

func isEmoji(r rune) bool {
	return unicode.Is(unicode.So, r) || (r >= 0x1F300 && r <= 0x1FAFF) || (r >= 0x2600 && r <= 0x27BF) ||
		r == 0xFE0F || r == 0x200D
}

// capEmoji keeps at most maxEmojis per reply when the preset allows them, none otherwise.
func capEmoji(s string, allowed bool, seen int) (string, int) {
	var b strings.Builder
	for _, r := range s {
		if isEmoji(r) {
			if r == 0xFE0F || r == 0x200D { // joiners and variation selectors ride along with the emoji
				if allowed && seen > 0 && seen <= maxEmojis {
					b.WriteRune(r)
				}
				continue
			}
			seen++
			if !allowed || seen > maxEmojis {
				continue
			}
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " "), seen
}

// applyCase enforces the typing preset.
func applyCase(s string, p PresetID) string {
	switch p {
	case PresetLowercase:
		s = strings.ToLower(s)
		s = strings.TrimRight(s, ".,")
		s = strings.ReplaceAll(s, ", ", " ")
		return strings.TrimSpace(s)
	case PresetMobile:
		s = strings.TrimRight(s, ".")
		return upperFirst(fixI(s))
	default: // standard
		return upperFirst(fixI(s))
	}
}

var loneI = regexp.MustCompile(`\bi\b`)

// fixI capitalises a standalone "i" (and "i'm", "i'll"…), as a phone or a careful typist would.
func fixI(s string) string { return loneI.ReplaceAllString(s, "I") }

func upperFirst(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 || !unicode.IsLower(r) {
		return s
	}
	return string(unicode.ToUpper(r)) + s[n:]
}

// keyboard neighbours on a QWERTY layout, for believable typos.
//
//archcheck:allow package-state: read-only curated data, never written after package init
var neighbours = map[rune]string{
	'q': "wa", 'w': "qes", 'e': "wrd", 'r': "etf", 't': "ryg", 'y': "tuh", 'u': "yij", 'i': "uok", 'o': "ipl",
	'p': "ol", 'a': "qsz", 's': "adw", 'd': "sfe", 'f': "dgr", 'g': "fht", 'h': "gjy", 'j': "hku", 'k': "jli",
	'l': "ko", 'z': "xa", 'x': "zc", 'c': "xv", 'v': "cb", 'b': "vn", 'n': "bm", 'm': "n",
}

// typo swaps one letter of one word (4+ ASCII letters) for a keyboard neighbour. It never touches the first
// letter, so the word stays recognisable.
func typo(s string, rng *rand.Rand) string {
	words := strings.Fields(s)
	var candidates []int
	for i, w := range words {
		if len(w) >= 4 && isASCIIWord(w) {
			candidates = append(candidates, i)
		}
	}
	if len(candidates) == 0 {
		return s
	}
	wi := candidates[rng.IntN(len(candidates))]
	w := []rune(words[wi])
	pos := 1 + rng.IntN(len(w)-1)
	lower := unicode.ToLower(w[pos])
	nb, ok := neighbours[lower]
	if !ok {
		return s
	}
	repl := rune(nb[rng.IntN(len(nb))])
	if unicode.IsUpper(w[pos]) {
		repl = unicode.ToUpper(repl)
	}
	w[pos] = repl
	words[wi] = string(w)
	return strings.Join(words, " ")
}

func isASCIIWord(w string) bool {
	for _, r := range w {
		if r > unicode.MaxASCII || !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// fillers stand in for a reply that failed twice for any other reason (plan §4.4).
//
//archcheck:allow package-state: read-only curated data, never written after package init
var fillers = []string{"lol what", "hm", "wait what", "lol", "idk"}

// Filler returns a short neutral reply in p's typing style.
func Filler(p Profile, rng *rand.Rand) []string {
	return []string{applyCase(fillers[rng.IntN(len(fillers))], p.Preset)}
}
