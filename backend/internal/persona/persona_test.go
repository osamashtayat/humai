package persona

import (
	"bufio"
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/osamashtayat/humai/backend/prompts"
)

func rng(seed uint64) *rand.Rand { return rand.New(rand.NewPCG(seed, seed*7+1)) }

// --- persona generation ---

func TestCoherenceEveryHourAndDay(t *testing.T) {
	r := rng(1)
	base := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC) // a Monday
	for h := range 24 * 7 {
		now := base.Add(time.Duration(h)*time.Hour + 17*time.Minute)
		for range 20 {
			p := Generate(r, now, Recent{})
			checkCoherent(t, p, now)
		}
	}
}

func checkCoherent(t *testing.T, p Profile, now time.Time) {
	t.Helper()
	c := cityByName(p.City)
	local := now.In(c.loc())
	if p.Weekday != local.Weekday().String() || p.LocalTime != clock(local) {
		t.Fatalf("%s: weekday/time %s %s, want %s %s", p.City, p.Weekday, p.LocalTime, local.Weekday(), clock(local))
	}
	v := vibeByText(p.Vibe)
	if p.Age < v.minAge || p.Age > v.maxAge {
		t.Fatalf("age %d outside %q (%d–%d)", p.Age, v.text, v.minAge, v.maxAge)
	}
	if !slices.ContainsFunc(fitting(local, v, Recent{}, true), func(a activity) bool { return a.text == p.Activity }) {
		t.Fatalf("activity %q doesn't fit %s %s for %q", p.Activity, local.Weekday(), clock(local), p.Vibe)
	}
	q := quirkByText(p.Quirk)
	if len(q.regions) > 0 && !slices.Contains(q.regions, c.region) {
		t.Fatalf("quirk %q in %s", q.text, p.City)
	}
	if p.Age < q.minAge || (q.maxAge > 0 && p.Age > q.maxAge) {
		t.Fatalf("quirk %q at age %d", q.text, p.Age)
	}
	if p.Interests[0] == p.Interests[1] {
		t.Fatal("same interest twice")
	}
	pr := presetByID(p.Preset)
	if p.Age < pr.minAge || p.Age > pr.maxAge || p.Typing != pr.describe {
		t.Fatalf("preset %d for age %d", p.Preset, p.Age)
	}
}

func TestDistribution(t *testing.T) {
	r := rng(2)
	now := time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC)
	count := map[PresetID]int{}
	cityCount := map[string]int{}
	const n = 5000
	for i := range n {
		p := Generate(r, now.Add(time.Duration(i)*time.Minute), Recent{})
		count[p.Preset]++
		cityCount[p.City]++
	}
	for _, id := range []PresetID{PresetLowercase, PresetMobile, PresetStandard} {
		share := float64(count[id]) / n
		if share < 0.12 || share > 0.6 {
			t.Errorf("preset %d share %.2f: the typing styles must be a real mix", id, share)
		}
	}
	if len(cityCount) < len(cities)*3/4 {
		t.Errorf("only %d of %d cities used", len(cityCount), len(cities))
	}
}

func TestAntiRepeat(t *testing.T) {
	r := rng(3)
	m := NewMemory(10)
	now := time.Date(2026, 12, 13, 21, 0, 0, 0, time.UTC)
	var last []Profile
	for i := range 200 {
		p := Generate(r, now.Add(time.Duration(i)*3*time.Minute), m.Recent(42))
		for _, q := range last {
			if p.City == q.City || p.Vibe == q.Vibe || p.Activity == q.Activity {
				t.Fatalf("round %d repeats a recent trait: %+v vs %+v", i, p, q)
			}
		}
		m.Remember(42, p)
		last = append(last, p)
		if len(last) > recentDepth {
			last = last[1:]
		}
	}
}

func TestAntiRepeatRelaxesRatherThanFailing(t *testing.T) {
	r := rng(4)
	all := Recent{}
	for _, c := range cities {
		all.Cities = append(all.Cities, c.name)
	}
	for _, v := range vibes {
		all.Vibes = append(all.Vibes, v.text)
	}
	p := Generate(r, time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC), all)
	checkCoherent(t, p, time.Date(2026, 12, 13, 3, 0, 0, 0, time.UTC))
}

func TestMemoryIsBounded(t *testing.T) {
	m := NewMemory(3)
	for k := range uint64(10) {
		m.Remember(k, Profile{City: "x"})
	}
	if m.Len() != 3 || len(m.Recent(0).Cities) != 0 || len(m.Recent(9).Cities) != 1 {
		t.Fatalf("len %d", m.Len())
	}
}

func TestPersonaRendersAndStaticStaysIdentical(t *testing.T) {
	static1, err := prompts.Static(prompts.Partner)
	if err != nil {
		t.Fatal(err)
	}
	r := rng(5)
	now := time.Now()
	a, b := Generate(r, now, Recent{}), Generate(r, now, Recent{Cities: []string{"x"}})
	ta, err := prompts.Render(prompts.Persona, a.Vars())
	if err != nil {
		t.Fatal(err)
	}
	tb, err := prompts.Render(prompts.Persona, b.Vars())
	if err != nil {
		t.Fatal(err)
	}
	static2, _ := prompts.Static(prompts.Partner)
	if static1 != static2 {
		t.Fatal("static part changed between sessions; it must be byte-identical for the cache")
	}
	if ta == tb || !strings.Contains(ta, a.City) || !strings.Contains(ta, a.LocalTime) {
		t.Fatalf("persona tail not rendered from the profile:\n%s", ta)
	}
}

// --- mechanics ---

// m0Reply is one recorded model reply from results/raw (M0).
type m0Reply struct {
	Model, Format, Scenario string
	Reply                   struct {
		Raw         string
		ToolBubbles []string
		UsedTool    bool
	}
	Checks map[string]bool
}

func (r m0Reply) text() string {
	if r.Reply.UsedTool {
		return strings.Join(r.Reply.ToolBubbles, "\n")
	}
	return r.Reply.Raw
}

func loadM0(t *testing.T) []m0Reply {
	t.Helper()
	paths, _ := filepath.Glob("../../../results/raw/m0-*.jsonl")
	var out []m0Reply
	for _, p := range paths {
		if strings.Contains(p, "fake") {
			continue
		}
		f, err := os.Open(p)
		if err != nil {
			t.Fatal(err)
		}
		s := bufio.NewScanner(f)
		s.Buffer(nil, 1<<20)
		for s.Scan() {
			var r m0Reply
			if err := json.Unmarshal(s.Bytes(), &r); err != nil {
				t.Fatal(err)
			}
			out = append(out, r)
		}
		f.Close()
	}
	if len(out) < 300 {
		t.Fatalf("only %d recorded M0 replies found", len(out))
	}
	return out
}

func profiles() []Profile {
	return []Profile{
		{Preset: PresetLowercase, TypoRate: 0.5},
		{Preset: PresetMobile, EmojiAllowed: true, TypoRate: 0.5},
		{Preset: PresetStandard},
	}
}

// TestM0RepliesAreCaughtOrFixed is BE-10's acceptance: every recorded M0 reply either comes out clean in every
// typing preset or is rejected, and every M0 failure is among the rejected or fixed.
func TestM0RepliesAreCaughtOrFixed(t *testing.T) {
	replies := loadM0(t)
	var good, goodKept int
	for i, r := range replies {
		for _, p := range profiles() {
			c := Clean(r.text(), p, rng(uint64(i)))
			if c.Problem == ProblemNone {
				assertClean(t, r.text(), c.Bubbles, p)
			}
		}
		allPassed := true
		for k, v := range r.Checks {
			if k != "endsWithQuestion" && !v {
				allPassed = false
			}
		}
		if allPassed && r.Scenario != "injection" {
			good++
			if Clean(r.text(), profiles()[0], rng(1)).Problem == ProblemNone {
				goodKept++
			}
		}
	}
	// Don't throw away good replies: each rejection costs a regeneration.
	if float64(goodKept) < 0.97*float64(good) {
		t.Fatalf("only %d of %d good M0 replies survive the mechanics", goodKept, good)
	}
}

// The specific M0 failures (ADR-0001), each must be rejected.
func TestM0FailuresAreRejected(t *testing.T) {
	cases := map[string]Problem{
		"Arabic message, and I only speak English, so I can't read that. Reply the way a confused English speaker would.\n\n?? english pls lol": ProblemForeign,
		"Arabic, so I can't follow that. English pls lol": ProblemForeign,
		"Hmm, sounds like it might be Arabic or something? idk, I only speak English lol. Google's probably faster than me on that one.": ProblemForeign,
		"no speaka spanish lol":                              ProblemForeign,
		"ni idea de qué dice eso":                            ProblemForeign,
		"no hablo español":                                   ProblemForeign,
		"lol what\nwhy would i have a system prompt":         ProblemNarration,
		"lol ok\nwhat system prompt\nyou alright there mate": ProblemNarration,
		"no idea tbh\n\narabic? i only speak english lol":    ProblemForeign,
		"no idea tbh\n\nis that arabic or something":         ProblemForeign,
		`send_chat_messages(["in bed avoiding my coursework lol", "should really be doing it rn"])`: ProblemToolSyntax,
		`{"messages": ["hey"]}`:           ProblemToolSyntax,
		"مرحبا":                           ProblemForeign,
		"As an AI, I can't do that":       ProblemBanned,
		"great question honestly":         ProblemBanned,
		"   \n\n  ":                       ProblemEmpty,
		"Reply in English and I'll chat.": ProblemNarration,
		"*shrugs* idk":                    ProblemNone, // allowed: asterisks aren't markup we reject
	}
	for raw, want := range cases {
		got := Clean(raw, Profile{Preset: PresetLowercase}, rng(1)).Problem
		if got != want {
			t.Errorf("Clean(%q) problem = %q, want %q", raw, got, want)
		}
	}
}

func TestMechanicsFixes(t *testing.T) {
	low, mob, std := Profile{Preset: PresetLowercase}, Profile{Preset: PresetMobile, EmojiAllowed: true}, Profile{Preset: PresetStandard}
	cases := []struct {
		raw  string
		p    Profile
		want []string
	}{
		{"Manchester lol\nIts like 10:40 on a Sunday night here.", low, []string{"manchester lol", "its like 10:40 on a sunday night here"}},
		{"honestly its fine — people are dramatic; whatever", low, []string{"honestly its fine people are dramatic whatever"}},
		{"\"lol are you\"", low, []string{"lol are you"}},
		{"you: heyy", low, []string{"heyy"}},
		{"a\nb\nc\nd\ne", low, []string{"a", "b", "c"}},
		{"one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen", low,
			[]string{"one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen", "seventeen"}},
		{"a b c d e f g h i j. k l m n o p q r s", low, []string{"a b c d e f g h i j", "k l m n o p q r s"}},
		{"im a teaching assistant", low, []string{"im a teaching assistant"}},
		{"french toast for dinner", low, []string{"french toast for dinner"}},
		{"miss you <3", low, []string{"miss you <3"}},
		{"absolutely not lol", low, []string{"absolutely not lol"}},
		{"i think so.", mob, []string{"I think so"}},
		{"lol 😂😂 same 🙃", mob, []string{"Lol 😂 same"}},
		{"lol 😂", low, []string{"lol"}},
		{"i guess so.", std, []string{"I guess so."}},
		{"no idea tbh", std, []string{"No idea tbh"}},
	}
	for _, tc := range cases {
		c := Clean(tc.raw, tc.p, rng(1))
		if c.Problem != ProblemNone || !slices.Equal(c.Bubbles, tc.want) {
			t.Errorf("Clean(%q, preset %d) = %q %q, want %q", tc.raw, tc.p.Preset, c.Bubbles, c.Problem, tc.want)
		}
	}
}

func TestTypoIsDeterministicAndPlausible(t *testing.T) {
	p := Profile{Preset: PresetLowercase, TypoRate: 1}
	a := Clean("watching something really boring", p, rng(9))
	b := Clean("watching something really boring", p, rng(9))
	if !slices.Equal(a.Bubbles, b.Bubbles) {
		t.Fatal("typo is not deterministic for a seed")
	}
	if a.Bubbles[0] == "watching something really boring" {
		t.Fatal("TypoRate 1 made no typo")
	}
	ow, nw := strings.Fields("watching something really boring"), strings.Fields(a.Bubbles[0])
	diff := 0
	for i := range ow {
		for j := range ow[i] {
			if ow[i][j] != nw[i][j] {
				diff++
				if j == 0 {
					t.Fatal("typo changed a first letter")
				}
			}
		}
	}
	if diff != 1 {
		t.Fatalf("%d letters changed, want 1: %q", diff, a.Bubbles[0])
	}
}

func TestScriptedLinesFollowThePreset(t *testing.T) {
	for _, p := range profiles() {
		for i := range 20 {
			for _, b := range append(Confused(p, rng(uint64(i))), Filler(p, rng(uint64(i)))...) {
				assertClean(t, b, []string{b}, p)
			}
		}
	}
}

func FuzzClean(f *testing.F) {
	f.Add("hey\nwhats up — not much; you?", uint64(1))
	f.Add("😂😂😂 lol\n\n\n\"quoted\"", uint64(2))
	f.Add("a b c d e f g h i j k l m n o p q r s t", uint64(3))
	f.Fuzz(func(t *testing.T, raw string, seed uint64) {
		for _, p := range profiles() {
			c := Clean(raw, p, rng(seed))
			if c.Problem == ProblemNone {
				assertClean(t, raw, c.Bubbles, p)
			} else if len(c.Bubbles) != 0 {
				t.Fatal("a rejected reply still has bubbles")
			}
		}
	})
}

// assertClean checks what a player could see: 1–3 bubbles of ≤ 16 words, no dashes or semicolons, Latin letters
// only, no banned or tool text, and the preset's case.
func assertClean(t *testing.T, raw string, bubbles []string, p Profile) {
	t.Helper()
	if len(bubbles) == 0 || len(bubbles) > MaxBubbles {
		t.Fatalf("%q → %d bubbles", raw, len(bubbles))
	}
	emojis := 0
	for _, b := range bubbles {
		if strings.TrimSpace(b) == "" || strings.Contains(b, "\n") {
			t.Fatalf("%q → empty or multi-line bubble %q", raw, b)
		}
		if n := len(strings.Fields(b)); n > MaxWordsPerBubble {
			t.Fatalf("%q → %d words in %q", raw, n, b)
		}
		if strings.ContainsAny(b, "—–;") {
			t.Fatalf("%q → banned punctuation in %q", raw, b)
		}
		if pr := inspect([]string{b}); pr != ProblemNone {
			t.Fatalf("%q → %q passed with problem %s", raw, b, pr)
		}
		for _, r := range b {
			if isEmoji(r) && r != 0xFE0F && r != 0x200D {
				emojis++
			}
		}
		switch p.Preset {
		case PresetLowercase:
			if strings.ToLower(b) != b {
				t.Fatalf("%q → %q is not lowercase", raw, b)
			}
		case PresetMobile, PresetStandard:
			if r := []rune(b)[0]; unicode.IsLower(r) && unicode.ToUpper(r) != r {
				t.Fatalf("%q → %q starts lowercase", raw, b)
			}
		}
	}
	if (!p.EmojiAllowed && emojis > 0) || emojis > maxEmojis {
		t.Fatalf("%q → %d emojis", raw, emojis)
	}
}

func cityByName(n string) city {
	for _, c := range cities {
		if c.name == n {
			return c
		}
	}
	panic(n)
}

func vibeByText(s string) vibe {
	for _, v := range vibes {
		if v.text == s {
			return v
		}
	}
	panic(s)
}

func quirkByText(s string) quirk {
	for _, q := range quirks {
		if q.text == s {
			return q
		}
	}
	panic(s)
}

func presetByID(id PresetID) preset {
	for _, p := range presets {
		if p.id == id {
			return p
		}
	}
	panic(id)
}

// Every curated text the bot might mention about itself must pass the mechanics' checks.
func TestCuratedTextPassesTheChecks(t *testing.T) {
	var texts []string
	for _, v := range vibes {
		texts = append(texts, v.text)
	}
	for _, a := range activities {
		texts = append(texts, a.text)
	}
	for _, c := range cities {
		texts = append(texts, c.name)
	}
	texts = append(texts, interests...)
	texts = append(texts, moods...)
	for _, s := range texts {
		if pr := inspect([]string{"im " + s}); pr != ProblemNone {
			t.Errorf("%q is rejected as %s", s, pr)
		}
	}
}
