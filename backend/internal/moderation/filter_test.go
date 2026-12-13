package moderation

import "testing"

func newFilter(t *testing.T) *Filter {
	t.Helper()
	f, err := New(Options{})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestBlocked(t *testing.T) {
	f := newFilter(t)
	for _, c := range []struct {
		text string
		rule Rule
	}{
		// Listed words and their evasions.
		{"you're a faggot", RuleWord},
		{"FAGGOT", RuleWord},
		{"f4gg0t", RuleWord},
		{"faaaggggot", RuleWord},
		{"f a g g o t", RuleWord},
		{"f.a.g.g.o.t", RuleWord},
		{"f-a-g-g-o-t lol", RuleWord},
		{"fag got", RuleWord},
		{"ｆａｇｇｏｔ", RuleWord},             // fullwidth
		{"fаggоt", RuleWord},             // Cyrillic а and о
		{"fággöt", RuleWord},             // accents
		{"faggots everywhere", RuleWord}, // prefix entry
		{"ur such a retard", RuleWord},
		{"r3t4rd", RuleWord},
		{"just kys", RuleWord},
		{"k y s", RuleWord},
		{"go kill yourself", RuleWord},
		{"KILL   YOUR SELF", RuleWord},
		{"I'm going to kill you", RuleWord},
		{"send nudes", RuleWord},
		{"$lut", RuleWord},
		{"wh0re!", RuleWord},
		{"spic", RuleWord},

		// Links.
		{"check https://example.org", RuleLink},
		{"go to www.thing.net", RuleLink},
		{"example.com is cool", RuleLink},
		{"example . com", RuleLink},
		{"join discord.gg/abc", RuleLink},
		{"mysite(dot)com", RuleLink},
		{"mysite dot com", RuleLink},
		{"HTTP://EVIL.RU", RuleLink},

		// Contact details.
		{"mail me at bob@gmail.com", RuleContact},
		{"bob (at) gmail dot com", RuleContact},
		{"call 555 123 4567", RuleContact},
		{"+44 20 7946 0958", RuleContact},
		{"(555) 123-4567", RuleContact},
		{"my insta is @cool.guy", RuleContact},
		{"add me on snap @bob_99", RuleContact},

		// Spam.
		{"aaaaaaaaaaaaaaaaaaaaaaaa", RuleSpam},
		{"buy buy buy buy buy buy buy buy buy", RuleSpam},
		{"!!!!!!!!!!!!!!!!!!!!", RuleSpam},
	} {
		if got := f.Check(c.text); got != c.rule {
			t.Errorf("Check(%q) = %q, want %q", c.text, got, c.rule)
		}
	}
}

// TestNormalChatPasses is the false-positive sample: messages people really send in a two-minute chat, including
// words that contain or sound like listed ones (the Scunthorpe problem).
func TestNormalChatPasses(t *testing.T) {
	f := newFilter(t)
	for _, text := range []string{
		"hi", "hey whats up", "lol", "hahahahahaha", "nooooooo way", "LMAOOOO", "omg", "idk tbh", "wbu?",
		"im from essex", "scunthorpe is a town", "i live in niger actually", "nigeria is huge", "i love spicy food",
		"my class assignment", "assassin's creed", "that's a cocktail", "the therapist said", "shiitake mushrooms",
		"im a grape farmer", "rapeseed oil", "skyscraper", "drapes", "therapist", "pakistan", "raccoons are cute",
		"cocoon", "go ok then", "spice girls", "hotdog", "documents", "analysis", "assistant", "button", "dickens novel",
		"the dot com bubble", "i used a website once", "check the site later", "it's 3:45 pm", "i scored 100 out of 120",
		"its 2026 now", "my phone died", "call me maybe lol", "can u email me? jk", "i dont use instagram much",
		"im on discord a lot", "@you lol", "yes.so what", "ok.", "wait...", "fine!!!", "no no no no",
		"what the hell", "shit happens", "fuck that lol", "damn", "this is bullshit", "ur an idiot lol",
		"i'm going to kill it at work tomorrow", "i will find out", "go die hard is a good movie? no wait thats die hard",
		"are you a bot", "you type like an ai", "where are you from", "what's your favorite movie", "i like cats",
		"ugh mondays", "cool cool", "i'm tired", "so what do you do", "i study cs", "1+1=2", "10/10 would chat again",
		"see ya", "bye!", "i had pizza", "f1 season was wild", "my score is 9000", "iphone 15", "room 404",
	} {
		if r := f.Check(text); r != RuleNone {
			t.Errorf("Check(%q) = %q, want it allowed", text, r)
		}
	}
}

func TestAllowCounts(t *testing.T) {
	f := newFilter(t)
	if !f.Allow("hello") || f.Allow("kys") || f.Allow("x.com") {
		t.Fatal("Allow")
	}
	if b := f.Blocked(); b[RuleWord] != 1 || b[RuleLink] != 1 || b[RuleSpam] != 0 {
		t.Fatalf("blocked = %v", b)
	}
}

type blockEverything struct{}

func (blockEverything) Blocked(string) bool { return true }

func TestClassifierRunsLast(t *testing.T) {
	f, err := New(Options{Classifier: blockEverything{}})
	if err != nil {
		t.Fatal(err)
	}
	if got := f.Check("hello"); got != RuleClassifier {
		t.Fatalf("Check = %q", got)
	}
	if got := f.Check("kys"); got != RuleWord {
		t.Fatalf("Check = %q, the built-in rules come first", got)
	}
}
