package protocol

// Stats is the body of GET /api/stats ($defs.Stats). Ratios are 0..1; a nil ratio means there are no scored rounds
// to compute it from yet. Only scored rounds (a vote was cast, D12) count toward accuracy.
type Stats struct {
	Rounds            int64           `json:"rounds"`
	ScoredRounds      int64           `json:"scoredRounds"`
	Accuracy          *float64        `json:"accuracy"`
	AccuracyByPartner PartnerAccuracy `json:"accuracyByPartner"`
	AIShare           *float64        `json:"aiShare"` // real share of AI rounds (D1)
	FooledRate        []FooledRate    `json:"fooledRate"`
	UpdatedAt         int64           `json:"updatedAt"` // Unix ms
}

// PartnerAccuracy is accuracy split by the real partner type.
type PartnerAccuracy struct {
	Human *float64 `json:"human"`
	AI    *float64 `json:"ai"`
}

// MinFooledRateN is the smallest cell reported in Stats.FooledRate; smaller cells are noisy and identifying.
const MinFooledRateN = 50

// FooledRate is the share of scored AI rounds where the player guessed "human", for one model and prompt version.
type FooledRate struct {
	ModelID       string  `json:"modelId"`
	PromptVersion string  `json:"promptVersion"`
	N             int64   `json:"n"`
	Rate          float64 `json:"rate"`
}
