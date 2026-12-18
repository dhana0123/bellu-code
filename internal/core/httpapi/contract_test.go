package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/api"
	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/openapi"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Contract tests (Requirements 5.2, 5.5, 5.8, 5.11).

var paramRe = regexp.MustCompile(`\{[^}]*\}`)

var openAPIMethods = []string{"get", "put", "post", "delete", "patch", "head", "options", "trace"}

// pairsOf lists "METHOD /path" for every operation of an OpenAPI document.
func pairsOf(t *testing.T, raw []byte) map[string]bool {
	t.Helper()
	var doc struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for p, item := range doc.Paths {
		for _, m := range openAPIMethods {
			if _, ok := item[m]; ok {
				out[strings.ToUpper(m)+" "+p] = true
			}
		}
	}
	return out
}

// diff returns the sorted members of a that are not in b.
func diff(a, b map[string]bool) []string {
	var out []string
	for k := range a {
		if !b[k] {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// Requirement 5.8: every pair of the document has a handler and every pair the
// server registers is in the document. The server registers the core Op table
// and the bellud operations.
func TestContractRouteParity(t *testing.T) {
	doc := pairsOf(t, api.OpenAPI)

	// Core pairs as registered on a real mux.
	mux := http.NewServeMux()
	handlers := map[string]Handler{}
	for id := range NewCore(Deps{}).Handlers() {
		handlers[id] = func(http.ResponseWriter, *http.Request) error { return nil }
	}
	if err := Mount(mux, Ops(), handlers, nil); err != nil {
		t.Fatal(err)
	}
	server := map[string]bool{}
	for _, op := range Ops() {
		path := paramRe.ReplaceAllString(op.Path, "x")
		_, pattern := mux.Handler(httptest.NewRequest(op.Method, path, nil))
		if pattern != op.Pattern() {
			t.Errorf("core op %s: mux resolves %s %s to %q", op.ID, op.Method, path, pattern)
		}
		server[op.Method+" "+op.Path] = true
	}

	// Bellud route table: the copied operations.
	g, err := openapi.Merge(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for k := range pairsOf(t, g) {
		if server[k] {
			t.Errorf("%s is registered by both core and bellud", k)
		}
		server[k] = true
	}

	var problems []string
	for _, k := range diff(doc, server) {
		problems = append(problems, "in contract, no server handler: "+k)
	}
	for _, k := range diff(server, doc) {
		problems = append(problems, "served, not in contract: "+k)
	}
	if len(problems) > 0 {
		t.Fatalf("method-and-path mismatches:\n%s", strings.Join(problems, "\n"))
	}
}

// Requirement 5.5: the document the server returns is the committed file.
func TestContractServedDocumentEqualsCommitted(t *testing.T) {
	want, err := os.ReadFile("../../../api/openapi.json")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	MountOpenAPI(mux, nil)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, OpenAPIPath, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	if !bytes.Equal(w.Body.Bytes(), want) {
		t.Fatal("served document differs from api/openapi.json")
	}
}

// Requirement 5.2: api/reference-routes.txt is a subset of the contract.
// Parameter names are ignored because the rebuild renames some.
func TestReferenceRoutesSubsetOfContract(t *testing.T) {
	raw, err := os.ReadFile("../../../api/reference-routes.txt")
	if err != nil {
		t.Fatal(err)
	}
	norm := func(k string) string { return paramRe.ReplaceAllString(k, "{}") }
	contract := map[string]bool{}
	for k := range pairsOf(t, api.OpenAPI) {
		contract[norm(k)] = true
	}
	n := 0
	var missing []string
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		n++
		parts := strings.Fields(line)
		if len(parts) != 2 {
			t.Errorf("bad line %q, want \"METHOD /path\"", line)
			continue
		}
		if !contract[norm(line)] {
			missing = append(missing, line)
		}
	}
	if n == 0 {
		t.Fatal("reference-routes.txt lists no routes")
	}
	if len(missing) > 0 {
		t.Fatalf("reference routes missing from the contract:\n%s", strings.Join(missing, "\n"))
	}
}

// conformanceChecker validates a message against the contract's Event schemas.
func conformanceChecker(t *testing.T) event.Checker {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(api.OpenAPI))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("mem:///openapi.json", doc); err != nil {
		t.Fatal(err)
	}
	var d struct {
		Components struct {
			Schemas map[string]struct {
				Properties struct {
					Type struct {
						Const string `json:"const"`
					} `json:"type"`
				} `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(api.OpenAPI, &d); err != nil {
		t.Fatal(err)
	}
	byType := map[string]*jsonschema.Schema{}
	for name, s := range d.Components.Schemas {
		typ := s.Properties.Type.Const
		if !strings.HasPrefix(name, "Event") || typ == "" {
			continue
		}
		cs, err := c.Compile("mem:///openapi.json#/components/schemas/" + name)
		if err != nil {
			t.Fatalf("compile %s: %v", name, err)
		}
		byType[typ] = cs
	}
	return func(typ string, data json.RawMessage) []event.Violation {
		s := byType[typ]
		if s == nil {
			return []event.Violation{{Type: typ, Field: "type", Reason: "not an Event_Stream message of the contract"}}
		}
		v, err := jsonschema.UnmarshalJSON(strings.NewReader(fmt.Sprintf(`{"type":%q,"data":%s}`, typ, data)))
		if err != nil {
			return []event.Violation{{Type: typ, Field: "data", Reason: "invalid_json"}}
		}
		err = s.Validate(v)
		if err == nil {
			return nil
		}
		var out []event.Violation
		for _, f := range failures(err) {
			out = append(out, event.Violation{Type: typ, Field: f.Path, Reason: f.Reason})
		}
		return out
	}
}

// Requirement 5.11: a message whose type or payload does not match the
// contract is recorded, naming the type and the field.
func TestEventConformance(t *testing.T) {
	disable := event.EnableConformance(conformanceChecker(t))
	defer disable()
	bus := event.New()

	// The contract's own payload types, as the server publishes them.
	for _, typ := range event.AllTypes {
		if _, err := bus.PublishJSON(typ, EventPayloads()[typ]); err != nil {
			t.Fatal(err)
		}
	}
	if vs := event.Violations(); len(vs) > 0 {
		t.Fatalf("contract payload types violate their own schemas: %v", vs)
	}

	// A wrong payload and an unknown type are reported with type and field.
	bus.Publish(event.TypeSessionIdle, json.RawMessage(`{"session_id":"s","turn_id":7}`))
	bus.Publish("session.bogus", json.RawMessage(`{}`))
	got := map[string]bool{}
	for _, v := range event.Violations() {
		got[v.Type+"|"+v.Field] = true
	}
	for _, want := range []string{"session.idle|data.turn_id", "session.idle|data.outcome", "session.bogus|type"} {
		if !got[want] {
			t.Errorf("missing violation %s; got %v", want, event.Violations())
		}
	}
}

// Requirement 22.5: the events of a real turn, step and delta events
// included, match the contract.
func TestTurnEventsConform(t *testing.T) {
	disable := event.EnableConformance(conformanceChecker(t))
	defer disable()
	e := newEnv(t)
	sub := e.bus.Subscribe()
	defer sub.Close()
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	if rec := e.do("POST", "/api/session/"+s.ID+"/prompt", `{"text":"hi","model":{"provider_id":"fake","model_id":"m"}}`); rec.Code != 202 {
		t.Fatalf("prompt: %d %s", rec.Code, rec.Body)
	}
	waitIdle(t, e, s.ID)
	seen := map[string]bool{}
	for done := false; !done; {
		select {
		case ev := <-sub.C:
			seen[ev.Type] = true
		default:
			done = true
		}
	}
	for _, typ := range []string{event.TypeStepStarted, event.TypeStepEnded, event.TypeTextDelta, event.TypeSessionIdle} {
		if !seen[typ] {
			t.Errorf("no %s published; saw %v", typ, seen)
		}
	}
	if vs := event.Violations(); len(vs) > 0 {
		t.Fatalf("violations: %v", vs)
	}
}
