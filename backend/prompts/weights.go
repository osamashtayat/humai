package prompts

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
)

// Weighted is one partner prompt version and its share of rooms (BE-13). A new version ships as a weighted A/B
// (plan §4.7): PROMPT_WEIGHTS=partner.v2=50,partner.v3=50 needs no code change, and the fooled rate per version
// comes from analytics (BE-15).
type Weighted struct {
	ID     ID
	Weight int
}

// ParseWeights reads PROMPT_WEIGHTS: comma-separated <partner prompt>=<weight>. Empty means the live version,
// Partner, for every room. Every version must be embedded, weights are whole numbers ≥ 0 and at least one is > 0.
func ParseWeights(raw string) ([]Weighted, error) {
	if strings.TrimSpace(raw) == "" {
		return []Weighted{{ID: Partner, Weight: 1}}, nil
	}
	known := All()
	var ws []Weighted
	var errs []error
	total := 0
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		name, w, ok := strings.Cut(part, "=")
		if !ok {
			errs = append(errs, fmt.Errorf("%q is not <prompt>=<weight>, e.g. partner.v2=50", part))
			continue
		}
		id, err := ParseID(strings.TrimSpace(name))
		switch {
		case err != nil:
			errs = append(errs, err)
			continue
		case id.Name != Partner.Name:
			errs = append(errs, fmt.Errorf("%s is not a %s prompt", id, Partner.Name))
		case !slices.Contains(known, id):
			errs = append(errs, fmt.Errorf("%s is not an embedded prompt", id))
		case slices.ContainsFunc(ws, func(x Weighted) bool { return x.ID == id }):
			errs = append(errs, fmt.Errorf("%s is listed twice", id))
		}
		n, err := strconv.Atoi(strings.TrimSpace(w))
		if err != nil || n < 0 {
			errs = append(errs, fmt.Errorf("%s: weight %q is not a whole number ≥ 0", id, w))
			continue
		}
		total += n
		ws = append(ws, Weighted{ID: id, Weight: n})
	}
	if len(errs) == 0 && total == 0 {
		errs = append(errs, errors.New("all weights are 0"))
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return ws, nil
}

// Pick chooses a prompt version by weight: once per room, so one conversation never mixes versions. The room
// records the result's String() as prompt_version. rng belongs to the caller. ws must come from ParseWeights.
func Pick(ws []Weighted, rng *rand.Rand) ID {
	total := 0
	for _, w := range ws {
		total += w.Weight
	}
	n := rng.IntN(total)
	for _, w := range ws {
		if n < w.Weight {
			return w.ID
		}
		n -= w.Weight
	}
	return ws[len(ws)-1].ID // unreachable with a total > 0
}
