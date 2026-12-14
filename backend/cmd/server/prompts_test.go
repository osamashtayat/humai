package main

import (
	"context"
	"math/rand/v2"
	"testing"

	"github.com/osamashtayat/humai/backend/internal/ai"
	"github.com/osamashtayat/humai/backend/internal/bot"
	"github.com/osamashtayat/humai/backend/prompts"
)

// oneModel is a router stand-in: the test only builds drivers, it never calls a model.
type oneModel struct{}

func (oneModel) Pick(*rand.Rand) (string, error) { return "m", nil }
func (oneModel) Complete(context.Context, string, ai.Request, *rand.Rand) (ai.Reply, error) {
	return ai.Reply{}, nil
}

// PROMPT_WEIGHTS reaches the bot: with a 50/50 mix both versions are played, and each room records the one it got.
func TestPromptWeightsReachTheBot(t *testing.T) {
	ws, err := prompts.ParseWeights("partner.v2=50,partner.v4=50")
	if err != nil {
		t.Fatal(err)
	}
	f := bot.NewFactory(bot.FactoryOptions{Router: oneModel{}, Prompt: promptPicker(ws)})
	seen := map[string]int{}
	for seed := range uint64(200) {
		seen[f.New(seed, 0).(*bot.Driver).RoundStats().PromptVersion]++
	}
	if len(seen) != 2 || seen["partner.v2"] < 60 || seen["partner.v4"] < 60 {
		t.Fatalf("versions picked: %v", seen)
	}
	// The default (empty PROMPT_WEIGHTS) is the live version only.
	live, err := prompts.ParseWeights("")
	if err != nil {
		t.Fatal(err)
	}
	if id := promptPicker(live)(rand.New(rand.NewPCG(1, 2))); id != prompts.Partner {
		t.Fatalf("default picked %s, want %s", id, prompts.Partner)
	}
}
