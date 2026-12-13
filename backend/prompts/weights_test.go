package prompts

import (
	"math/rand/v2"
	"testing"
)

func TestParseWeights(t *testing.T) {
	ws, err := ParseWeights("")
	if err != nil || len(ws) != 1 || ws[0].ID != Partner {
		t.Fatalf("empty = %v, %v; want the live version only", ws, err)
	}
	ws, err = ParseWeights(" partner.v2=50, partner.v3 = 50 ")
	if err != nil {
		t.Fatal(err)
	}
	if len(ws) != 2 || ws[0] != (Weighted{ID{"partner", 2}, 50}) || ws[1] != (Weighted{ID{"partner", 3}, 50}) {
		t.Fatalf("got %v", ws)
	}
	for _, bad := range []string{
		"partner.v2", "partner.v2=x", "partner.v2=-1", "partner.v99=1", "persona.v1=1", "partner.v2=1,partner.v2=1",
		"partner.v2=0", "nonsense=1",
	} {
		if _, err := ParseWeights(bad); err == nil {
			t.Errorf("%q parsed", bad)
		}
	}
}

func TestPickFollowsWeights(t *testing.T) {
	ws, err := ParseWeights("partner.v2=3,partner.v3=1,partner.v1=0")
	if err != nil {
		t.Fatal(err)
	}
	rng := rand.New(rand.NewPCG(1, 2))
	n := map[ID]int{}
	for range 4000 {
		n[Pick(ws, rng)]++
	}
	if n[ID{"partner", 1}] != 0 {
		t.Errorf("weight 0 picked %d times", n[ID{"partner", 1}])
	}
	if v3 := n[ID{"partner", 3}]; v3 < 850 || v3 > 1150 {
		t.Errorf("partner.v3 picked %d of 4000, want about 1000", v3)
	}
}
