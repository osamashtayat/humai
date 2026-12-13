package protocol

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// ClientEvent is a frame the browser sends. The concrete types are the structs in this file.
// Decode returns them as values (ChatMessage, not *ChatMessage), so callers type-switch on the struct.
type ClientEvent interface {
	// EventType is the wire `type`.
	EventType() string
	clientEvent()
}

// Guess is the player's vote.
type Guess string

const (
	GuessHuman Guess = "human"
	GuessAI    Guess = "ai"
)

// TypingState is the state in `typing` and `partner_typing`.
type TypingState string

const (
	TypingStart TypingState = "start"
	TypingStop  TypingState = "stop"
)

// ReportReason is the fixed reason on a report (D6). There is no free text.
type ReportReason string

const (
	ReportHarassment ReportReason = "harassment"
	ReportSexual     ReportReason = "sexual"
	ReportHate       ReportReason = "hate"
	ReportSpam       ReportReason = "spam"
	ReportOther      ReportReason = "other"
)

// FindSession joins the queue. AgeConfirmed must be true (D7).
type FindSession struct {
	AgeConfirmed bool `json:"ageConfirmed"`
}

// CancelSearch leaves the queue.
type CancelSearch struct{}

// ChatMessage is a message from the player. After Decode, Text is NFC-normalized and at most MaxTextBytes.
type ChatMessage struct {
	ClientMsgID string `json:"clientMsgId"`
	Text        string `json:"text"`
}

// Typing reports that the player started or stopped typing.
type Typing struct {
	State TypingState `json:"state"`
}

// RequestVote asks to guess early (D2, D11).
type RequestVote struct{}

// SubmitGuess is the player's vote.
type SubmitGuess struct {
	Guess Guess `json:"guess"`
}

// Resume reattaches to a round after a dropped connection.
type Resume struct {
	Token string `json:"token"`
}

// Report reports the partner (D6).
type Report struct {
	Reason ReportReason `json:"reason"`
}

func (FindSession) EventType() string  { return "find_session" }
func (CancelSearch) EventType() string { return "cancel_search" }
func (ChatMessage) EventType() string  { return "chat_message" }
func (Typing) EventType() string       { return "typing" }
func (RequestVote) EventType() string  { return "request_vote" }
func (SubmitGuess) EventType() string  { return "submit_guess" }
func (Resume) EventType() string       { return "resume" }
func (Report) EventType() string       { return "report" }

func (FindSession) clientEvent()  {}
func (CancelSearch) clientEvent() {}
func (ChatMessage) clientEvent()  {}
func (Typing) clientEvent()       {}
func (RequestVote) clientEvent()  {}
func (SubmitGuess) clientEvent()  {}
func (Resume) clientEvent()       {}
func (Report) clientEvent()       {}

// clientEvents maps each wire type to its strict decoder. Decode returns values, not pointers.
var clientEvents = map[string]func([]byte) (ClientEvent, *Error){
	"find_session":  decodeClient[FindSession],
	"cancel_search": decodeClient[CancelSearch],
	"chat_message":  decodeClient[ChatMessage],
	"typing":        decodeClient[Typing],
	"request_vote":  decodeClient[RequestVote],
	"submit_guess":  decodeClient[SubmitGuess],
	"resume":        decodeClient[Resume],
	"report":        decodeClient[Report],
}

func (e *FindSession) validate() *Error {
	if !e.AgeConfirmed {
		return &Error{Code: ErrAgeNotConfirmed, Reason: "ageConfirmed is not true"}
	}
	return nil
}

func (*CancelSearch) validate() *Error { return nil }
func (*RequestVote) validate() *Error  { return nil }

func (e *ChatMessage) validate() *Error {
	if !validID(e.ClientMsgID) {
		return invalid("clientMsgId is missing or malformed")
	}
	// Normalize first, then count: the limit is in UTF-8 bytes after NFC (plan §2.1).
	e.Text = norm.NFC.String(e.Text)
	if len(e.Text) > MaxTextBytes {
		return &Error{Code: ErrChatTooLong, ClientMsgID: e.ClientMsgID, Reason: "text exceeds MaxTextBytes"}
	}
	if strings.TrimSpace(e.Text) == "" {
		return &Error{Code: ErrProtocolInvalid, ClientMsgID: e.ClientMsgID, Reason: "text is empty"}
	}
	return nil
}

func (e *Typing) validate() *Error {
	if e.State != TypingStart && e.State != TypingStop {
		return invalid("state must be start or stop")
	}
	return nil
}

func (e *SubmitGuess) validate() *Error {
	if e.Guess != GuessHuman && e.Guess != GuessAI {
		return invalid("guess must be human or ai")
	}
	return nil
}

func (e *Resume) validate() *Error {
	if len(e.Token) < MinTokenLen || len(e.Token) > MaxTokenLen || !urlSafe(e.Token) {
		return invalid("token is missing or malformed")
	}
	return nil
}

func (e *Report) validate() *Error {
	switch e.Reason {
	case ReportHarassment, ReportSexual, ReportHate, ReportSpam, ReportOther:
		return nil
	}
	return invalid("unknown report reason")
}

func validID(s string) bool { return s != "" && len(s) <= MaxIDLen && urlSafe(s) }

// urlSafe reports whether s uses only [A-Za-z0-9_-], the schema's id and token alphabet.
func urlSafe(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}
