package vulnsource

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/vulnsource/osv"
	"pgregory.net/rapid"
)

var p9ForbiddenKeys = []string{"cvss", "cvss_vector", "epss", "kev", "severity"}

func p9Str() *rapid.Generator[string] {
	return rapid.StringMatching(`[A-Za-z0-9._:/ -]{0,16}`)
}

// p9Record generates an OSV advisory JSON object that also carries severity data.
func p9Record() *rapid.Generator[map[string]any] {
	return rapid.Custom(func(t *rapid.T) map[string]any {
		eco := rapid.SampledFrom([]string{"npm", "PyPI", "Go", "crates.io", "Maven"}).Draw(t, "eco")
		name := rapid.StringMatching(`[a-z][a-z0-9_-]{0,10}`).Draw(t, "name")
		rec := map[string]any{
			"id":      rapid.StringMatching(`(GHSA|CVE|OSV)-[0-9a-z-]{4,12}`).Draw(t, "id"),
			"summary": p9Str().Draw(t, "summary"),
			"aliases": rapid.SliceOfN(rapid.StringMatching(`CVE-[0-9]{4}-[0-9]{4,6}`), 0, 4).Draw(t, "aliases"),
			"affected": []any{map[string]any{
				"package": map[string]any{"name": name, "ecosystem": eco},
				"ranges": []any{map[string]any{
					"type": "ECOSYSTEM",
					"events": []any{
						map[string]any{"introduced": "0"},
						map[string]any{"fixed": rapid.StringMatching(`[0-9]\.[0-9]\.[0-9]`).Draw(t, "fixed")},
					},
				}},
				"ecosystem_specific": map[string]any{
					"severity": p9Str().Draw(t, "eco_sev"),
					"cvss":     rapid.Float64Range(0, 10).Draw(t, "eco_cvss"),
				},
				"database_specific": map[string]any{"severity": "HIGH"},
			}},
		}
		if rapid.Bool().Draw(t, "hasSeverity") {
			rec["severity"] = []any{map[string]any{
				"type":  rapid.SampledFrom([]string{"CVSS_V3", "CVSS_V4"}).Draw(t, "sevType"),
				"score": "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H",
			}}
		}
		if rapid.Bool().Draw(t, "hasCVSS") {
			rec["cvss"] = rapid.Float64Range(0, 10).Draw(t, "cvss")
		}
		if rapid.Bool().Draw(t, "hasDBSpecific") {
			rec["database_specific"] = map[string]any{
				"severity": rapid.SampledFrom([]string{"LOW", "MODERATE", "HIGH", "CRITICAL"}).Draw(t, "dbsev"),
				"cvss":     map[string]any{"score": 9.8},
			}
		}
		if rapid.Bool().Draw(t, "hasEcoSpecific") {
			rec["ecosystem_specific"] = map[string]any{"severity": "critical", "epss": 0.9, "kev": true}
		}
		return rec
	})
}

func p9FindKeys(v any, path string, bad map[string]bool, hits *[]string) {
	switch x := v.(type) {
	case map[string]any:
		for k, c := range x {
			if bad[k] {
				*hits = append(*hits, path+"."+k)
			}
			p9FindKeys(c, path+"."+k, bad, hits)
		}
	case []any:
		for _, c := range x {
			p9FindKeys(c, path+"[]", bad, hits)
		}
	case []string:
		// strings carry no keys
	}
}

// Feature: onboarding-and-vuln-sources, Property 9: Basic findings carry no severity data
// **Validates: Requirements 12.5**
func TestProperty9BasicFindingsCarryNoSeverityData(t *testing.T) {
	bad := map[string]bool{}
	for _, k := range p9ForbiddenKeys {
		bad[k] = true
	}
	rapid.Check(t, func(rt *rapid.T) {
		raw, err := json.Marshal(p9Record().Draw(rt, "record"))
		if err != nil {
			rt.Fatal(err)
		}
		var v osv.Vuln
		if err := json.Unmarshal(raw, &v); err != nil {
			rt.Fatal(err)
		}
		pkg := Package{Ecosystem: "npm", Name: "x", Version: "1.0.0", Purl: "pkg:npm/x@1.0.0"}
		adv := Advisory{ID: v.ID, Aliases: v.Aliases, Summary: v.Summary, FixedVersions: v.FixedVersions("npm", "x")}
		f := NewFinding(pkg, adv, time.Unix(1700000000, 0), rapid.Bool().Draw(rt, "fromCache"))

		if f.Severity != SeverityInfo {
			rt.Fatalf("severity = %q", f.Severity)
		}
		d := f.Details()
		if d["risk"] != "unrated" || d["vuln_source"] != "basic" {
			rt.Fatalf("risk/vuln_source = %v/%v", d["risk"], d["vuln_source"])
		}
		var hits []string
		p9FindKeys(d, "", bad, &hits)
		if len(hits) > 0 {
			rt.Fatalf("severity keys present: %v", hits)
		}
		// Also scan the JSON-encoded form, which exercises typed nested values.
		enc, _ := json.Marshal(d)
		var generic any
		if err := json.Unmarshal(enc, &generic); err != nil {
			rt.Fatal(err)
		}
		p9FindKeys(generic, "", bad, &hits)
		if len(hits) > 0 {
			rt.Fatalf("severity keys present after encoding: %v", hits)
		}
	})
}
