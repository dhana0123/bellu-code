// Command echo is the Go half of the cross-language round-trip test
// (Property 6). It reads one JSON request per line on standard input and
// writes one JSON response per line on standard output.
//
// Request:  {"kind":"payload","schema":"SessionInfo","value":{...}}
//
//	{"kind":"event","schema":"Event","value":{"id":3,"type":"session.idle","data":{...}}}
//
// Response: {"ok":true,"typed":true,"value":{...}} or {"ok":false,"error":"..."}
//
// A payload is decoded into the Go type the server uses for that schema and
// encoded again, which is what the server does for a request or response body.
// An event is decoded into the Go payload type registered for its type and
// encoded again inside the same envelope the Event_Stream carries.
//
// The Go type of a schema is found through the committed document: the
// request and response schemas that each core Op names are paired with the
// Op's Go types. A schema with no Go type in the core table (the merged
// bellud schemas and nested components) is echoed as generic JSON and the
// response says "typed":false.
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"

	"github.com/dhana0123/bellu-code/api"
	"github.com/dhana0123/bellu-code/internal/core/httpapi"
)

type request struct {
	Kind   string          `json:"kind"`
	Schema string          `json:"schema"`
	Value  json.RawMessage `json:"value"`
}

type response struct {
	OK    bool            `json:"ok"`
	Typed bool            `json:"typed,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
	Error string          `json:"error,omitempty"`
}

type envelope struct {
	ID   *uint64         `json:"id,omitempty"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

func main() {
	types, err := schemaTypes()
	if err != nil {
		fmt.Fprintln(os.Stderr, "echo:", err)
		os.Exit(1)
	}
	payloads := httpapi.EventPayloads()
	in := bufio.NewReaderSize(os.Stdin, 1<<20)
	out := bufio.NewWriter(os.Stdout)
	defer out.Flush()
	for {
		line, err := in.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			writeResponse(out, handle(line, types, payloads))
			out.Flush()
		}
		if err != nil {
			return
		}
	}
}

func writeResponse(w *bufio.Writer, r response) {
	b, err := json.Marshal(r)
	if err != nil {
		b, _ = json.Marshal(response{Error: err.Error()})
	}
	w.Write(b)
	w.WriteByte('\n')
}

func handle(line []byte, types map[string]reflect.Type, payloads map[string]any) response {
	var req request
	if err := json.Unmarshal(line, &req); err != nil {
		return response{Error: "bad request line: " + err.Error()}
	}
	switch req.Kind {
	case "event":
		v, err := echoEvent(req.Value, payloads)
		return result(v, true, err)
	case "payload":
		if t, ok := types[req.Schema]; ok {
			v, err := roundTrip(req.Value, t)
			return result(v, true, err)
		}
		v, err := roundTripGeneric(req.Value)
		return result(v, false, err)
	}
	return response{Error: "unknown kind " + strconv.Quote(req.Kind)}
}

func result(v []byte, typed bool, err error) response {
	if err != nil {
		return response{Error: err.Error()}
	}
	return response{OK: true, Typed: typed, Value: v}
}

// roundTrip decodes raw into a fresh value of type t and encodes it again.
func roundTrip(raw []byte, t reflect.Type) ([]byte, error) {
	p := reflect.New(t)
	if err := json.Unmarshal(raw, p.Interface()); err != nil {
		return nil, fmt.Errorf("decode %s: %w", t, err)
	}
	return json.Marshal(p.Interface())
}

func roundTripGeneric(raw []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

func echoEvent(raw []byte, payloads map[string]any) ([]byte, error) {
	var e envelope
	if err := json.Unmarshal(raw, &e); err != nil {
		return nil, fmt.Errorf("decode event envelope: %w", err)
	}
	p, ok := payloads[e.Type]
	if !ok {
		return nil, fmt.Errorf("no payload type for event %q", e.Type)
	}
	data, err := roundTrip(e.Data, reflect.TypeOf(p))
	if err != nil {
		return nil, fmt.Errorf("event %q: %w", e.Type, err)
	}
	e.Data = data
	return json.Marshal(e)
}

// schemaTypes maps component names to the Go types of core Op requests and
// responses, using the committed document to name them.
func schemaTypes() (map[string]reflect.Type, error) {
	var doc struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
			RequestBody struct {
				Content map[string]struct {
					Schema struct {
						Ref string `json:"$ref"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
			Responses map[string]struct {
				Content map[string]struct {
					Schema struct {
						Ref string `json:"$ref"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"responses"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(api.OpenAPI, &doc); err != nil {
		return nil, fmt.Errorf("parse openapi.json: %w", err)
	}
	type goTypes struct {
		req  any
		resp map[int]any
	}
	ops := map[string]goTypes{}
	for _, op := range httpapi.Ops() {
		ops[op.ID] = goTypes{op.Request, op.Response}
	}
	out := map[string]reflect.Type{}
	name := func(ref string) string { return strings.TrimPrefix(ref, "#/components/schemas/") }
	for _, methods := range doc.Paths {
		for _, o := range methods {
			g, ok := ops[o.OperationID]
			if !ok {
				continue
			}
			if c, ok := o.RequestBody.Content["application/json"]; ok && c.Schema.Ref != "" && g.req != nil {
				out[name(c.Schema.Ref)] = deref(reflect.TypeOf(g.req))
			}
			for status, r := range o.Responses {
				s, err := strconv.Atoi(status)
				if err != nil || g.resp[s] == nil {
					continue
				}
				if c, ok := r.Content["application/json"]; ok && c.Schema.Ref != "" {
					out[name(c.Schema.Ref)] = deref(reflect.TypeOf(g.resp[s]))
				}
			}
		}
	}
	return out, nil
}

func deref(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t
}
