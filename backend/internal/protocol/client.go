package protocol

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"strings"
	"unicode"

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

// LeaveSession skips/leaves the round after 45 s (D13).
type LeaveSession struct{}

// SubmitGuess is the player's vote.
type SubmitGuess struct {
	Guess Guess `json:"guess"`
}

// Resume reattaches to a round after a dropped connection and replays events with seq > LastSeq.
type Resume struct {
	Token   string `json:"token"`
	LastSeq uint64 `json:"lastSeq"`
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
func (LeaveSession) EventType() string { return "leave_session" }
func (SubmitGuess) EventType() string  { return "submit_guess" }
func (Resume) EventType() string       { return "resume" }
func (Report) EventType() string       { return "report" }

func (FindSession) clientEvent()  {}
func (CancelSearch) clientEvent() {}
func (ChatMessage) clientEvent()  {}
func (Typing) clientEvent()       {}
func (RequestVote) clientEvent()  {}
func (LeaveSession) clientEvent() {}
func (SubmitGuess) clientEvent()  {}
func (Resume) clientEvent()       {}
func (Report) clientEvent()       {}

// clientEvents maps each wire type to its strict decoder. Decode returns values, not pointers.
//
//archcheck:allow package-state: read-only decoder table, never written
var clientEvents = map[string]func([]byte) (ClientEvent, *Error){
	"find_session":  decodeFindSession,
	"cancel_search": decodeClient[CancelSearch],
	"chat_message":  decodeClient[ChatMessage],
	"typing":        decodeClient[Typing],
	"request_vote":  decodeClient[RequestVote],
	"leave_session": decodeClient[LeaveSession],
	"submit_guess":  decodeClient[SubmitGuess],
	"resume":        decodeResume,
	"report":        decodeClient[Report],
}

func decodeFindSession(frame []byte) (ClientEvent, *Error) {
	var w struct {
		Type         string         `json:"type"`
		AgeConfirmed jsontext.Value `json:"ageConfirmed"`
	}
	if err := json.Unmarshal(frame, &w, strict); err != nil {
		return nil, jsonError(err)
	}
	if len(w.AgeConfirmed) == 0 {
		return nil, &Error{Code: ErrAgeNotConfirmed, Reason: "ageConfirmed is not true"}
	}
	if string(w.AgeConfirmed) == "null" {
		return nil, invalid("ageConfirmed must be boolean")
	}
	var confirmed bool
	if err := json.Unmarshal(w.AgeConfirmed, &confirmed); err != nil {
		return nil, invalid("ageConfirmed must be boolean")
	}
	if !confirmed {
		return nil, &Error{Code: ErrAgeNotConfirmed, Reason: "ageConfirmed is not true"}
	}
	return FindSession{AgeConfirmed: true}, nil
}

func decodeResume(frame []byte) (ClientEvent, *Error) {
	var w struct {
		Type    string  `json:"type"`
		Token   string  `json:"token"`
		LastSeq *uint64 `json:"lastSeq"`
	}
	if err := json.Unmarshal(frame, &w, strict); err != nil {
		return nil, jsonError(err)
	}
	if w.LastSeq == nil {
		return nil, invalid("lastSeq is missing or null")
	}
	ev := Resume{Token: w.Token, LastSeq: *w.LastSeq}
	if e := ev.validate(); e != nil {
		return nil, e
	}
	return ev, nil
}

func (*CancelSearch) validate() *Error { return nil }
func (*RequestVote) validate() *Error  { return nil }
func (*LeaveSession) validate() *Error { return nil }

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
	if reason := checkTextHygiene(e.Text); reason != "" {
		return &Error{Code: ErrProtocolInvalid, ClientMsgID: e.ClientMsgID, Reason: reason}
	}
	if HasNonLatinLetters(e.Text) {
		return &Error{Code: ErrChatNotEnglish, ClientMsgID: e.ClientMsgID, Reason: "text contains letters outside the Latin script"}
	}
	return nil
}

// HasNonLatinLetters reports a letter from any script but Latin (Arabic, Cyrillic, Greek, Han, Hangul…): the
// English-only rule (BE-21). Accented Latin letters, digits, punctuation, symbols and emoji are allowed. Foreign
// languages written in Latin letters pass; they can't be told apart from English reliably. The frontend runs the
// same check (`/(?!\p{Script=Latin})\p{L}/u`) before sending, and the bot's replies go through it too.
func HasNonLatinLetters(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
			return true
		}
	}
	return false
}

// checkTextHygiene rejects control characters, BiDi overrides/isolates and excessive combining marks (Zalgo).
func checkTextHygiene(s string) string {
	combining := 0
	for _, r := range s {
		if unicode.IsControl(r) {
			return "text contains control characters"
		}
		if isBiDiControl(r) {
			return "text contains BiDi control characters"
		}
		if unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Me, r) {
			combining++
			if combining > MaxCombiningMarks {
				return "text contains excessive combining marks"
			}
		} else {
			combining = 0
		}
	}
	return ""
}

func isBiDiControl(r rune) bool {
	return (r >= 0x202A && r <= 0x202E) || // LRE, RLE, PDF, LRO, RLO
		(r >= 0x2066 && r <= 0x2069) || // LRI, RLI, FSI, PDI
		r == 0x200E || r == 0x200F || // LRM, RLM
		r == 0x061C // ALM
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
