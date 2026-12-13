package protocol

// Event type discriminators ($defs.*.properties.type.const in the schema). chat_message is used in both directions
// with a different payload each way.
const (
	TypeFindSession  = "find_session"
	TypeCancelSearch = "cancel_search"
	TypeChatMessage  = "chat_message"
	TypeTyping       = "typing"
	TypeRequestVote  = "request_vote"
	TypeSubmitGuess  = "submit_guess"
	TypeResume       = "resume"
	TypeReport       = "report"

	TypeSearching       = "searching"
	TypeMatchFound      = "match_found"
	TypeMessageAck      = "message_ack"
	TypeMessageRejected = "message_rejected"
	TypePartnerTyping   = "partner_typing"
	TypePartnerDeciding = "partner_deciding"
	TypeReportAck       = "report_ack"
	TypeTimerSync       = "timer_sync"
	TypeRoundEnd        = "round_end"
	TypeRevealResult    = "reveal_result"
	TypeError           = "error"
)

// Limits on inbound frames (plan §2.1).
const (
	MaxFrameBytes = 1024 // whole inbound frame
	MaxTextBytes  = 512  // chat text, UTF-8 bytes after NFC
	MaxIDBytes    = 64   // clientMsgId, roundId, message ids
	MaxTokenBytes = 128  // resume token
)

// Guess is a player's vote.
type Guess string

const (
	GuessHuman Guess = "human"
	GuessAI    Guess = "ai"
)

// PartnerType is who the partner really was.
type PartnerType string

const (
	PartnerHuman PartnerType = "human"
	PartnerAI    PartnerType = "ai"
)

// TypingState is a typing indicator change.
type TypingState string

const (
	TypingStart TypingState = "start"
	TypingStop  TypingState = "stop"
)

// ReportReason is why a player reported the conversation (D6).
type ReportReason string

const (
	ReasonHarassment ReportReason = "harassment"
	ReasonSexual     ReportReason = "sexual"
	ReasonHate       ReportReason = "hate"
	ReasonSpam       ReportReason = "spam"
	ReasonOther      ReportReason = "other"
)

// RoundEndReason is why the chat phase ended for this seat.
type RoundEndReason string

const (
	EndTimeout     RoundEndReason = "timeout"
	EndEarlyGuess  RoundEndReason = "early_guess" // *you* voted early (D2)
	EndPartnerLeft RoundEndReason = "partner_left"
)

// ClientEvent is a decoded browser → server frame.
type ClientEvent interface {
	EventType() string
	clientEvent()
}

// ServerEvent is a server → browser frame payload; Encode adds `type` and `seq`.
type ServerEvent interface {
	EventType() string
	serverEvent()
}

// ---- Client → server ----

// FindSession joins the queue; refused unless AgeConfirmed (D7).
type FindSession struct {
	AgeConfirmed bool `json:"ageConfirmed"`
}

// CancelSearch leaves the queue.
type CancelSearch struct{}

// ClientChatMessage is a chat line from the player. Text is NFC-normalized by Decode.
type ClientChatMessage struct {
	ClientMsgID string `json:"clientMsgId"`
	Text        string `json:"text"`
}

// Typing is the player's typing indicator.
type Typing struct {
	State TypingState `json:"state"`
}

// RequestVote is an early guess (D2, D11).
type RequestVote struct{}

// SubmitGuess is the player's vote, once per round.
type SubmitGuess struct {
	Guess Guess `json:"guess"`
}

// Resume re-attaches a seat within the resume grace.
type Resume struct {
	Token string `json:"token"`
}

// Report reports the current or just-revealed conversation (D6).
type Report struct {
	Reason ReportReason `json:"reason"`
}

func (FindSession) EventType() string       { return TypeFindSession }
func (CancelSearch) EventType() string      { return TypeCancelSearch }
func (ClientChatMessage) EventType() string { return TypeChatMessage }
func (Typing) EventType() string            { return TypeTyping }
func (RequestVote) EventType() string       { return TypeRequestVote }
func (SubmitGuess) EventType() string       { return TypeSubmitGuess }
func (Resume) EventType() string            { return TypeResume }
func (Report) EventType() string            { return TypeReport }

func (FindSession) clientEvent()       {}
func (CancelSearch) clientEvent()      {}
func (ClientChatMessage) clientEvent() {}
func (Typing) clientEvent()            {}
func (RequestVote) clientEvent()       {}
func (SubmitGuess) clientEvent()       {}
func (Resume) clientEvent()            {}
func (Report) clientEvent()            {}

// ---- Server → client ----

// Searching confirms the player is in the queue.
type Searching struct{}

// MatchFound starts a round. Times are Unix ms; the client derives its countdown from EndsAt and the ServerNow offset.
type MatchFound struct {
	RoundID         string `json:"roundId"`
	ServerNow       int64  `json:"serverNow"`
	EndsAt          int64  `json:"endsAt"`
	EarliestGuessAt int64  `json:"earliestGuessAt"`
	ResumeToken     string `json:"resumeToken"`
}

// ServerChatMessage is a chat line from the partner. From is always "partner".
type ServerChatMessage struct {
	ID   string `json:"id"`
	From string `json:"from"`
	Text string `json:"text"`
	At   int64  `json:"at"`
}

// FromPartner is the only value of ServerChatMessage.From.
const FromPartner = "partner"

// MessageAck confirms a player's message was delivered.
type MessageAck struct {
	ClientMsgID string `json:"clientMsgId"`
	ID          string `json:"id"`
	At          int64  `json:"at"`
}

// MessageRejected refuses a player's message (moderation, rate limit, length).
type MessageRejected struct {
	ClientMsgID string    `json:"clientMsgId"`
	Code        ErrorCode `json:"code"`
}

// PartnerTyping is the partner's (normalized) typing indicator.
type PartnerTyping struct {
	State TypingState `json:"state"`
}

// PartnerDeciding tells the player their partner locked their chat to vote early (D2). Sent for bots too.
type PartnerDeciding struct{}

// ReportAck confirms a report was stored (D6).
type ReportAck struct{}

// TimerSync corrects clock drift; sent on resume and every 30 s.
type TimerSync struct {
	ServerNow int64 `json:"serverNow"`
	EndsAt    int64 `json:"endsAt"`
}

// RoundEnd ends the chat phase for this seat and opens the vote.
type RoundEnd struct {
	Reason     RoundEndReason `json:"reason"`
	VoteEndsAt int64          `json:"voteEndsAt"`
}

// RevealResult tells the player who they talked to. It never names the model or persona.
// YourGuess and Correct are nil when the player did not vote in time (D12).
type RevealResult struct {
	Partner   PartnerType `json:"partner"`
	YourGuess *Guess      `json:"yourGuess"`
	Correct   *bool       `json:"correct"`
	Stats     RevealStats `json:"stats"`
}

// RevealStats is the small stats block shown on the reveal screen.
type RevealStats struct {
	GlobalAccuracy *float64 `json:"globalAccuracy"`
}

// ErrorEvent is a connection-level error.
type ErrorEvent struct {
	Code          ErrorCode `json:"code"`
	RetryAfterSec int       `json:"retryAfterSec,omitempty"`
}

func (Searching) EventType() string         { return TypeSearching }
func (MatchFound) EventType() string        { return TypeMatchFound }
func (ServerChatMessage) EventType() string { return TypeChatMessage }
func (MessageAck) EventType() string        { return TypeMessageAck }
func (MessageRejected) EventType() string   { return TypeMessageRejected }
func (PartnerTyping) EventType() string     { return TypePartnerTyping }
func (PartnerDeciding) EventType() string   { return TypePartnerDeciding }
func (ReportAck) EventType() string         { return TypeReportAck }
func (TimerSync) EventType() string         { return TypeTimerSync }
func (RoundEnd) EventType() string          { return TypeRoundEnd }
func (RevealResult) EventType() string      { return TypeRevealResult }
func (ErrorEvent) EventType() string        { return TypeError }

func (Searching) serverEvent()         {}
func (MatchFound) serverEvent()        {}
func (ServerChatMessage) serverEvent() {}
func (MessageAck) serverEvent()        {}
func (MessageRejected) serverEvent()   {}
func (PartnerTyping) serverEvent()     {}
func (PartnerDeciding) serverEvent()   {}
func (ReportAck) serverEvent()         {}
func (TimerSync) serverEvent()         {}
func (RoundEnd) serverEvent()          {}
func (RevealResult) serverEvent()      {}
func (ErrorEvent) serverEvent()        {}
