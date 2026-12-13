package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// clientFields lists, per client event type, the exact JSON keys allowed besides "type". encoding/json matches keys
// case-insensitively, so Decode checks keys itself before the strict struct decode.
var clientFields = map[string][]string{
	TypeFindSession:  {"ageConfirmed"},
	TypeCancelSearch: nil,
	TypeChatMessage:  {"clientMsgId", "text"},
	TypeTyping:       {"state"},
	TypeRequestVote:  nil,
	TypeSubmitGuess:  {"guess"},
	TypeResume:       {"token"},
	TypeReport:       {"reason"},
}

// Decode parses one browser frame. It rejects frames over MaxFrameBytes, invalid UTF-8, unknown types, unknown or
// wrongly typed fields and out-of-range values. Chat text is NFC-normalized and must then fit in MaxTextBytes.
// Every error is an *Error whose Code is what the client should be sent.
func Decode(b []byte) (ClientEvent, error) {
	if len(b) > MaxFrameBytes {
		return nil, newError(ErrProtocolInvalid, ErrFrameTooLarge, strconv.Itoa(len(b))+" bytes")
	}
	if !utf8.Valid(b) {
		return nil, newError(ErrProtocolInvalid, ErrMalformed, "invalid UTF-8")
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		return nil, newError(ErrProtocolInvalid, ErrMalformed, "not a JSON object")
	}
	var typ string
	if raw, ok := keys["type"]; !ok || json.Unmarshal(raw, &typ) != nil {
		return nil, newError(ErrProtocolInvalid, ErrUnknownType, "missing or non-string type")
	}
	allowed, ok := clientFields[typ]
	if !ok {
		return nil, newError(ErrProtocolInvalid, ErrUnknownType, strconv.Quote(typ))
	}
	for k := range keys {
		if k != "type" && !slices.Contains(allowed, k) {
			return nil, newError(ErrProtocolInvalid, ErrInvalidField, "unknown field "+strconv.Quote(k))
		}
	}

	switch typ {
	case TypeFindSession:
		var w struct {
			Type string `json:"type"`
			FindSession
		}
		if err := strict(b, &w); err != nil {
			return nil, err
		}
		if !w.AgeConfirmed {
			return nil, newError(ErrAgeNotConfirmed, ErrNotAdult, "")
		}
		return w.FindSession, nil
	case TypeCancelSearch:
		return CancelSearch{}, nil
	case TypeChatMessage:
		var w struct {
			Type string `json:"type"`
			ClientChatMessage
		}
		if err := strict(b, &w); err != nil {
			return nil, err
		}
		if err := checkID("clientMsgId", w.ClientMsgID, MaxIDBytes); err != nil {
			return nil, err
		}
		w.Text = norm.NFC.String(w.Text)
		if w.Text == "" {
			return nil, newError(ErrProtocolInvalid, ErrInvalidField, "empty text")
		}
		if len(w.Text) > MaxTextBytes {
			return nil, newError(ErrChatTooLong, ErrTextTooLong, strconv.Itoa(len(w.Text))+" bytes")
		}
		return w.ClientChatMessage, nil
	case TypeTyping:
		var w struct {
			Type string `json:"type"`
			Typing
		}
		if err := strict(b, &w); err != nil {
			return nil, err
		}
		if w.State != TypingStart && w.State != TypingStop {
			return nil, invalidEnum("state")
		}
		return w.Typing, nil
	case TypeRequestVote:
		return RequestVote{}, nil
	case TypeSubmitGuess:
		var w struct {
			Type string `json:"type"`
			SubmitGuess
		}
		if err := strict(b, &w); err != nil {
			return nil, err
		}
		if w.Guess != GuessHuman && w.Guess != GuessAI {
			return nil, invalidEnum("guess")
		}
		return w.SubmitGuess, nil
	case TypeResume:
		var w struct {
			Type string `json:"type"`
			Resume
		}
		if err := strict(b, &w); err != nil {
			return nil, err
		}
		if err := checkID("token", w.Token, MaxTokenBytes); err != nil {
			return nil, err
		}
		return w.Resume, nil
	case TypeReport:
		var w struct {
			Type string `json:"type"`
			Report
		}
		if err := strict(b, &w); err != nil {
			return nil, err
		}
		switch w.Reason {
		case ReasonHarassment, ReasonSexual, ReasonHate, ReasonSpam, ReasonOther:
			return w.Report, nil
		}
		return nil, invalidEnum("reason")
	}
	// Unreachable: clientFields and this switch list the same types (TestDecodeCoversEveryClientType).
	return nil, newError(ErrProtocolInvalid, ErrUnknownType, strconv.Quote(typ))
}

// Encode renders a server event as one frame: {"type":…,"seq":…, …payload}.
func Encode(seq uint64, ev ServerEvent) ([]byte, error) {
	payload, err := json.Marshal(ev)
	if err != nil {
		return nil, fmt.Errorf("protocol: encode %s: %w", ev.EventType(), err)
	}
	if len(payload) < 2 || payload[0] != '{' {
		return nil, fmt.Errorf("protocol: encode %s: payload is not an object", ev.EventType())
	}
	var buf bytes.Buffer
	buf.Grow(len(payload) + 40)
	buf.WriteString(`{"type":`)
	buf.WriteString(strconv.Quote(ev.EventType())) // types are plain ASCII, so Go quoting is valid JSON
	buf.WriteString(`,"seq":`)
	buf.WriteString(strconv.FormatUint(seq, 10))
	if len(payload) > 2 { // not "{}"
		buf.WriteByte(',')
	}
	buf.Write(payload[1:])
	return buf.Bytes(), nil
}

func strict(b []byte, v any) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	// The json error text is not kept: it can quote bytes of the frame, i.e. player text.
	if dec.Decode(v) != nil {
		return newError(ErrProtocolInvalid, ErrInvalidField, "wrong field type")
	}
	if dec.More() {
		return newError(ErrProtocolInvalid, ErrMalformed, "trailing data")
	}
	return nil
}

func checkID(field, v string, maxBytes int) error {
	if v == "" || len(v) > maxBytes {
		return newError(ErrProtocolInvalid, ErrInvalidField, field+" must be 1.."+strconv.Itoa(maxBytes)+" bytes")
	}
	return nil
}

func invalidEnum(field string) error {
	return newError(ErrProtocolInvalid, ErrInvalidField, "bad value for "+field)
}
