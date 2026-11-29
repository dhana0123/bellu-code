package codescan

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bellu/bellucode/services/bellud/internal/findings"
	"github.com/bellu/bellucode/services/bellud/internal/graph/schema"
	"github.com/bellu/bellucode/services/bellud/internal/redact"
)

const (
	// Source is the finding source name for Foxguard results.
	Source = "foxguard"
	// maxExcerptBytes caps one evidence excerpt (Requirement 5.8).
	maxExcerptBytes = 500
	// Bounds on the confined read of flagged lines.
	maxFlaggedLines = 200
	maxFlaggedBytes = 64 << 10
	maxLineBytes    = 64 << 10
	// InlineIgnoreReason is the IgnoreReason for inline-suppressed results.
	InlineIgnoreReason = "inline"
	// VerificationUnverified is the initial Verification_State.
	VerificationUnverified = "unverified"
)

// ErrSkipped marks a result that cannot become a finding (Requirement 5.16).
var ErrSkipped = errors.New("result skipped")

// MapOptions carries the per-job inputs of the mapper.
type MapOptions struct {
	AssetID  string    // Entity_ID of the repository
	RepoRoot string    // Repository_Target path; used only for confined reads
	Version  string    // Foxguard version, stored as SourceRevision
	Now      time.Time // FirstSeen and LastSeen
}

// MapOutput is the result of MapResults.
type MapOutput struct {
	Findings []findings.Finding
	Skipped  int // results that produced no finding
}

var (
	severityWords = map[string]bool{"critical": true, "high": true, "medium": true, "low": true, "info": true}
	cweTag        = regexp.MustCompile(`(?i)(?:^|/)cwe[-_:]?(\d+)\b`)
	spaceRun      = regexp.MustCompile(`\s+`)
)

// rawSeverity picks the severity input: the security-severity band, then the
// Foxguard severity word from the tags, then the SARIF level (Requirement 5.2).
func rawSeverity(r UsableResult) string {
	if r.SecuritySeverity != nil {
		switch v := *r.SecuritySeverity; {
		case v >= 9.0:
			return "critical"
		case v >= 7.0:
			return "high"
		case v >= 4.0:
			return "medium"
		case v > 0:
			return "low"
		default:
			return "info"
		}
	}
	for _, t := range r.Tags {
		if w := strings.ToLower(strings.TrimSpace(t)); severityWords[w] {
			return w
		}
	}
	return r.Level
}

func sevRank(s findings.Severity) int {
	switch s {
	case findings.SevCritical:
		return 4
	case findings.SevHigh:
		return 3
	case findings.SevMedium:
		return 2
	case findings.SevLow:
		return 1
	}
	return 0
}

// redactText never returns the input on failure.
func redactText(s string) string {
	out, err := redact.Text(strings.ToValidUTF8(s, ""))
	if err != nil {
		return redact.FailedPlaceholder
	}
	return out
}

// truncateUTF8 cuts s to at most n bytes without splitting a character.
func truncateUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// flaggedText returns the text of the flagged lines. It prefers the SARIF
// snippet. Otherwise it reads the lines from a regular file confined to
// repoRoot, with bounded size. It returns "" when no text is available.
func flaggedText(repoRoot, rel string, start, end int, snippet string) string {
	if strings.TrimSpace(snippet) != "" {
		return truncateUTF8(snippet, maxFlaggedBytes)
	}
	if repoRoot == "" {
		return ""
	}
	root, err := filepath.EvalSymlinks(repoRoot)
	if err != nil {
		return ""
	}
	full, err := filepath.EvalSymlinks(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	if r, err := filepath.Rel(root, full); err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return ""
	}
	fi, err := os.Stat(full)
	if err != nil || !fi.Mode().IsRegular() {
		return ""
	}
	f, err := os.Open(full)
	if err != nil {
		return ""
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 4096), maxLineBytes)
	var b strings.Builder
	n := 0
	for sc.Scan() {
		n++
		if n < start {
			continue
		}
		if n > end || n-start >= maxFlaggedLines || b.Len() >= maxFlaggedBytes {
			break
		}
		b.WriteString(sc.Text())
		b.WriteByte('\n')
	}
	return truncateUTF8(b.String(), maxFlaggedBytes)
}

// textHash hashes the whitespace-normalized, already redacted flagged text.
func textHash(redacted string) string {
	norm := strings.TrimSpace(spaceRun.ReplaceAllString(redacted, " "))
	sum := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(sum[:])
}

// MapToFinding converts one usable result into one finding. It returns an
// error wrapping ErrSkipped when the result has no rule id or no
// repository-relative path (Requirement 5.16).
func MapToFinding(opts MapOptions, r UsableResult) (findings.Finding, error) {
	f, _, err := mapOne(opts, r)
	return f, err
}

func mapOne(opts MapOptions, r UsableResult) (findings.Finding, string, error) {
	ruleID := strings.TrimSpace(r.RuleID)
	if ruleID == "" {
		return findings.Finding{}, "", fmt.Errorf("%w: rule id is missing", ErrSkipped)
	}
	rel, err := RelativePath(r.URI)
	if err != nil {
		return findings.Finding{}, "", fmt.Errorf("%w: %v", ErrSkipped, err)
	}

	sev, unmapped := findings.MapSeverity(Source, rawSeverity(r))

	text := redactText(flaggedText(opts.RepoRoot, rel, r.StartLine, r.EndLine, r.Snippet))
	if strings.TrimSpace(text) == "" {
		// No source text available: fall back to the message so distinct
		// results in one file do not all collapse into one finding.
		text = redactText(r.Message)
	}
	hash := textHash(text)
	disc := rel + "\x00" + strings.ToLower(ruleID) + "\x00" + hash
	id := findings.ID(ruleID, opts.AssetID, disc)

	name := strings.TrimSpace(r.RuleName)
	if name == "" {
		name = ruleID
	}
	cwes, tags := splitTags(r.Tags)
	details, err := json.Marshal(map[string]any{
		"rule_name":          redactText(name),
		"cwe":                redactAll(cwes),
		"tags":               redactAll(tags),
		"verification_state": VerificationUnverified,
		"end_line":           r.EndLine,
	})
	if err != nil {
		return findings.Finding{}, "", err
	}

	excerpt := truncateUTF8(text, maxExcerptBytes)
	f := findings.Finding{
		ID:               id,
		RuleID:           redactText(ruleID),
		Title:            redactText(name),
		Description:      redactText(r.Message),
		Category:         schema.OvCode,
		Type:             findings.TypeCodeVulnerability,
		Severity:         sev,
		UnmappedSeverity: unmapped,
		Status:           findings.StatusOpen,
		AssetID:          opts.AssetID,
		Evidence: []findings.EvidenceRef{{
			Kind: "file", Ref: redactText(rel), Line: r.StartLine, Excerpt: excerpt,
		}},
		FirstSeen: opts.Now, LastSeen: opts.Now,
		Source: Source, SourceRevision: opts.Version,
		Details: details,
	}
	if r.Suppressed {
		f.Status = findings.StatusIgnored
		f.IgnoreReason = InlineIgnoreReason
	}
	return f, id, nil
}

// splitTags separates CWE identifiers from the other tags, keeping order and
// dropping duplicates and the bare severity word.
func splitTags(in []string) (cwes, tags []string) {
	seenC, seenT := map[string]bool{}, map[string]bool{}
	for _, t := range in {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		if m := cweTag.FindStringSubmatch(t); m != nil {
			c := "CWE-" + m[1]
			if !seenC[c] {
				seenC[c] = true
				cwes = append(cwes, c)
			}
		}
		if !seenT[t] {
			seenT[t] = true
			tags = append(tags, t)
		}
	}
	return cwes, tags
}

func redactAll(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		out = append(out, redactText(s))
	}
	return out
}

// MapResults maps every result. Results that share an ID (rule, file and
// flagged-text hash) become one finding whose evidence lists each distinct
// range, up to findings.MaxEvidence. The output order follows the first
// appearance of each ID.
func MapResults(opts MapOptions, results []UsableResult) MapOutput {
	var out MapOutput
	idx := map[string]int{}
	allSuppressed := map[string]bool{}
	for _, r := range results {
		f, _, err := mapOne(opts, r)
		if err != nil {
			out.Skipped++
			continue
		}
		i, seen := idx[f.ID]
		if !seen {
			idx[f.ID] = len(out.Findings)
			allSuppressed[f.ID] = r.Suppressed
			out.Findings = append(out.Findings, f)
			continue
		}
		cur := &out.Findings[i]
		allSuppressed[f.ID] = allSuppressed[f.ID] && r.Suppressed
		mergeInto(cur, f)
	}
	for i := range out.Findings {
		f := &out.Findings[i]
		if !allSuppressed[f.ID] {
			f.Status, f.IgnoreReason = findings.StatusOpen, ""
		}
	}
	return out
}

func mergeInto(cur *findings.Finding, add findings.Finding) {
	for _, ev := range add.Evidence {
		if len(cur.Evidence) >= findings.MaxEvidence {
			break
		}
		dup := false
		for _, c := range cur.Evidence {
			if c.Ref == ev.Ref && c.Line == ev.Line {
				dup = true
				break
			}
		}
		if !dup {
			cur.Evidence = append(cur.Evidence, ev)
		}
	}
	if sevRank(add.Severity) > sevRank(cur.Severity) {
		cur.Severity, cur.UnmappedSeverity = add.Severity, add.UnmappedSeverity
	}
	var a, b map[string]any
	if json.Unmarshal(cur.Details, &a) == nil && json.Unmarshal(add.Details, &b) == nil {
		for _, k := range []string{"cwe", "tags"} {
			a[k] = unionStrings(a[k], b[k])
		}
		if raw, err := json.Marshal(a); err == nil {
			cur.Details = raw
		}
	}
}

func unionStrings(x, y any) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, v := range []any{x, y} {
		l, _ := v.([]any)
		for _, e := range l {
			if s, ok := e.(string); ok && !seen[s] {
				seen[s] = true
				out = append(out, s)
			}
		}
	}
	sort.Strings(out)
	return out
}
