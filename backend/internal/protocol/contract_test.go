package protocol

import (
	"bytes"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

const schemaPath = "../../../contracts/protocol.schema.json"

// schemaDoc is the schema as plain JSON, for reading the type sets.
type schemaDoc struct {
	Defs map[string]struct {
		OneOf []struct {
			Ref string `json:"$ref"`
		} `json:"oneOf"`
		Enum       []string `json:"enum"`
		Required   []string `json:"required"`
		Properties map[string]struct {
			Const any `json:"const"`
		} `json:"properties"`
	} `json:"$defs"`
}

func loadSchemaDoc(t *testing.T) schemaDoc {
	t.Helper()
	b, err := os.ReadFile(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	var d schemaDoc
	if err := json.Unmarshal(b, &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func compile(t *testing.T, def string) *jsonschema.Schema {
	t.Helper()
	f, err := os.Open(schemaPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("protocol.schema.json", doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("protocol.schema.json#/$defs/" + def)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func validate(t *testing.T, s *jsonschema.Schema, b []byte) error {
	t.Helper()
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("not JSON: %v: %s", err, b)
	}
	return s.Validate(inst)
}

// encodeClient renders a client event the way the browser does: {"type":…, …payload}.
func encodeClient(t *testing.T, ev ClientEvent) []byte {
	t.Helper()
	b, err := Encode(1, fakeServer{ev})
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "seq")
	out, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// fakeServer lets the test reuse Encode's envelope for client payloads.
type fakeServer struct{ ClientEvent }

func (f fakeServer) MarshalJSON() ([]byte, error) { return json.Marshal(f.ClientEvent) }
func (fakeServer) serverEvent()                   {}

func TestServerExamplesMatchSchema(t *testing.T) {
	s := compile(t, "ServerEvent")
	for _, ev := range serverExamples() {
		b, err := Encode(42, ev)
		if err != nil {
			t.Fatal(err)
		}
		if err := validate(t, s, b); err != nil {
			t.Errorf("%s: %s\n%v", ev.EventType(), b, err)
		}
	}
}

func TestClientExamplesMatchSchemaAndRoundTrip(t *testing.T) {
	s := compile(t, "ClientEvent")
	for _, ev := range clientExamples() {
		b := encodeClient(t, ev)
		if err := validate(t, s, b); err != nil {
			t.Errorf("%s: %s\n%v", ev.EventType(), b, err)
		}
		got, err := Decode(b)
		if err != nil {
			t.Errorf("%s: Decode(%s): %v", ev.EventType(), b, err)
			continue
		}
		if !reflect.DeepEqual(got, ev) {
			t.Errorf("%s: round trip got %#v, want %#v", ev.EventType(), got, ev)
		}
	}
}

func TestStatsMatchesSchema(t *testing.T) {
	s := compile(t, "Stats")
	empty := Stats{FooledRate: []FooledRate{}, UpdatedAt: 1765600000000} // no rounds yet: every ratio null
	for _, st := range []Stats{statsExample(), empty} {
		b, err := json.Marshal(st)
		if err != nil {
			t.Fatal(err)
		}
		if err := validate(t, s, b); err != nil {
			t.Errorf("%s\n%v", b, err)
		}
	}
	small := statsExample()
	small.FooledRate[0].N = MinFooledRateN - 1
	b, _ := json.Marshal(small)
	if validate(t, s, b) == nil {
		t.Errorf("schema accepts a fooledRate cell with n < %d", MinFooledRateN)
	}
}

func TestRevealWithoutVoteMatchesSchema(t *testing.T) {
	b, err := Encode(3, RevealResult{Partner: PartnerHuman}) // D12: no vote, nothing scored
	if err != nil {
		t.Fatal(err)
	}
	if err := validate(t, compile(t, "ServerEvent"), b); err != nil {
		t.Errorf("%s\n%v", b, err)
	}
}

func TestSchemaRejectsServerEventWithoutSeq(t *testing.T) {
	if validate(t, compile(t, "ServerEvent"), []byte(`{"type":"searching"}`)) == nil {
		t.Error("schema accepts a server event without seq")
	}
}

// schemaTypes maps each `type` const in def's oneOf to its $defs entry name.
func schemaTypes(t *testing.T, d schemaDoc, def string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, ref := range d.Defs[def].OneOf {
		name := strings.TrimPrefix(ref.Ref, "#/$defs/")
		c, ok := d.Defs[name].Properties["type"].Const.(string)
		if !ok {
			t.Fatalf("%s has no string type const", name)
		}
		out[c] = name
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

func TestTypeSetsMatchSchema(t *testing.T) {
	d := loadSchemaDoc(t)

	clientSchema := schemaTypes(t, d, "ClientEvent")
	clientGo := map[string]bool{}
	for _, ev := range clientExamples() {
		clientGo[ev.EventType()] = true
	}
	if a, b := sortedKeys(clientSchema), sortedKeys(clientGo); !slices.Equal(a, b) {
		t.Errorf("client types: schema %v, Go examples %v", a, b)
	}
	if a, b := sortedKeys(clientSchema), sortedKeys(clientFields); !slices.Equal(a, b) {
		t.Errorf("client types: schema %v, Decode %v", a, b)
	}
	// Decode's exact-key allowlist must equal the schema's properties.
	for typ, name := range clientSchema {
		var props []string
		for p := range d.Defs[name].Properties {
			if p != "type" {
				props = append(props, p)
			}
		}
		slices.Sort(props)
		want := slices.Sorted(slices.Values(clientFields[typ]))
		if !slices.Equal(props, want) {
			t.Errorf("%s fields: schema %v, Decode %v", typ, props, want)
		}
	}

	serverSchema := schemaTypes(t, d, "ServerEvent")
	serverGo := map[string]bool{}
	for _, ev := range serverExamples() {
		serverGo[ev.EventType()] = true
	}
	if a, b := sortedKeys(serverSchema), sortedKeys(serverGo); !slices.Equal(a, b) {
		t.Errorf("server types: schema %v, Go examples %v", a, b)
	}
}

// TestExamplesCoverEveryGoEvent finds every type with an EventType method in the package source, so a new Go event
// without an example (and so without a schema check) fails the build.
func TestExamplesCoverEveryGoEvent(t *testing.T) {
	fset := token.NewFileSet()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	declared := map[string]bool{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Recv == nil || fn.Name.Name != "EventType" {
				continue
			}
			if id, ok := fn.Recv.List[0].Type.(*ast.Ident); ok {
				declared[id.Name] = true
			}
		}
	}
	covered := map[string]bool{}
	for _, ev := range clientExamples() {
		covered[reflect.TypeOf(ev).Name()] = true
	}
	for _, ev := range serverExamples() {
		covered[reflect.TypeOf(ev).Name()] = true
	}
	if a, b := sortedKeys(declared), sortedKeys(covered); !slices.Equal(a, b) {
		t.Errorf("Go event types %v, examples %v", a, b)
	}
}

func TestErrorCodesMatchSchema(t *testing.T) {
	d := loadSchemaDoc(t)
	var goCodes []string
	for _, c := range AllErrorCodes() {
		goCodes = append(goCodes, string(c))
	}
	if !slices.Equal(d.Defs["ErrorCode"].Enum, goCodes) {
		t.Errorf("error codes: schema %v, Go %v", d.Defs["ErrorCode"].Enum, goCodes)
	}
}

// Until the frontend has its messages file, docs/protocol.md holds the user-facing text for each code.
func TestErrorCodesDocumented(t *testing.T) {
	b, err := os.ReadFile("../../../docs/protocol.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range AllErrorCodes() {
		if !bytes.Contains(b, []byte("| `"+string(c)+"` |")) {
			t.Errorf("error code %s has no row in docs/protocol.md", c)
		}
	}
}
