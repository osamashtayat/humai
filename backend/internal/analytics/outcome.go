package analytics

import "time"

// Kind is who a partner was, or who the player guessed.
type Kind string

const (
	Human Kind = "human"
	AI    Kind = "ai"
)

// EndReason is why the round ended for this player (plan §5.4).
type EndReason string

const (
	EndTimeout     EndReason = "timeout"
	EndEarlyGuess  EndReason = "early_guess"  // this player voted early (D2)
	EndPartnerLeft EndReason = "partner_left" // the partner skipped or left
	EndAbandoned   EndReason = "abandoned"    // this player skipped (D13) or left
)

// Outcome is one player's finished round. It holds no text, address or id by design: keep it that way.
type Outcome struct {
	Start    time.Time // when the chat opened; stored to the hour
	Partner  Kind
	Intended Kind // what the matchmaker aimed for
	FellBack bool // aimed for a human, got the AI after the fallback
	Wait     time.Duration

	// AI rounds only; empty when the bot didn't say (the scripted fake bot, say).
	ModelID       string // the model that answered most turns, after failover
	FailoverCount int
	PromptVersion string // e.g. partner.v2
	PersonaVibe   string
	BotOpened     *bool // nil in a human round

	Guess          Kind // "" without a vote (D12) or after a skip
	EndReason      EndReason
	Duration       time.Duration // chat open to chat closed for this player
	MessageCount   int           // accepted messages from both sides while this player's chat was open
	PlayerMessages int           // of those, this player's
}

// HourFormat is created_hour's layout: UTC to the hour, less re-identifiable than a timestamp.
const HourFormat = "2006-01-02T15"
