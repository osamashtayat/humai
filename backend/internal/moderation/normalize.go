package moderation

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// fold applies NFKC (fullwidth and styled letters become plain ones), lower case, accent removal and lookalike
// letters. The result still has its spaces, digits and punctuation, for the link and phone patterns.
func fold(text string) string {
	t := transform.Chain(norm.NFKC, norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	s, _, err := transform.String(t, text)
	if err != nil {
		s = text
	}
	s = strings.ToLower(s)
	return strings.Map(lookalike, s)
}

// lookalike maps Cyrillic and Greek letters that look like Latin ones, which NFKC leaves alone.
func lookalike(r rune) rune {
	switch r {
	case 'а', 'α':
		return 'a'
	case 'в', 'β':
		return 'b'
	case 'с', 'ϲ':
		return 'c'
	case 'е', 'ё', 'ε':
		return 'e'
	case 'һ':
		return 'h'
	case 'і', 'ї', 'ι':
		return 'i'
	case 'ј':
		return 'j'
	case 'к', 'κ':
		return 'k'
	case 'м':
		return 'm'
	case 'н', 'η':
		return 'n'
	case 'о', 'ο', 'σ':
		return 'o'
	case 'р', 'ρ':
		return 'p'
	case 'ѕ':
		return 's'
	case 'т', 'τ':
		return 't'
	case 'у', 'γ':
		return 'y'
	case 'х', 'χ':
		return 'x'
	case 'ν':
		return 'v'
	case 'ԝ', 'ω':
		return 'w'
	case '’', '‘', 'ʼ', '`':
		return '\''
	}
	return r
}

// leet undoes leetspeak inside a word: digits and symbols that stand for letters.
func leet(r rune) rune {
	switch r {
	case '0':
		return 'o'
	case '1', '!', '|':
		return 'i'
	case '3':
		return 'e'
	case '4', '@':
		return 'a'
	case '5', '$':
		return 's'
	case '6', '9':
		return 'g'
	case '7', '+':
		return 't'
	case '8':
		return 'b'
	}
	return r
}

func isLeet(r rune) bool { return leet(r) != r }

// words splits folded text into the word candidates the list is matched against. Apostrophes are dropped ("i'm" is
// "im"), and leetspeak counts as letters only inside a word: "sh!t" is "shit" but "hi!" is "hi". Each word comes in
// two readings: with leet undone, and with only its letters (so "n1gger" and "$hit" both read as words).
func words(folded string) [][]string {
	var out [][]string
	var cur []rune
	flush := func() {
		if len(cur) == 0 {
			return
		}
		var readings []string
		// Leet symbols at the edges are punctuation ("hi!", "@bob"), unless the word is all symbols and digits.
		trimmed := strings.TrimFunc(string(cur), func(r rune) bool { return !unicode.IsLetter(r) })
		for _, w := range []string{trimmed, string(cur)} {
			r := strings.Map(func(r rune) rune {
				r = leet(r)
				if unicode.IsLetter(r) {
					return r
				}
				return -1
			}, w)
			if r != "" && (len(readings) == 0 || readings[len(readings)-1] != r) {
				readings = append(readings, r)
			}
		}
		if len(readings) > 0 {
			out = append(out, readings)
		}
		cur = cur[:0]
	}
	for _, r := range folded {
		switch {
		case r == '\'':
		case unicode.IsLetter(r) || unicode.IsDigit(r) || isLeet(r):
			cur = append(cur, r)
		default:
			flush()
		}
	}
	flush()
	return out
}

// run is one letter and how many times it repeats.
type run struct {
	r rune
	n int
}

func runs(s string) []run {
	var out []run
	for _, r := range s {
		if len(out) > 0 && out[len(out)-1].r == r {
			out[len(out)-1].n++
			continue
		}
		out = append(out, run{r, 1})
	}
	return out
}

// matches reports whether word is entry with any of its letters repeated more ("fuuuck" for "fuck", but "niger"
// is not "nigger"). With prefix, word may go on after the entry.
func matches(word []run, entry []run, prefix bool) bool {
	if len(word) < len(entry) || (!prefix && len(word) != len(entry)) {
		return false
	}
	for i, e := range entry {
		if word[i].r != e.r || word[i].n < e.n {
			return false
		}
	}
	return true
}
