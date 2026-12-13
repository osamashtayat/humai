package protocol

import "encoding/json/v2"

// MinModelStatsN is the smallest sample size reported in StatsResponse.Models.
const MinModelStatsN = 50

// StatsResponse is the body of GET /api/stats (schema `StatsResponse`).
// Encode with EncodeStats (or encoding/json/v2) so a nil Models slice marshals as [] rather than null.
type StatsResponse struct {
	UpdatedAt         int64             `json:"updatedAt"`
	Accuracy          Rate              `json:"accuracy"`
	AccuracyByPartner AccuracyByPartner `json:"accuracyByPartner"`
	AIShare           Rate              `json:"aiShare"` // the real share of AI partners (D1)
	Models            []ModelStats      `json:"models"`  // only pairs with n >= 50; never nil on the wire
}

// Rate is a share between 0 and 1 and the number of rounds behind it. Rate is nil when N is 0.
type Rate struct {
	Rate *float64 `json:"rate"`
	N    int      `json:"n"`
}

// AccuracyByPartner splits accuracy by who the partner really was.
type AccuracyByPartner struct {
	Human Rate `json:"human"`
	AI    Rate `json:"ai"`
}

// ModelStats is how often one model with one prompt version fooled players.
type ModelStats struct {
	Model         string  `json:"model"`
	PromptVersion string  `json:"promptVersion"`
	FooledRate    float64 `json:"fooledRate"`
	N             int     `json:"n"`
}

// EncodeStats serializes StatsResponse using encoding/json/v2 so a nil Models slice marshals as [].
func EncodeStats(s StatsResponse) ([]byte, error) {
	return json.Marshal(s)
}
