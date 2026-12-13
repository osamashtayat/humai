package prompts

import (
	"strings"
	"testing"
)

func TestEveryDeclaredPromptRenders(t *testing.T) {
	all := All()
	if len(all) < 3 {
		t.Fatalf("found %v, want at least partner.v1, partner.v2, persona.v1", all)
	}
	for _, id := range all {
		t.Run(id.String(), func(t *testing.T) {
			names, err := Placeholders(id)
			if err != nil {
				t.Fatal(err)
			}
			vars := map[string]string{}
			for _, n := range names {
				vars[n] = "x-" + n
			}
			out, err := Render(id, vars)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(out, "{{") || strings.Contains(out, "<!--") || out == "" {
				t.Fatalf("rendered %s still has a placeholder or header:\n%s", id, out)
			}
		})
	}
}

func TestLiveVersionsExist(t *testing.T) {
	for _, id := range []ID{Partner, Persona} {
		if _, err := Text(id); err != nil {
			t.Fatal(err)
		}
	}
	if Partner.String() != "partner.v2" {
		t.Fatalf("live partner prompt is %s; ADR-0001 chose partner.v2 (change this test with a new ADR)", Partner)
	}
}

func TestStaticIsStableAndLongEnoughToCache(t *testing.T) {
	a, err := Static(Partner)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Static(Partner)
	if a != b {
		t.Fatal("static prompt differs between renders")
	}
	if !strings.Contains(a, LinesFormat) {
		t.Fatal("static prompt lacks the output format")
	}
	// Haiku 5.5's minimum cacheable prefix is 512 tokens; ~4 characters a token is a safe floor.
	if len(a) < 512*4 {
		t.Fatalf("static prompt is %d bytes, too short to be cached", len(a))
	}
}

func TestRenderRefusesDrift(t *testing.T) {
	if _, err := Render(Persona, map[string]string{"vibe": "x"}); err == nil {
		t.Fatal("missing variables accepted")
	}
	names, _ := Placeholders(Persona)
	vars := map[string]string{"extra": "x"}
	for _, n := range names {
		vars[n] = "v"
	}
	if _, err := Render(Persona, vars); err == nil {
		t.Fatal("unused variable accepted")
	}
	delete(vars, "extra")
	vars[names[0]] = "{{city}}"
	if _, err := Render(Persona, vars); err == nil {
		t.Fatal("value with {{ accepted")
	}
}

func TestParseID(t *testing.T) {
	id, err := ParseID("partner.v12")
	if err != nil || id != (ID{"partner", 12}) {
		t.Fatalf("got %v %v", id, err)
	}
	for _, bad := range []string{"partner", "partner.v0", "Partner.v1", "partner.v1.md", ""} {
		if _, err := ParseID(bad); err == nil {
			t.Errorf("ParseID(%q) accepted", bad)
		}
	}
}
