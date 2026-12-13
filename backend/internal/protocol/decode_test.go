package protocol

import (
	"encoding/json/v2"
	"errors"
	"strings"
	"testing"
)

func TestDecode(t *testing.T) {
	_, c := loadSchema(t)
	clientSchema := compile(t, c, "ClientEvent")

	nfd := strings.Repeat("e\u0301", 200) // 600 bytes as NFD, 400 bytes as NFC
	nfc := strings.Repeat("\u00e9", 200)

	cases := []struct {
		name  string
		frame string
		code  ErrorCode // "" = accepted
		msgID string    // expected Error.ClientMsgID
		// goOnly marks rules the schema can't express (bytes after NFC, whitespace, frame size): there the schema
		// accepts and Decode refuses. Everywhere else both must agree.
		goOnly bool
		check  func(t *testing.T, ev ClientEvent)
	}{
		{name: "find_session", frame: `{"type":"find_session","ageConfirmed":true}`},
		{name: "find_session without age", frame: `{"type":"find_session"}`, code: ErrAgeNotConfirmed},
		{name: "find_session age false", frame: `{"type":"find_session","ageConfirmed":false}`, code: ErrAgeNotConfirmed},
		{name: "find_session age null", frame: `{"type":"find_session","ageConfirmed":null}`, code: ErrProtocolInvalid},
		{name: "find_session age as string", frame: `{"type":"find_session","ageConfirmed":"true"}`, code: ErrProtocolInvalid},
		{name: "cancel_search", frame: `{"type":"cancel_search"}`},
		{name: "chat_message", frame: `{"type":"chat_message","clientMsgId":"c1","text":"hi"}`},
		{name: "chat_message NFD is normalized and counted after NFC", frame: `{"type":"chat_message","clientMsgId":"c1","text":"` + nfd + `"}`,
			check: func(t *testing.T, ev ClientEvent) {
				if got := ev.(ChatMessage).Text; got != nfc {
					t.Errorf("text not NFC-normalized: %q", got)
				}
			}},
		{name: "chat_message exactly 512 bytes", frame: `{"type":"chat_message","clientMsgId":"c1","text":"` + strings.Repeat("a", 512) + `"}`},
		{name: "chat_message 513 ASCII bytes", frame: `{"type":"chat_message","clientMsgId":"c1","text":"` + strings.Repeat("a", 513) + `"}`,
			code: ErrChatTooLong, msgID: "c1"},
		{name: "chat_message 513 bytes in 2-byte runes", frame: `{"type":"chat_message","clientMsgId":"c9","text":"a` + strings.Repeat("é", 256) + `"}`,
			code: ErrChatTooLong, msgID: "c9", goOnly: true},
		{name: "chat_message empty text", frame: `{"type":"chat_message","clientMsgId":"c1","text":""}`, code: ErrProtocolInvalid, msgID: "c1"},
		{name: "chat_message whitespace only", frame: `{"type":"chat_message","clientMsgId":"c1","text":" \n\t "}`, code: ErrProtocolInvalid, msgID: "c1", goOnly: true},
		{name: "chat_message control char NUL", frame: `{"type":"chat_message","clientMsgId":"c1","text":"hi\u0000there"}`, code: ErrProtocolInvalid, msgID: "c1", goOnly: true},
		{name: "chat_message control char ESC", frame: `{"type":"chat_message","clientMsgId":"c1","text":"hi\u001b[31m"}`, code: ErrProtocolInvalid, msgID: "c1", goOnly: true},
		{name: "chat_message BiDi override", frame: `{"type":"chat_message","clientMsgId":"c1","text":"hi\u202ethere"}`, code: ErrProtocolInvalid, msgID: "c1", goOnly: true},
		{name: "chat_message Zalgo combining marks", frame: `{"type":"chat_message","clientMsgId":"c1","text":"x` + strings.Repeat("\u0301", MaxCombiningMarks+1) + `"}`, code: ErrProtocolInvalid, msgID: "c1", goOnly: true},
		{name: "chat_message Arabic", frame: `{"type":"chat_message","clientMsgId":"c1","text":"مرحبا"}`, code: ErrChatNotEnglish, msgID: "c1", goOnly: true},
		{name: "chat_message English with one Cyrillic letter", frame: `{"type":"chat_message","clientMsgId":"c2","text":"h\u0435llo"}`, code: ErrChatNotEnglish, msgID: "c2", goOnly: true},
		{name: "chat_message Chinese", frame: `{"type":"chat_message","clientMsgId":"c1","text":"ok 你好"}`, code: ErrChatNotEnglish, msgID: "c1", goOnly: true},
		{name: "chat_message Greek", frame: `{"type":"chat_message","clientMsgId":"c1","text":"γεια"}`, code: ErrChatNotEnglish, msgID: "c1", goOnly: true},
		{name: "chat_message Latin-script Spanish passes", frame: `{"type":"chat_message","clientMsgId":"c1","text":"¿qué tal? señor"}`},
		{name: "chat_message digits, symbols and punctuation", frame: `{"type":"chat_message","clientMsgId":"c1","text":"2+2=4?! $5, 50% off… <3 :) ♥ ©"}`},
		{name: "chat_message normal emoji and accents", frame: `{"type":"chat_message","clientMsgId":"c1","text":"café 👋🏽 ok"}`},
		{name: "chat_message missing text", frame: `{"type":"chat_message","clientMsgId":"c1"}`, code: ErrProtocolInvalid, msgID: "c1"},
		{name: "chat_message missing clientMsgId", frame: `{"type":"chat_message","text":"hi"}`, code: ErrProtocolInvalid},
		{name: "chat_message bad clientMsgId", frame: `{"type":"chat_message","clientMsgId":"a b","text":"hi"}`, code: ErrProtocolInvalid},
		{name: "chat_message clientMsgId too long", frame: `{"type":"chat_message","clientMsgId":"` + strings.Repeat("x", 65) + `","text":"hi"}`, code: ErrProtocolInvalid},
		{name: "chat_message text as number", frame: `{"type":"chat_message","clientMsgId":"c1","text":5}`, code: ErrProtocolInvalid},
		{name: "chat_message text null", frame: `{"type":"chat_message","clientMsgId":"c1","text":null}`, code: ErrProtocolInvalid, msgID: "c1"},
		{name: "unknown field", frame: `{"type":"chat_message","clientMsgId":"c1","text":"hi","from":"partner"}`, code: ErrProtocolInvalid},
		{name: "mis-cased field", frame: `{"type":"chat_message","ClientMsgId":"c1","text":"hi"}`, code: ErrProtocolInvalid},
		{name: "duplicate field", frame: `{"type":"chat_message","clientMsgId":"c1","text":"hi","text":"ho"}`, code: ErrProtocolInvalid, goOnly: true},
		{name: "typing", frame: `{"type":"typing","state":"stop"}`},
		{name: "typing bad state", frame: `{"type":"typing","state":"paused"}`, code: ErrProtocolInvalid},
		{name: "request_vote", frame: `{"type":"request_vote"}`},
		{name: "request_vote with payload", frame: `{"type":"request_vote","now":true}`, code: ErrProtocolInvalid},
		{name: "leave_session", frame: `{"type":"leave_session"}`},
		{name: "leave_session with payload", frame: `{"type":"leave_session","now":true}`, code: ErrProtocolInvalid},
		{name: "submit_guess", frame: `{"type":"submit_guess","guess":"human"}`},
		{name: "submit_guess bad value", frame: `{"type":"submit_guess","guess":"robot"}`, code: ErrProtocolInvalid},
		{name: "resume", frame: `{"type":"resume","token":"rt_Q2hhdEJ1YmJsZTEy","lastSeq":6}`},
		{name: "resume lastSeq zero", frame: `{"type":"resume","token":"rt_Q2hhdEJ1YmJsZTEy","lastSeq":0}`},
		{name: "resume missing lastSeq", frame: `{"type":"resume","token":"rt_Q2hhdEJ1YmJsZTEy"}`, code: ErrProtocolInvalid},
		{name: "resume null lastSeq", frame: `{"type":"resume","token":"rt_Q2hhdEJ1YmJsZTEy","lastSeq":null}`, code: ErrProtocolInvalid},
		{name: "resume negative lastSeq", frame: `{"type":"resume","token":"rt_Q2hhdEJ1YmJsZTEy","lastSeq":-1}`, code: ErrProtocolInvalid},
		{name: "resume short token", frame: `{"type":"resume","token":"abc","lastSeq":0}`, code: ErrProtocolInvalid},
		{name: "report", frame: `{"type":"report","reason":"spam"}`},
		{name: "report free text", frame: `{"type":"report","reason":"he was rude"}`, code: ErrProtocolInvalid},
		{name: "unknown type", frame: `{"type":"match_found"}`, code: ErrProtocolInvalid},
		{name: "missing type", frame: `{"clientMsgId":"c1","text":"hi"}`, code: ErrProtocolInvalid},
		{name: "type not a string", frame: `{"type":7}`, code: ErrProtocolInvalid},
		{name: "mis-cased type key", frame: `{"Type":"cancel_search"}`, code: ErrProtocolInvalid},
		{name: "not an object", frame: `["cancel_search"]`, code: ErrProtocolInvalid},
		{name: "truncated JSON", frame: `{"type":"cancel_search"`, code: ErrProtocolInvalid},
		{name: "trailing data", frame: `{"type":"cancel_search"} {}`, code: ErrProtocolInvalid},
		{name: "invalid UTF-8", frame: "{\"type\":\"chat_message\",\"clientMsgId\":\"c1\",\"text\":\"\xff\"}", code: ErrProtocolInvalid},
		{name: "empty frame", frame: ``, code: ErrProtocolInvalid},
		{name: "frame over 1 KB", frame: `{"type":"chat_message","clientMsgId":"c1","text":"` + strings.Repeat("\\u0041", 200) + `"}`,
			code: ErrProtocolInvalid, goOnly: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, err := Decode([]byte(tc.frame))
			if tc.code == "" {
				if err != nil {
					t.Fatalf("want ok, got %v", err)
				}
				if tc.check != nil {
					tc.check(t, ev)
				}
			} else {
				var pe *Error
				if !errors.As(err, &pe) {
					t.Fatalf("want *Error %s, got %v (%#v)", tc.code, err, ev)
				}
				if pe.Code != tc.code || pe.ClientMsgID != tc.msgID {
					t.Fatalf("want %s/%q, got %s/%q (%s)", tc.code, tc.msgID, pe.Code, pe.ClientMsgID, pe.Reason)
				}
				if strings.Contains(pe.Error(), "hi") || strings.Contains(pe.Error(), "rude") {
					t.Fatalf("error leaks player text: %v", pe)
				}
			}

			// The schema and Decode agree, except on the rules only Go can check.
			if !jsonOK(tc.frame) {
				return // not JSON: nothing for the schema to say
			}
			schemaOK := validate(t, clientSchema, []byte(tc.frame)) == nil
			if want := tc.code == "" || tc.goOnly; schemaOK != want {
				t.Errorf("schema accepts=%v, but Decode code=%q goOnly=%v", schemaOK, tc.code, tc.goOnly)
			}
		})
	}
}

// jsonOK reports whether s is one valid JSON value, the precondition for asking the schema about it.
func jsonOK(s string) bool {
	var v any
	return json.Unmarshal([]byte(s), &v) == nil
}

func TestEncodeGuards(t *testing.T) {
	if _, err := Encode(0, Searching{}); err == nil {
		t.Error("Encode(0, Searching{}) succeeded, want error for seq == 0")
	}
	if _, err := Encode(1, nil); err == nil {
		t.Error("Encode(1, nil) succeeded, want error for nil event")
	}
	if _, err := EncodeClient(nil); err == nil {
		t.Error("EncodeClient(nil) succeeded, want error for nil event")
	}
}
