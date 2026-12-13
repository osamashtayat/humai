package protocol

// ServerEvent is a frame the server sends. Encode adds `type` and `seq`; the structs hold only the payload.
// Times are Unix epoch milliseconds from the server clock.
type ServerEvent interface {
	// EventType is the wire `type`.
	EventType() string
	serverEvent()
}

// PartnerType is who the partner really was.
type PartnerType string

const (
	PartnerHuman PartnerType = "human"
	PartnerAI    PartnerType = "ai"
)

// RoundEndReason says why the chat closed for this player.
type RoundEndReason string

const (
	RoundEndTimeout     RoundEndReason = "timeout"
	RoundEndEarlyGuess  RoundEndReason = "early_guess" // *this* player asked to vote early (D2)
	RoundEndPartnerLeft RoundEndReason = "partner_left"
)

// Searching: the player is in the queue.
type Searching struct{}

// MatchFound: a round started.
type MatchFound struct {
	RoundID         string `json:"roundId"`
	ServerNow       int64  `json:"serverNow"`
	EndsAt          int64  `json:"endsAt"`
	EarliestGuessAt int64  `json:"earliestGuessAt"`
	ResumeToken     string `json:"resumeToken"`
}

// PartnerChatMessage is a message from the partner, wire type `chat_message`. From is always "partner".
type PartnerChatMessage struct {
	ID   string      `json:"id"`
	From FromPartner `json:"from"`
	Text string      `json:"text"`
	At   int64       `json:"at"`
}

// FromPartner is the constant `from: "partner"`. Its zero value is the only value, so it can't be set wrong.
type FromPartner struct{}

func (FromPartner) MarshalJSON() ([]byte, error) { return []byte(`"partner"`), nil }

func (*FromPartner) UnmarshalJSON(b []byte) error {
	if string(b) != `"partner"` {
		return invalid(`from must be "partner"`)
	}
	return nil
}

// MessageAck: the player's message was delivered.
type MessageAck struct {
	ClientMsgID string `json:"clientMsgId"`
	ID          string `json:"id"`
	At          int64  `json:"at"`
}

// MessageRejected: the player's message was not delivered.
type MessageRejected struct {
	ClientMsgID string    `json:"clientMsgId"`
	Code        ErrorCode `json:"code"`
}

// PartnerTyping: the partner started or stopped typing (normalized).
type PartnerTyping struct {
	State TypingState `json:"state"`
}

// TimerSync corrects clock drift.
type TimerSync struct {
	ServerNow int64 `json:"serverNow"`
	EndsAt    int64 `json:"endsAt"`
}

// RoundEnd: the chat closed for this player; voting is open until VoteEndsAt.
type RoundEnd struct {
	Reason     RoundEndReason `json:"reason"`
	VoteEndsAt int64          `json:"voteEndsAt"`
}

// PartnerDeciding: the partner locked their chat to vote early (D2).
type PartnerDeciding struct{}

// ReportAck: the report was stored (D6).
type ReportAck struct{}

// RevealResult says who the partner was. YourGuess and Correct are nil when the player didn't vote (D12).
type RevealResult struct {
	Partner   PartnerType `json:"partner"`
	YourGuess *Guess      `json:"yourGuess"`
	Correct   *bool       `json:"correct"`
	Stats     RevealStats `json:"stats"`
}

// RevealStats is the small stats block shown on the reveal. GlobalAccuracy is nil before there is data.
type RevealStats struct {
	GlobalAccuracy *float64 `json:"globalAccuracy"`
}

// ErrorEvent is the wire `error` event. RetryAfterSec is omitted when zero.
type ErrorEvent struct {
	Code          ErrorCode `json:"code"`
	RetryAfterSec int       `json:"retryAfterSec,omitzero"`
}

func (Searching) EventType() string          { return "searching" }
func (MatchFound) EventType() string         { return "match_found" }
func (PartnerChatMessage) EventType() string { return "chat_message" }
func (MessageAck) EventType() string         { return "message_ack" }
func (MessageRejected) EventType() string    { return "message_rejected" }
func (PartnerTyping) EventType() string      { return "partner_typing" }
func (TimerSync) EventType() string          { return "timer_sync" }
func (RoundEnd) EventType() string           { return "round_end" }
func (PartnerDeciding) EventType() string    { return "partner_deciding" }
func (ReportAck) EventType() string          { return "report_ack" }
func (RevealResult) EventType() string       { return "reveal_result" }
func (ErrorEvent) EventType() string         { return "error" }

func (Searching) serverEvent()          {}
func (MatchFound) serverEvent()         {}
func (PartnerChatMessage) serverEvent() {}
func (MessageAck) serverEvent()         {}
func (MessageRejected) serverEvent()    {}
func (PartnerTyping) serverEvent()      {}
func (TimerSync) serverEvent()          {}
func (RoundEnd) serverEvent()           {}
func (PartnerDeciding) serverEvent()    {}
func (ReportAck) serverEvent()          {}
func (RevealResult) serverEvent()       {}
func (ErrorEvent) serverEvent()         {}

// serverEvents maps each wire type to its strict decoder (DecodeServer).
//
//archcheck:allow package-state: read-only decoder table, never written
var serverEvents = map[string]func([]byte) (uint64, ServerEvent, *Error){
	"searching":        decodeServer[Searching],
	"match_found":      decodeServer[MatchFound],
	"chat_message":     decodeServer[PartnerChatMessage],
	"message_ack":      decodeServer[MessageAck],
	"message_rejected": decodeServer[MessageRejected],
	"partner_typing":   decodeServer[PartnerTyping],
	"timer_sync":       decodeServer[TimerSync],
	"round_end":        decodeServer[RoundEnd],
	"partner_deciding": decodeServer[PartnerDeciding],
	"report_ack":       decodeServer[ReportAck],
	"reveal_result":    decodeServer[RevealResult],
	"error":            decodeServer[ErrorEvent],
}
