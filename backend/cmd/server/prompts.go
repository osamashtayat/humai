package main

import (
	"math/rand/v2"

	"github.com/osamashtayat/humai/backend/prompts"
)

// promptPicker gives the bot factory its per-room prompt choice from PROMPT_WEIGHTS (BE-13), so a 50/50 mix of two
// versions is a config change. The rng is the room's own, so one conversation never mixes versions.
func promptPicker(ws []prompts.Weighted) func(*rand.Rand) prompts.ID {
	return func(rng *rand.Rand) prompts.ID { return prompts.Pick(ws, rng) }
}
