package protocol

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	nfd := strings.Repeat("é", 128) // 384 bytes in NFD, 256 bytes in NFC
	tests := []struct {
		name     string
		in       string
		want     ClientEvent
		code     ErrorCode
		sentinel error
	}{
		{name: "find_session", in: `{"type":"find_session","ageConfirmed":true}`, want: FindSession{AgeConfirmed: true}},
		{name: "cancel_search", in: `{"type":"cancel_search"}`, want: CancelSearch{}},
		{name: "chat_message", in: `{"type":"chat_message","clientMsgId":"a","text":"hi"}`,
			want: ClientChatMessage{ClientMsgID: "a", Text: "hi"}},
		{name: "typing", in: `{"type":"typing","state":"stop"}`, want: Typing{State: TypingStop}},
		{name: "request_vote", in: `{"type":"request_vote"}`, want: RequestVote{}},
		{name: "submit_guess", in: `{"type":"submit_guess","guess":"human"}`, want: SubmitGuess{Guess: GuessHuman}},
		{name: "resume", in: `{"type":"resume","token":"t"}`, want: Resume{Token: "t"}},
		{name: "report", in: `{"type":"report","reason":"spam"}`, want: Report{Reason: ReasonSpam}},
		{name: "whitespace around frame", in: " {\"type\":\"cancel_search\"}\n", want: CancelSearch{}},
		{name: "text at 512 bytes", in: `{"type":"chat_message","clientMsgId":"a","text":"` + strings.Repeat("x", 512) + `"}`,
			want: ClientChatMessage{ClientMsgID: "a", Text: strings.Repeat("x", 512)}},
		{name: "text NFC-normalized", in: `{"type":"chat_message","clientMsgId":"a","text":"` + nfd + `"}`,
			want: ClientChatMessage{ClientMsgID: "a", Text: strings.Repeat("é", 128)}},

		{name: "text at 513 bytes", in: `{"type":"chat_message","clientMsgId":"a","text":"` + strings.Repeat("x", 513) + `"}`,
			code: ErrChatTooLong, sentinel: ErrTextTooLong},
		{name: "multibyte text over 512 bytes", in: `{"type":"chat_message","clientMsgId":"a","text":"` + strings.Repeat("é", 257) + `"}`,
			code: ErrChatTooLong, sentinel: ErrTextTooLong},
		{name: "frame over 1 KB", in: `{"type":"chat_message","clientMsgId":"a","text":"` + strings.Repeat("x", 1000) + `"}`,
			code: ErrProtocolInvalid, sentinel: ErrFrameTooLarge},
		{name: "age not confirmed", in: `{"type":"find_session","ageConfirmed":false}`,
			code: ErrAgeNotConfirmed, sentinel: ErrNotAdult},
		{name: "age missing", in: `{"type":"find_session"}`, code: ErrAgeNotConfirmed, sentinel: ErrNotAdult},
		{name: "age wrong type", in: `{"type":"find_session","ageConfirmed":"yes"}`,
			code: ErrProtocolInvalid, sentinel: ErrInvalidField},

		{name: "malformed JSON", in: `{"type":"typing",`, code: ErrProtocolInvalid, sentinel: ErrMalformed},
		{name: "not an object", in: `["typing"]`, code: ErrProtocolInvalid, sentinel: ErrMalformed},
		{name: "empty frame", in: ``, code: ErrProtocolInvalid, sentinel: ErrMalformed},
		{name: "trailing data", in: `{"type":"cancel_search"}{}`, code: ErrProtocolInvalid, sentinel: ErrMalformed},
		{name: "invalid UTF-8", in: "{\"type\":\"chat_message\",\"clientMsgId\":\"a\",\"text\":\"\xff\"}",
			code: ErrProtocolInvalid, sentinel: ErrMalformed},
		{name: "unknown type", in: `{"type":"hello"}`, code: ErrProtocolInvalid, sentinel: ErrUnknownType},
		{name: "server-only type", in: `{"type":"match_found"}`, code: ErrProtocolInvalid, sentinel: ErrUnknownType},
		{name: "missing type", in: `{"state":"start"}`, code: ErrProtocolInvalid, sentinel: ErrUnknownType},
		{name: "non-string type", in: `{"type":7}`, code: ErrProtocolInvalid, sentinel: ErrUnknownType},
		{name: "unknown field", in: `{"type":"typing","state":"start","x":1}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "field on empty event", in: `{"type":"cancel_search","why":"bored"}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "wrong-case field", in: `{"type":"typing","State":"start"}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "wrong field type", in: `{"type":"chat_message","clientMsgId":"a","text":5}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "bad typing state", in: `{"type":"typing","state":"maybe"}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "bad guess", in: `{"type":"submit_guess","guess":"robot"}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "missing guess", in: `{"type":"submit_guess"}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "bad report reason", in: `{"type":"report","reason":"boring"}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "empty text", in: `{"type":"chat_message","clientMsgId":"a","text":""}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "null text", in: `{"type":"chat_message","clientMsgId":"a","text":null}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "missing clientMsgId", in: `{"type":"chat_message","text":"hi"}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "long clientMsgId", in: `{"type":"chat_message","clientMsgId":"` + strings.Repeat("a", 65) + `","text":"hi"}`,
			code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "empty token", in: `{"type":"resume","token":""}`, code: ErrProtocolInvalid, sentinel: ErrInvalidField},
		{name: "long token", in: `{"type":"resume","token":"` + strings.Repeat("t", 129) + `"}`,
			code: ErrProtocolInvalid, sentinel: ErrInvalidField},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Decode([]byte(tt.in))
			if tt.code == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if !reflect.DeepEqual(got, tt.want) {
					t.Fatalf("got %#v, want %#v", got, tt.want)
				}
				return
			}
			var perr *Error
			if !errors.As(err, &perr) {
				t.Fatalf("got (%#v, %v), want *Error with code %s", got, err, tt.code)
			}
			if perr.Code != tt.code {
				t.Errorf("code %s, want %s (%v)", perr.Code, tt.code, err)
			}
			if !errors.Is(err, tt.sentinel) {
				t.Errorf("error %v is not %v", err, tt.sentinel)
			}
		})
	}
}

// Decode errors are logged by the transport, so they must never carry the frame's text.
func TestDecodeErrorsOmitPlayerText(t *testing.T) {
	const secret = "my-secret-words"
	for _, in := range []string{
		`{"type":"chat_message","clientMsgId":"a","text":"` + secret + strings.Repeat("x", 520) + `"}`,
		`{"type":"chat_message","clientMsgId":"a","text":"` + secret + `","extra":1}`,
		`{"type":"chat_message","clientMsgId":"a","text":["` + secret + `"]}`,
		`{"type":"chat_message","clientMsgId":"a","text":"` + secret + `"` + `,`,
	} {
		_, err := Decode([]byte(in))
		if err == nil {
			t.Fatalf("expected error for %s", in)
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error leaks text: %v", err)
		}
	}
}

func TestEncodeEnvelope(t *testing.T) {
	tests := []struct {
		ev   ServerEvent
		want string
	}{
		{Searching{}, `{"type":"searching","seq":1}`},
		{PartnerTyping{State: TypingStart}, `{"type":"partner_typing","seq":2,"state":"start"}`},
		{ErrorEvent{Code: ErrRateLimited}, `{"type":"error","seq":3,"code":"rate.limited"}`},
		{RevealResult{Partner: PartnerHuman},
			`{"type":"reveal_result","seq":4,"partner":"human","yourGuess":null,"correct":null,"stats":{"globalAccuracy":null}}`},
	}
	for i, tt := range tests {
		got, err := Encode(uint64(i+1), tt.ev)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != tt.want {
			t.Errorf("Encode(%T) = %s, want %s", tt.ev, got, tt.want)
		}
	}
}
