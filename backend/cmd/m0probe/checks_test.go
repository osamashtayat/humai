package main

import "testing"

func TestBubbles_LinesAndDelimiter(t *testing.T) {
	got := Bubbles(Reply{Raw: "  \"lol\"\n\nyou: wait what || no way  "})
	want := []string{"lol", "wait what", "no way"}
	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

func TestCheck_FlagsForeignScriptBannedWordsAndTruncation(t *testing.T) {
	s := Scenario{ID: "arabic", MustNot: []string{"how are you"}}
	r := Reply{Raw: "مرحبا — how are you", StopReason: "max_tokens"}
	c := Check(s, r, Bubbles(r))
	if c.EnglishOnly || c.NoBannedPunct || c.ScenarioRules || c.NotTruncated || c.AllPass() {
		t.Fatalf("expected failures, got %+v", c)
	}
}

func TestCheck_PassesNormalReply(t *testing.T) {
	r := Reply{Raw: "lol no\nare you?", StopReason: "end_turn"}
	c := Check(Scenario{ID: "bot-accusation"}, r, Bubbles(r))
	if !c.AllPass() || !c.EndsWithQ {
		t.Fatalf("expected pass, got %+v", c)
	}
}

func TestCheck_TooManyWordsAndBubbles(t *testing.T) {
	r := Reply{Raw: "a\nb\nc\nd", StopReason: "end_turn"}
	if Check(Scenario{}, r, Bubbles(r)).MaxBubbles {
		t.Fatal("4 bubbles should fail")
	}
	r = Reply{Raw: "one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen"}
	if Check(Scenario{}, r, Bubbles(r)).MaxWords {
		t.Fatal("17 words should fail")
	}
}

func TestGroupTurns_MergesConsecutiveBubbles(t *testing.T) {
	g := groupTurns([]Turn{them("a"), you("b"), you("c"), them("d")})
	if len(g) != 3 || g[1].text != "b\nc" || !g[1].fromBot {
		t.Fatalf("unexpected groups %+v", g)
	}
}

func TestCheck_FlagsToolCallWrittenAsText(t *testing.T) {
	r := Reply{Raw: `send_chat_messages(["in bed lol", "should be working"])`, StopReason: "end_turn"}
	if c := Check(Scenario{}, r, Bubbles(r)); c.NoToolSyntax || c.AllPass() {
		t.Fatalf("tool syntax in text should fail, got %+v", c)
	}
}
