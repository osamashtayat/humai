package protocol

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const schemaPath = "../../../contracts/protocol.schema.json"

// schemaDoc is the raw schema, for reading $defs, examples and enums.
type schemaDoc struct {
	Defs map[string]struct {
		OneOf []struct {
			Ref string `json:"$ref"`
		} `json:"oneOf"`
		Enum       []string `json:"enum"`
		Properties map[string]struct {
			Const any `json:"const"`
		} `json:"properties"`
		Examples []jsontext.Value `json:"examples"`
	} `json:"$defs"`
}

func loadSchema(t *testing.T) (schemaDoc, *jsonschema.Compiler) {
	t.Helper()
	raw, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var doc schemaDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("schema is not valid JSON for this test: %v", err)
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.AssertFormat()
	if err := c.AddResource("protocol.schema.json", inst); err != nil {
		t.Fatal(err)
	}
	return doc, c
}

func compile(t *testing.T, c *jsonschema.Compiler, def string) *jsonschema.Schema {
	t.Helper()
	s, err := c.Compile("protocol.schema.json#/$defs/" + def)
	if err != nil {
		t.Fatalf("compile %s: %v", def, err)
	}
	return s
}

func validate(t *testing.T, s *jsonschema.Schema, frame []byte) error {
	t.Helper()
	v, err := jsonschema.UnmarshalJSON(bytes.NewReader(frame))
	if err != nil {
		t.Fatalf("not JSON: %s", frame)
	}
	return s.Validate(v)
}

// unionDefs returns the $defs a union (ClientEvent / ServerEvent) points to, keyed by wire type.
func unionDefs(t *testing.T, doc schemaDoc, union string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, ref := range doc.Defs[union].OneOf {
		name := strings.TrimPrefix(ref.Ref, "#/$defs/")
		typ, ok := doc.Defs[name].Properties["type"].Const.(string)
		if !ok {
			t.Fatalf("%s: no `type` const", name)
		}
		if _, dup := out[typ]; dup {
			t.Fatalf("%s: type %q appears twice", union, typ)
		}
		out[typ] = name
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func TestContract_SchemaAndGoHaveTheSameEvents(t *testing.T) {
	doc, _ := loadSchema(t)
	if got, want := sortedKeys(clientEvents), sortedKeys(unionDefs(t, doc, "ClientEvent")); !slices.Equal(got, want) {
		t.Errorf("client events: Go %v, schema %v", got, want)
	}
	if got, want := sortedKeys(serverEvents), sortedKeys(unionDefs(t, doc, "ServerEvent")); !slices.Equal(got, want) {
		t.Errorf("server events: Go %v, schema %v", got, want)
	}
}

func TestContract_EveryEventHasASchemaExample(t *testing.T) {
	doc, _ := loadSchema(t)
	for _, union := range []string{"ClientEvent", "ServerEvent"} {
		for typ, def := range unionDefs(t, doc, union) {
			if len(doc.Defs[def].Examples) == 0 {
				t.Errorf("%s (%s) has no example in the schema", def, typ)
			}
		}
	}
	if len(doc.Defs["StatsResponse"].Examples) == 0 {
		t.Error("StatsResponse has no example in the schema")
	}
}

// Schema examples must validate, decode strictly in Go and re-encode to the same JSON.
func TestContract_SchemaExamplesRoundTripThroughGo(t *testing.T) {
	doc, c := loadSchema(t)
	clientSchema, serverSchema := compile(t, c, "ClientEvent"), compile(t, c, "ServerEvent")

	for typ, def := range unionDefs(t, doc, "ClientEvent") {
		for _, ex := range doc.Defs[def].Examples {
			if err := validate(t, clientSchema, ex); err != nil {
				t.Errorf("%s example fails the schema: %v", def, err)
			}
			ev, err := Decode(ex)
			if err != nil {
				t.Errorf("%s example: Decode: %v", def, err)
				continue
			}
			if ev.EventType() != typ {
				t.Errorf("%s example decoded as %q", def, ev.EventType())
			}
			out, err := EncodeClient(ev)
			if err != nil {
				t.Fatal(err)
			}
			assertSameJSON(t, def, ex, out)
		}
	}

	for typ, def := range unionDefs(t, doc, "ServerEvent") {
		for _, ex := range doc.Defs[def].Examples {
			if err := validate(t, serverSchema, ex); err != nil {
				t.Errorf("%s example fails the schema: %v", def, err)
			}
			seq, ev, err := DecodeServer(ex)
			if err != nil {
				t.Errorf("%s example: DecodeServer: %v", def, err)
				continue
			}
			if ev.EventType() != typ {
				t.Errorf("%s example decoded as %q", def, ev.EventType())
			}
			out, err := Encode(seq, ev)
			if err != nil {
				t.Fatal(err)
			}
			assertSameJSON(t, def, ex, out)
		}
	}

	stats := compile(t, c, "StatsResponse")
	for _, ex := range doc.Defs["StatsResponse"].Examples {
		if err := validate(t, stats, ex); err != nil {
			t.Errorf("StatsResponse example fails the schema: %v", err)
		}
		var s StatsResponse
		if err := json.Unmarshal(ex, &s, strict); err != nil {
			t.Fatalf("StatsResponse example doesn't fit the Go type: %v", err)
		}
		out, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		assertSameJSON(t, "StatsResponse", ex, out)
	}
}

func ptr[T any](v T) *T { return &v }

// goExamples has one value per Go event type, with edge values (nils, zero omissions, empty lists).
var (
	goClientExamples = []ClientEvent{
		FindSession{AgeConfirmed: true},
		CancelSearch{},
		ChatMessage{ClientMsgID: "c-1", Text: "hi 👋 <script>&"},
		Typing{State: TypingStop},
		RequestVote{},
		LeaveSession{},
		SubmitGuess{Guess: GuessHuman},
		Resume{Token: "0123456789abcdef", LastSeq: 6},
		Report{Reason: ReportOther},
	}
	goServerExamples = []ServerEvent{
		Searching{},
		MatchFound{RoundID: "r1", ServerNow: 1, EndsAt: 120001, EarliestGuessAt: 45001, ResumeToken: "0123456789abcdef"},
		PartnerChatMessage{ID: "m1", Text: "yo", At: 5},
		MessageAck{ClientMsgID: "c-1", ID: "m2", At: 6},
		MessageRejected{ClientMsgID: "c-2", Code: ErrChatBlockedContent},
		PartnerTyping{State: TypingStart},
		TimerSync{ServerNow: 7, EndsAt: 120001},
		RoundEnd{Reason: RoundEndPartnerLeft, VoteEndsAt: 140001},
		PartnerDeciding{},
		ReportAck{},
		RevealResult{Partner: PartnerAI, YourGuess: ptr(GuessAI), Correct: ptr(true), Stats: RevealStats{GlobalAccuracy: ptr(0.5)}},
		RevealResult{Partner: PartnerHuman}, // no vote (D12), no data yet
		ErrorEvent{Code: ErrServerAICapacity, RetryAfterSec: 60},
		ErrorEvent{Code: ErrSessionExpired},
	}
	goStatsExamples = []StatsResponse{
		{UpdatedAt: 1}, // empty database: every rate null, models []
		{
			UpdatedAt: 2, Accuracy: Rate{Rate: ptr(0.6), N: 100}, AIShare: Rate{Rate: ptr(0.5), N: 120},
			AccuracyByPartner: AccuracyByPartner{Human: Rate{Rate: ptr(0.7), N: 50}, AI: Rate{Rate: ptr(0.5), N: 50}},
			Models:            []ModelStats{{Model: "m", PromptVersion: "partner.v2", FooledRate: 0.5, N: 50}},
		},
	}
)

// Every Go type marshals to something the schema accepts, and every Go type has a Go example.
func TestContract_GoExamplesValidate(t *testing.T) {
	_, c := loadSchema(t)
	clientSchema, serverSchema, stats := compile(t, c, "ClientEvent"), compile(t, c, "ServerEvent"), compile(t, c, "StatsResponse")

	seen := map[string]bool{}
	for _, ev := range goClientExamples {
		seen[ev.EventType()] = true
		frame, err := EncodeClient(ev)
		if err != nil {
			t.Fatal(err)
		}
		if err := validate(t, clientSchema, frame); err != nil {
			t.Errorf("%T: %s fails the schema: %v", ev, frame, err)
		}
		back, err := Decode(frame)
		if err != nil || !reflect.DeepEqual(back, ev) {
			t.Errorf("%T: Decode(EncodeClient(x)) = %#v, %v", ev, back, err)
		}
	}
	for typ := range clientEvents {
		if !seen[typ] {
			t.Errorf("client %q has no Go example", typ)
		}
	}

	clear(seen)
	for i, ev := range goServerExamples {
		seen[ev.EventType()] = true
		frame, err := Encode(uint64(i+1), ev)
		if err != nil {
			t.Fatal(err)
		}
		if err := validate(t, serverSchema, frame); err != nil {
			t.Errorf("%T: %s fails the schema: %v", ev, frame, err)
		}
		seq, back, err := DecodeServer(frame)
		if err != nil || seq != uint64(i+1) || !reflect.DeepEqual(back, ev) {
			t.Errorf("%T: DecodeServer(Encode(x)) = %d, %#v, %v", ev, seq, back, err)
		}
	}
	for typ := range serverEvents {
		if !seen[typ] {
			t.Errorf("server %q has no Go example", typ)
		}
	}

	for _, s := range goStatsExamples {
		out, err := EncodeStats(s)
		if err != nil {
			t.Fatal(err)
		}
		if err := validate(t, stats, out); err != nil {
			t.Errorf("StatsResponse %s fails the schema: %v", out, err)
		}
	}

	// Small model cells (n < 50) must be rejected by the schema.
	small := goStatsExamples[1]
	small.Models = []ModelStats{{Model: "m", PromptVersion: "partner.v2", FooledRate: 0.5, N: MinModelStatsN - 1}}
	out, err := EncodeStats(small)
	if err != nil {
		t.Fatal(err)
	}
	if validate(t, stats, out) == nil {
		t.Errorf("schema accepts StatsResponse model cell with n = %d (< %d)", MinModelStatsN-1, MinModelStatsN)
	}
}

func TestContract_ErrorCodes(t *testing.T) {
	doc, _ := loadSchema(t)
	want := doc.Defs["ErrorCode"].Enum
	codes := AllErrorCodes()
	got := make([]string, len(codes))
	for i, c := range codes {
		got[i] = string(c)
	}
	if !slices.Equal(got, want) {
		t.Errorf("error codes: Go %v, schema %v", got, want)
	}

	md, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "protocol.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range codes {
		// A table row: | `code` | user text | ... with non-empty text.
		row := ""
		for line := range strings.Lines(string(md)) {
			if strings.HasPrefix(line, "| `"+string(c)+"` |") {
				row = line
				break
			}
		}
		cells := strings.Split(row, "|")
		if len(cells) < 3 || strings.TrimSpace(cells[2]) == "" {
			t.Errorf("docs/protocol.md has no user-facing text for %s", c)
		}
	}
}

func assertSameJSON(t *testing.T, name string, want, got []byte) {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(want, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(got, &b); err != nil {
		t.Fatalf("%s: Go produced invalid JSON %s", name, got)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("%s: round trip changed the frame\n want %s\n  got %s", name, want, got)
	}
}
