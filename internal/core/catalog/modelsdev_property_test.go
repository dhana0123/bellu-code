package catalog

import (
	"encoding/json"
	"fmt"
	"reflect"
	"testing"

	"pgregory.net/rapid"
)

// ---- generated models.dev payloads ----

type propOpt struct {
	Type      string
	HasValues bool      // "values" present and not null
	Values    []*string // nil entries are JSON null
	Min, Max  *int
}

type propModel struct {
	ID, Name, Family, Status, ReleaseDate string
	Reasoning                             bool
	Opts                                  []propOpt
	Interleaved                           string // "", "bool", "str:<s>", "field:<s>", "emptyobj"
	OvNPM, OvAPI, OvShape                 string
	Context, Output                       int
	Input, Out                            []string
}

type propProvider struct {
	ID, Name, NPM, API string
	Env                []string
	Models             []propModel
}

var propEffortPool = []string{"low", "medium", "high", "xhigh", "null", "default"}

func genOpt(t *rapid.T) propOpt {
	o := propOpt{Type: rapid.SampledFrom([]string{"toggle", "effort", "budget_tokens", "unknown"}).Draw(t, "otype")}
	switch o.Type {
	case "effort":
		o.HasValues = rapid.Bool().Draw(t, "hasValues")
		if o.HasValues {
			n := rapid.IntRange(0, 5).Draw(t, "nvals")
			for i := 0; i < n; i++ {
				if rapid.Bool().Draw(t, "isNull") {
					o.Values = append(o.Values, nil)
				} else {
					s := rapid.SampledFrom(propEffortPool).Draw(t, "val")
					o.Values = append(o.Values, &s)
				}
			}
		}
	case "budget_tokens":
		if rapid.Bool().Draw(t, "hasMin") {
			v := rapid.IntRange(0, 5000).Draw(t, "min")
			o.Min = &v
		}
		if rapid.Bool().Draw(t, "hasMax") {
			v := rapid.IntRange(0, 64000).Draw(t, "max")
			o.Max = &v
		}
	}
	return o
}

func genPropModel(t *rapid.T, id string) propModel {
	m := propModel{
		ID:          id,
		Name:        rapid.StringMatching(`[A-Za-z0-9 ]{1,8}`).Draw(t, "name"),
		Family:      rapid.SampledFrom([]string{"", "claude", "gpt", "gemini-x"}).Draw(t, "family"),
		Status:      rapid.SampledFrom([]string{"", "alpha", "beta", "deprecated"}).Draw(t, "status"),
		ReleaseDate: rapid.SampledFrom([]string{"", "2025-01-02", "2024-11-30"}).Draw(t, "date"),
		Reasoning:   rapid.Bool().Draw(t, "reasoning"),
		Opts:        rapid.SliceOfN(rapid.Custom(genOpt), 0, 5).Draw(t, "opts"),
		Interleaved: rapid.SampledFrom([]string{"", "bool", "str:reasoning_text", "field:reasoning_content", "emptyobj"}).Draw(t, "interleaved"),
		OvNPM:       rapid.SampledFrom([]string{"", "@ai-sdk/openai", "@ai-sdk/anthropic"}).Draw(t, "ovnpm"),
		OvAPI:       rapid.SampledFrom([]string{"", "https://o.test/v1"}).Draw(t, "ovapi"),
		OvShape:     rapid.SampledFrom([]string{"", "responses", "completions"}).Draw(t, "ovshape"),
		Context:     rapid.IntRange(1, 2_000_000).Draw(t, "ctx"),
		Output:      rapid.IntRange(1, 200_000).Draw(t, "out"),
		Input:       rapid.SampledFrom([][]string{nil, {"text"}, {"text", "image"}}).Draw(t, "in"),
		Out:         rapid.SampledFrom([][]string{nil, {"text"}, {"text", "image"}}).Draw(t, "outmod"),
	}
	if rapid.IntRange(0, 9).Draw(t, "nonchat") == 0 { // some non-chat models
		switch rapid.IntRange(0, 2).Draw(t, "kind") {
		case 0:
			m.Context = 0
		case 1:
			m.Output = 0
		default:
			m.Out = []string{"image"}
		}
	}
	return m
}

func genPayload(t *rapid.T) []propProvider {
	np := rapid.IntRange(1, 3).Draw(t, "providers")
	var out []propProvider
	for i := 0; i < np; i++ {
		p := propProvider{
			ID:   fmt.Sprintf("p%d", i),
			Name: rapid.StringMatching(`[A-Za-z]{1,6}`).Draw(t, "pname"),
			NPM:  rapid.SampledFrom([]string{"", "@ai-sdk/openai-compatible", "@ai-sdk/google"}).Draw(t, "npm"),
			API:  rapid.SampledFrom([]string{"", "https://p.test/v1"}).Draw(t, "api"),
			Env:  rapid.SampledFrom([][]string{nil, {"A_KEY"}, {"A_KEY", "B_KEY"}}).Draw(t, "env"),
		}
		nm := rapid.IntRange(1, 6).Draw(t, "models")
		for j := 0; j < nm; j++ {
			p.Models = append(p.Models, genPropModel(t, fmt.Sprintf("m%d", j)))
		}
		out = append(out, p)
	}
	return out
}

func (m propModel) json() map[string]any {
	j := map[string]any{"limit": map[string]any{"context": m.Context, "output": m.Output}}
	set := func(k, v string) {
		if v != "" {
			j[k] = v
		}
	}
	set("name", m.Name)
	set("family", m.Family)
	set("status", m.Status)
	set("release_date", m.ReleaseDate)
	if m.Reasoning {
		j["reasoning"] = true
	}
	if len(m.Opts) > 0 {
		var opts []any
		for _, o := range m.Opts {
			oj := map[string]any{"type": o.Type}
			if o.Type == "effort" {
				if o.HasValues {
					vals := make([]any, 0, len(o.Values))
					for _, v := range o.Values {
						if v == nil {
							vals = append(vals, nil)
						} else {
							vals = append(vals, *v)
						}
					}
					oj["values"] = vals
				} else {
					oj["values"] = nil
				}
			}
			if o.Min != nil {
				oj["min"] = *o.Min
			}
			if o.Max != nil {
				oj["max"] = *o.Max
			}
			opts = append(opts, oj)
		}
		j["reasoning_options"] = opts
	}
	switch {
	case m.Interleaved == "bool":
		j["interleaved"] = true
	case m.Interleaved == "emptyobj":
		j["interleaved"] = map[string]any{}
	case len(m.Interleaved) > 4 && m.Interleaved[:4] == "str:":
		j["interleaved"] = m.Interleaved[4:]
	case len(m.Interleaved) > 6 && m.Interleaved[:6] == "field:":
		j["interleaved"] = map[string]any{"field": m.Interleaved[6:]}
	}
	if m.OvNPM != "" || m.OvAPI != "" || m.OvShape != "" {
		ov := map[string]any{}
		if m.OvNPM != "" {
			ov["npm"] = m.OvNPM
		}
		if m.OvAPI != "" {
			ov["api"] = m.OvAPI
		}
		if m.OvShape != "" {
			ov["shape"] = m.OvShape
		}
		j["provider"] = ov
	}
	if m.Input != nil || m.Out != nil {
		mod := map[string]any{}
		if m.Input != nil {
			mod["input"] = m.Input
		}
		if m.Out != nil {
			mod["output"] = m.Out
		}
		j["modalities"] = mod
	}
	return j
}

func encodePayload(t interface{ Fatal(...any) }, ps []propProvider) []byte {
	top := map[string]any{}
	for _, p := range ps {
		pj := map[string]any{}
		if p.Name != "" {
			pj["name"] = p.Name
		}
		if p.NPM != "" {
			pj["npm"] = p.NPM
		}
		if p.API != "" {
			pj["api"] = p.API
		}
		if p.Env != nil {
			pj["env"] = p.Env
		}
		models := map[string]any{}
		for _, m := range p.Models {
			models[m.ID] = m.json()
		}
		pj["models"] = models
		top[p.ID] = pj
	}
	data, err := json.Marshal(top)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// ---- expected values, computed independently of the parser ----

// expectedSupports mirrors reasoning() of models.dev v1.ts.
func expectedSupports(m propModel) []Support {
	if !m.Reasoning {
		return nil
	}
	var out []Support
	seen := map[string]bool{}
	for _, o := range m.Opts {
		if seen[o.Type] || o.Type == "unknown" {
			continue
		}
		seen[o.Type] = true
		s := Support{Type: o.Type}
		switch o.Type {
		case "effort":
			s.HasValues = o.HasValues
			for _, v := range o.Values {
				if v != nil && *v != "null" && *v != "default" {
					s.Values = append(s.Values, *v)
				}
			}
		case "budget_tokens":
			s.Min, s.Max = o.Min, o.Max
		}
		out = append(out, s)
	}
	return out
}

func expectedField(m propModel) string {
	switch {
	case len(m.Interleaved) > 4 && m.Interleaved[:4] == "str:":
		return m.Interleaved[4:]
	case len(m.Interleaved) > 6 && m.Interleaved[:6] == "field:":
		return m.Interleaved[6:]
	}
	return ""
}

func isChat(m propModel) bool {
	if m.Context <= 0 || m.Output <= 0 {
		return false
	}
	if len(m.Out) == 0 {
		return true
	}
	for _, o := range m.Out {
		if o == "text" {
			return true
		}
	}
	return false
}

func expectedModel(p propProvider, m propModel) Model {
	r := RouteFields{NPM: p.NPM, API: p.API, Shape: m.OvShape}
	if m.OvNPM != "" {
		r.NPM = m.OvNPM
	}
	if m.OvAPI != "" {
		r.API = m.OvAPI
	}
	name := m.Name
	if name == "" {
		name = m.ID
	}
	att := false
	for _, in := range m.Input {
		if in != "text" {
			att = true
		}
	}
	return Model{
		ProviderID: p.ID, ID: m.ID, Name: name,
		Limit:        Limit{Context: m.Context, Output: m.Output},
		Capabilities: Capabilities{Reasoning: m.Reasoning, Attachment: att, Input: m.Input, Output: m.Out},
		ReleaseDate:  m.ReleaseDate, Family: m.Family, Status: m.Status,
		Route: r, Supports: expectedSupports(m), ReasoningField: expectedField(m),
	}
}

// expected returns the models Parse must yield, keyed by provider and model id.
func expected(ps []propProvider) map[string]map[string]Model {
	out := map[string]map[string]Model{}
	for _, p := range ps {
		for _, m := range p.Models {
			if m.Status == "deprecated" || !isChat(m) {
				continue
			}
			if out[p.ID] == nil {
				out[p.ID] = map[string]Model{}
			}
			out[p.ID][m.ID] = expectedModel(p, m)
		}
	}
	return out
}

func countModels(e map[string]map[string]Model) int {
	n := 0
	for _, ms := range e {
		n += len(ms)
	}
	return n
}

// checkParse parses the payload and compares it with the expectation. It
// returns the snapshot, or nil when no valid model exists (Parse must fail).
func checkParse(t *rapid.T, ps []propProvider) Snapshot {
	want := expected(ps)
	snap, err := Parse(encodePayload(t, ps))
	if countModels(want) == 0 {
		if err == nil {
			t.Fatalf("Parse succeeded with no valid model: %+v", snap)
		}
		return nil
	}
	if err != nil {
		t.Fatalf("Parse failed with %d valid models: %v", countModels(want), err)
	}
	got := map[string]map[string]Model{}
	for pid, sp := range snap {
		got[pid] = sp.Models
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("parsed models differ:\n got %+v\nwant %+v", got, want)
	}
	return snap
}

// Feature: adaptive-model-layer, Property 1: Catalog parsing keeps routing and reasoning metadata
// **Validates: Requirements 1.1, 1.2, 1.3, 1.4**
func TestPropertyCatalogParsingKeepsMetadata(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ps := genPayload(t)
		snap := checkParse(t, ps)
		if snap == nil {
			return
		}
		for _, p := range ps {
			sp, ok := snap[p.ID]
			if !ok {
				continue
			}
			if sp.NPM != p.NPM || sp.API != p.API || !reflect.DeepEqual(sp.Env, p.Env) {
				t.Fatalf("provider %s fields: %+v", p.ID, sp)
			}
		}
	})
}

// Feature: adaptive-model-layer, Property 2: Deprecated models are excluded, alpha and beta models are kept
// **Validates: Requirements 1.5, 1.6**
func TestPropertyDeprecatedExcludedAlphaBetaKept(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		ps := genPayload(t)
		snap := checkParse(t, ps)
		if snap == nil {
			return
		}
		for _, p := range ps {
			for _, m := range p.Models {
				_, present := snap[p.ID].Models[m.ID]
				switch {
				case m.Status == "deprecated" && present:
					t.Fatalf("deprecated model %s/%s kept", p.ID, m.ID)
				case (m.Status == "alpha" || m.Status == "beta") && isChat(m) && !present:
					t.Fatalf("%s model %s/%s dropped", m.Status, p.ID, m.ID)
				}
			}
		}
	})
}

// Feature: adaptive-model-layer, Property 3: Parsing tolerates missing fields and both layouts agree
// **Validates: Requirements 1.7, 1.8**
func TestPropertyParsingToleratesMissingFields(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		full := genPayload(t)
		base, err := Parse(encodePayload(t, full))
		dropped := make([]propProvider, len(full))
		untouched := map[string]bool{}
		for i, p := range full {
			p.Models = append([]propModel(nil), p.Models...)
			if rapid.Bool().Draw(t, "dropProvNPM") {
				p.NPM = ""
			}
			if rapid.Bool().Draw(t, "dropProvAPI") {
				p.API = ""
			}
			if rapid.Bool().Draw(t, "dropEnv") {
				p.Env = nil
			}
			routeKept := p.NPM == full[i].NPM && p.API == full[i].API
			for j := range p.Models {
				m := &p.Models[j]
				before := fmt.Sprintf("%+v", *m)
				for _, drop := range []struct {
					name string
					do   func()
				}{
					{"family", func() { m.Family = "" }},
					{"status", func() { m.Status = "" }},
					{"name", func() { m.Name = "" }},
					{"date", func() { m.ReleaseDate = "" }},
					{"opts", func() { m.Opts = nil }},
					{"interleaved", func() { m.Interleaved = "" }},
					{"override", func() { m.OvNPM, m.OvAPI, m.OvShape = "", "", "" }},
					{"modalities", func() { m.Input, m.Out = nil, nil }},
				} {
					if rapid.IntRange(0, 3).Draw(t, "drop_"+drop.name) == 0 {
						drop.do()
					}
				}
				if fmt.Sprintf("%+v", *m) == before && routeKept {
					untouched[p.ID+"/"+m.ID] = true
				}
			}
			dropped[i] = p
		}
		want := expected(dropped)
		snap, perr := Parse(encodePayload(t, dropped))
		if countModels(want) == 0 {
			if perr == nil {
				t.Fatal("Parse succeeded with no valid model")
			}
			return
		}
		if perr != nil {
			t.Fatalf("Parse failed with valid models left: %v", perr)
		}
		got := map[string]map[string]Model{}
		for pid, sp := range snap {
			got[pid] = sp.Models
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("differs:\n got %+v\nwant %+v", got, want)
		}
		// Dropped fields are zero; models that lost nothing equal their full parse.
		for _, p := range dropped {
			for _, m := range p.Models {
				g, ok := snap[p.ID].Models[m.ID]
				if !ok {
					continue
				}
				if m.Family == "" && g.Family != "" || m.Status == "" && g.Status != "" ||
					m.ReleaseDate == "" && g.ReleaseDate != "" || m.Opts == nil && g.Supports != nil ||
					expectedField(m) == "" && g.ReasoningField != "" {
					t.Fatalf("absent field not zero: %+v", g)
				}
				if untouched[p.ID+"/"+m.ID] && err == nil {
					if b, ok := base[p.ID].Models[m.ID]; ok && !reflect.DeepEqual(b, g) {
						t.Fatalf("untouched model changed:\n got %+v\nbase %+v", g, b)
					}
				}
			}
		}
	})
}

func genStrings(t *rapid.T, label string) []string {
	if rapid.Bool().Draw(t, label+"nil") {
		return nil
	}
	return rapid.SliceOfN(rapid.SampledFrom([]string{"text", "image", "pdf", "audio"}), 1, 3).Draw(t, label)
}

func genRoundTripModel(t *rapid.T) Model {
	small := rapid.IntRange(0, 100000)
	m := Model{
		ProviderID: "p", ID: "m",
		Name:  rapid.StringMatching(`[A-Za-z0-9 ]{1,10}`).Draw(t, "name"),
		Limit: Limit{Context: small.Draw(t, "ctx"), Input: small.Draw(t, "inp"), Output: small.Draw(t, "out")},
		Cost: Cost{
			Input: rapid.Float64Range(0, 1e4).Draw(t, "ci"), Output: rapid.Float64Range(0, 1e4).Draw(t, "co"),
			CacheRead: rapid.Float64Range(0, 1e4).Draw(t, "cr"), CacheWrite: rapid.Float64Range(0, 1e4).Draw(t, "cw"),
		},
		Capabilities: Capabilities{
			Tools: rapid.Bool().Draw(t, "tools"), Reasoning: rapid.Bool().Draw(t, "reasoning"),
			Temperature: rapid.Bool().Draw(t, "temp"),
			Input:       genStrings(t, "in"), Output: genStrings(t, "outm"),
		},
		ReleaseDate:    rapid.SampledFrom([]string{"", "2025-01-02"}).Draw(t, "date"),
		Family:         rapid.SampledFrom([]string{"", "fam"}).Draw(t, "family"),
		Status:         rapid.SampledFrom([]string{"", "alpha", "beta", "deprecated"}).Draw(t, "status"),
		Route:          RouteFields{NPM: rapid.SampledFrom([]string{"", "@ai-sdk/x"}).Draw(t, "rn"), API: rapid.SampledFrom([]string{"", "https://x"}).Draw(t, "ra"), Shape: rapid.SampledFrom([]string{"", "responses", "completions"}).Draw(t, "rs")},
		ReasoningField: rapid.SampledFrom([]string{"", "reasoning_content"}).Draw(t, "rf"),
		MaxTokensField: rapid.SampledFrom([]string{"", "max_tokens", "max_completion_tokens"}).Draw(t, "mtf"),
	}
	// Attachment is inferred from non-text input, so it is true whenever such input exists.
	m.Capabilities.Attachment = rapid.Bool().Draw(t, "att") || hasAttachmentInput(m.Capabilities.Input)
	genInt := func(label string) *int {
		if rapid.Bool().Draw(t, label+"has") {
			return nil
		}
		v := rapid.IntRange(0, 100000).Draw(t, label)
		return &v
	}
	for i, n := 0, rapid.IntRange(0, 3).Draw(t, "nsup"); i < n; i++ {
		s := Support{
			Type:      rapid.SampledFrom([]string{"effort", "toggle", "budget_tokens"}).Draw(t, "stype"),
			HasValues: rapid.Bool().Draw(t, "hv"),
			Min:       genInt("min"), Max: genInt("max"),
		}
		if rapid.Bool().Draw(t, "hasVals") {
			s.Values = rapid.SliceOfN(rapid.SampledFrom(propEffortPool[:4]), 1, 4).Draw(t, "vals")
		}
		m.Supports = append(m.Supports, s)
	}
	return m
}

// Feature: adaptive-model-layer, Property 3: Parsing tolerates missing fields and both layouts agree
// **Validates: Requirements 1.7, 1.8**
func TestPropertyBundledLayoutRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		m := genRoundTripModel(t)
		data, err := json.Marshal(map[string]any{"providers": map[string]any{"p": map[string]any{
			"name": "P", "models": map[string]any{"m": m},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		snap, err := Parse(data)
		if err != nil {
			t.Fatal(err)
		}
		if got := snap["p"].Models["m"]; !reflect.DeepEqual(got, m) {
			t.Fatalf("round trip differs:\n got %+v\nwant %+v", got, m)
		}
	})
}
