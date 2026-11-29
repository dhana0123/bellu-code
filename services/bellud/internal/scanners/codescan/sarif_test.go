package codescan

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

const sampleSARIF = `{
 "version":"2.1.0",
 "runs":[{
  "tool":{"driver":{"name":"foxguard","rules":[
    {"id":"js/sqli","properties":{"security-severity":"8.1","tags":["CWE-89"]}}]}},
  "results":[
   {"ruleId":"js/sqli","ruleIndex":0,"message":{"text":"bad"},"level":"error",
    "locations":[{"physicalLocation":{"artifactLocation":{"uri":"src/a.js"},"region":{"startLine":3,"endLine":4}}}]},
   {"message":{"text":"no rule"},"locations":[]},
   {"ruleId":"r","message":{"text":""}},
   {"ruleId":"r","message":{"text":"m"},"properties":{"security-severity":"11"},
    "locations":[{"physicalLocation":{"artifactLocation":{"uri":"a.js"},"region":{"startLine":1}}}]},
   {"ruleId":"r","message":{"text":"m"},
    "locations":[{"physicalLocation":{"artifactLocation":{"uri":"../etc/passwd"},"region":{"startLine":1}}}]},
   {"ruleId":"r","message":{"text":"m"},
    "locations":[{"physicalLocation":{"artifactLocation":{"uri":"https://x/a.js"},"region":{"startLine":1}}}]},
   {"ruleId":"r","message":{"text":"m"},
    "locations":[{"physicalLocation":{"artifactLocation":{"uri":"b.js"},"region":{"startLine":5,"endLine":2}}}]},
   {"ruleId":"r2","message":{"text":"ok"},
    "locations":[{"physicalLocation":{"artifactLocation":{"uri":"file://c/d.js"},"region":{"startLine":7}}}]}
  ]}]}`

func TestParseCollectsPerResultErrors(t *testing.T) {
	res, err := Parse(strings.NewReader(sampleSARIF))
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Results) != 2 || res.Skipped != 6 || len(res.Errors) != 6 {
		t.Fatalf("results=%d skipped=%d errors=%v", len(res.Results), res.Skipped, res.Errors)
	}
	wantFields := []string{"ruleId", "message", "security-severity", "uri", "uri", "location"}
	for i, e := range res.Errors {
		if e.Field != wantFields[i] || e.Run != 0 {
			t.Errorf("error %d = %+v, want field %s", i, e, wantFields[i])
		}
	}
	first := res.Results[0]
	if first.Level != "error" || first.SecuritySeverity == nil || *first.SecuritySeverity != 8.1 ||
		!reflect.DeepEqual(first.Tags, []string{"CWE-89"}) || first.EndLine != 4 {
		t.Errorf("unexpected first result %+v", first)
	}
	if last := res.Results[1]; last.Level != "warning" || last.EndLine != 7 || last.ResultIndex != 7 {
		t.Errorf("unexpected last result %+v", last)
	}
}

func TestParseRejectsDocument(t *testing.T) {
	cases := []struct {
		name, in string
		target   error
		contains string
	}{
		{"absent version", `{"runs":[]}`, ErrSARIFVersion, "absent"},
		{"wrong version", `{"version":"2.0.0","runs":[]}`, ErrSARIFVersion, "2.0.0"},
		{"no runs", `{"version":"2.1.0"}`, ErrMalformedSARIF, "runs"},
		{"bad json", `{"version":"2.1.0","runs":[`, ErrMalformedSARIF, ""},
	}
	for _, c := range cases {
		res, err := Parse(strings.NewReader(c.in))
		if !errors.Is(err, c.target) || !strings.Contains(err.Error(), c.contains) || len(res.Results) != 0 {
			t.Errorf("%s: res=%v err=%v", c.name, res, err)
		}
	}
}

func TestRoundTrip(t *testing.T) {
	first, err := Parse(strings.NewReader(sampleSARIF))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := WriteSARIF(&buf, first.Results); err != nil {
		t.Fatal(err)
	}
	second, err := Parse(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Errors) != 0 || len(second.Results) != len(first.Results) {
		t.Fatalf("second parse: %+v", second)
	}
	for i := range first.Results {
		a, b := first.Results[i], second.Results[i]
		a.ResultIndex, b.ResultIndex = 0, 0
		if !reflect.DeepEqual(a, b) {
			t.Errorf("result %d differs:\n%+v\n%+v", i, a, b)
		}
	}
}
