package belluscan

import (
	"encoding/json"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
	"github.com/bellu/bellucode/services/bellud/internal/graph/schema"
	"github.com/bellu/bellucode/services/bellud/internal/redact"
	"github.com/bellu/bellucode/services/bellud/internal/scanners"
)

// Scanner is the severity-table name of bellu-scan.
const Scanner = "bellu-scan"

const maxExcerptBytes = 500

// MapOptions are the per-job inputs of the mapper.
type MapOptions struct {
	AssetID         string // Entity_ID of the repository
	ToolVersion     string // stored as SourceRevision
	RulePackVersion string
	Now             time.Time
}

// findingType returns the existing bellud finding type of a Kind, or false
// for Kinds that produce no findings (sbom and ai_inventory go to the graph).
func findingType(k scanners.Kind) (findings.Type, bool) {
	switch k {
	case scanners.KindVulnerability:
		return findings.TypeVulnerability, true
	case scanners.KindMisconfiguration, scanners.KindPosture:
		return findings.TypeMisconfiguration, true
	case scanners.KindSecret:
		return findings.TypeSecret, true
	case scanners.KindDataClassification:
		return findings.TypeDataExposure, true
	case scanners.KindCode:
		return findings.TypeCodeVulnerability, true
	}
	return "", false
}

func category(k scanners.Kind, engines []string) schema.OverviewCategory {
	for _, e := range engines {
		if e == EngineAI {
			return schema.OvAI
		}
	}
	switch k {
	case scanners.KindVulnerability:
		return schema.OvVuln
	case scanners.KindSecret:
		return schema.OvSecrets
	case scanners.KindDataClassification:
		return schema.OvData
	}
	return schema.OvCode
}

func rtext(s string) string {
	out, err := redact.Text(strings.ToValidUTF8(s, ""))
	if err != nil {
		return redact.FailedPlaceholder
	}
	return out
}

func cut(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

func cutBytes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// MapFindings converts the findings of one slice into bellud findings.
// Kinds without a finding type (sbom, ai_inventory) return nil. The ID is
// findings.ID(rule, asset, stable_id), so it does not change when lines shift.
// Suppressed findings are kept as ignored with the suppression source as the
// IgnoreReason. A repeated ID keeps its first occurrence.
func MapFindings(s Slice, o MapOptions) []findings.Finding {
	typ, ok := findingType(s.Kind)
	if !ok {
		return nil
	}
	var out []findings.Finding
	seen := map[string]bool{}
	add := func(f Finding, sup *Suppression) {
		m := mapOne(s.Kind, typ, f, sup, o)
		if m.ID == "" || seen[m.ID] {
			return
		}
		seen[m.ID] = true
		out = append(out, m)
	}
	for _, f := range s.Findings {
		add(f, nil)
	}
	for i := range s.Suppressed {
		add(s.Suppressed[i].Finding, &s.Suppressed[i].Suppression)
	}
	return out
}

func mapOne(k scanners.Kind, typ findings.Type, f Finding, sup *Suppression, o MapOptions) findings.Finding {
	if strings.TrimSpace(f.RuleID) == "" {
		return findings.Finding{}
	}
	disc := f.StableID
	if disc == "" {
		disc = f.File + "\x00" + f.EvidenceFingerprint
	}
	sev, unmapped := findings.MapSeverity(Scanner, f.Severity)
	title := strings.TrimSpace(rtext(f.Title))
	if title == "" {
		title = f.RuleID
	}
	d := detailsMap(k, f)
	ev := []findings.EvidenceRef{{
		Kind: "file", Ref: rtext(f.File), Line: f.StartLine,
		Excerpt: cutBytes(rtext(f.Evidence), maxExcerptBytes),
	}}
	if k == scanners.KindVulnerability {
		if purl, _ := d["purl"].(string); purl != "" {
			iv, _ := d["installed_version"].(string)
			ev = append([]findings.EvidenceRef{{Kind: "package", Ref: purl, Excerpt: iv}}, ev...)
		}
	}
	out := findings.Finding{
		ID:               findings.ID(f.RuleID, o.AssetID, disc),
		RuleID:           rtext(f.RuleID),
		Title:            cut(title, findings.MaxTitle),
		Description:      cut(rtext(f.Description), findings.MaxDescription),
		Category:         category(k, f.Engines),
		Type:             typ,
		Severity:         sev,
		UnmappedSeverity: unmapped,
		Status:           findings.StatusOpen,
		AssetID:          o.AssetID,
		Evidence:         ev,
		FirstSeen:        o.Now, LastSeen: o.Now,
		// ResolveMissing keys on (asset, kind), as vulnmatch does.
		Source:          string(k),
		SourceRevision:  o.ToolVersion,
		RulePackVersion: o.RulePackVersion,
	}
	if sup != nil {
		out.Status = findings.StatusIgnored
		out.IgnoreReason = sup.Source
		d["suppression_reason"] = rtext(sup.Reason)
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return findings.Finding{}
	}
	out.Details = raw
	return out
}

// detailsMap builds the stored Details: common fields plus the Kind-specific
// object of the report, redacted. Secret details carry only the redacted
// value and the verification result, never anything else of the match.
func detailsMap(k scanners.Kind, f Finding) map[string]any {
	d := map[string]any{
		"rule_name":  rtext(f.Title),
		"path":       rtext(f.File),
		"start_line": f.StartLine,
		"end_line":   f.EndLine,
		"engines":    f.Engines,
		"tags":       redactAll(f.Tags),
		"stable_id":  f.StableID,
	}
	if f.Resolution != "" {
		d["remediation"] = rtext(f.Resolution)
	}
	var raw map[string]json.RawMessage
	if len(f.Details) > 0 {
		_ = json.Unmarshal(f.Details, &raw)
	}
	delete(raw, "type")
	for key, v := range raw {
		var val any
		if json.Unmarshal(v, &val) != nil {
			continue
		}
		if s, ok := val.(string); ok {
			val = rtext(s)
		}
		d[key] = val
	}
	switch k {
	case scanners.KindCode:
		d["verification_state"] = "unverified"
		if cwe, _ := d["cwe"].(string); cwe != "" {
			d["cwe"] = []string{cwe}
		}
	case scanners.KindMisconfiguration, scanners.KindPosture:
		if r, ok := d["resolution"].(string); ok && d["remediation"] == nil {
			d["remediation"] = r
		}
	}
	return d
}

func redactAll(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, rtext(s))
	}
	return out
}
