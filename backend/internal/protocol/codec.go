package protocol

import (
	"encoding/json/v2"
	"errors"
	"strconv"
)

// strict makes json/v2 reject unknown members. json/v2 is also case-sensitive and rejects duplicate names,
// invalid UTF-8 and trailing data by default, which is what the schema's `additionalProperties: false` means.
//
//archcheck:allow package-state: immutable json/v2 option value
var strict = json.RejectUnknownMembers(true)

type validator interface{ validate() *Error }

// Decode parses one inbound frame. It returns a value type (e.g. ChatMessage) or an *Error whose Code is
// protocol.invalid, age.not_confirmed, chat.too_long or chat.not_english. ChatMessage.Text comes back NFC-normalized.
func Decode(frame []byte) (ClientEvent, error) {
	if len(frame) > MaxFrameBytes {
		return nil, invalid("frame exceeds MaxFrameBytes")
	}
	t, err := peekType(frame)
	if err != nil {
		return nil, err
	}
	dec, ok := clientEvents[t]
	if !ok {
		return nil, invalid("unknown event type")
	}
	ev, e := dec(frame)
	if e != nil {
		return nil, e
	}
	return ev, nil
}

// Encode serializes a server event with its envelope: `{"type":…,"seq":…,…payload}`.
func Encode(seq uint64, ev ServerEvent) ([]byte, error) {
	if ev == nil {
		return nil, errors.New("protocol: encode nil server event")
	}
	if seq == 0 {
		return nil, errors.New("protocol: seq must be >= 1")
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return nil, err
	}
	return envelope(ev.EventType(), &seq, body), nil
}

// EncodeClient serializes a client event. The server never sends these; the load generator and tests do.
func EncodeClient(ev ClientEvent) ([]byte, error) {
	if ev == nil {
		return nil, errors.New("protocol: encode nil client event")
	}
	body, err := json.Marshal(ev)
	if err != nil {
		return nil, err
	}
	return envelope(ev.EventType(), nil, body), nil
}

// DecodeServer parses one server frame as strictly as Decode does (shape only, no value rules). It exists for the
// load generator and the contract test; the server itself never calls it.
func DecodeServer(frame []byte) (seq uint64, ev ServerEvent, err error) {
	t, perr := peekType(frame)
	if perr != nil {
		return 0, nil, perr
	}
	dec, ok := serverEvents[t]
	if !ok {
		return 0, nil, invalid("unknown event type")
	}
	seq, ev, e := dec(frame)
	if e != nil {
		return 0, nil, e
	}
	if seq == 0 {
		return 0, nil, invalid("seq is missing")
	}
	return seq, ev, nil
}

// envelope splices type (and seq) in front of a marshalled payload object.
func envelope(typ string, seq *uint64, body []byte) []byte {
	out := make([]byte, 0, len(body)+len(typ)+32)
	out = append(out, `{"type":`...)
	out = strconv.AppendQuote(out, typ) // wire types are ASCII identifiers, so Go quoting is valid JSON
	if seq != nil {
		out = append(out, `,"seq":`...)
		out = strconv.AppendUint(out, *seq, 10)
	}
	if len(body) > 2 { // body is "{…}"; "{}" adds nothing
		out = append(out, ',')
		out = append(out, body[1:]...)
	} else {
		out = append(out, '}')
	}
	return out
}

// peekType reads only `type`. The strict decode that follows checks everything else.
func peekType(frame []byte) (string, *Error) {
	var p struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(frame, &p); err != nil {
		return "", invalid("malformed JSON")
	}
	if p.Type == "" {
		return "", invalid("type is missing")
	}
	return p.Type, nil
}

func decodeClient[T any, PT interface {
	*T
	validator
}](frame []byte) (ClientEvent, *Error) {
	var ev T
	w := struct {
		Type  string `json:"type"`
		Event PT     `json:",embed"`
	}{Event: &ev}
	if err := json.Unmarshal(frame, &w, strict); err != nil {
		return nil, jsonError(err)
	}
	if e := PT(&ev).validate(); e != nil {
		return nil, e
	}
	return any(ev).(ClientEvent), nil
}

func decodeServer[T any](frame []byte) (uint64, ServerEvent, *Error) {
	var ev T
	w := struct {
		Type  string `json:"type"`
		Seq   uint64 `json:"seq"`
		Event *T     `json:",embed"`
	}{Event: &ev}
	if err := json.Unmarshal(frame, &w, strict); err != nil {
		return 0, nil, jsonError(err)
	}
	return w.Seq, any(ev).(ServerEvent), nil
}

// jsonError hides the json error text: it can quote member names a client chose.
func jsonError(err error) *Error {
	var pe *Error
	if errors.As(err, &pe) {
		return pe
	}
	return invalid("malformed frame: unknown field, wrong type or bad JSON")
}
