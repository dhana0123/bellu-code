package codescan

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// SARIFVersion is the only SARIF version the parser accepts.
const SARIFVersion = "2.1.0"

// maxTags is the most rule tags kept per result.
const maxTags = 100

// Whole-document failures. Callers test with errors.Is.
var (
	// ErrMalformedSARIF marks input that is not well-formed JSON or lacks a
	// `runs` array (Requirement 4.3).
	ErrMalformedSARIF = errors.New("malformed SARIF input")
	// ErrSARIFVersion marks a missing or unsupported version (Requirement 4.2).
	ErrSARIFVersion = errors.New("unsupported SARIF version")
)

// UsableResult is one SARIF result that passed validation.
type UsableResult struct {
	RunIndex    int
	ResultIndex int
	RuleID      string
	Message     string
	Level       string // error, warning, note, none; "warning" when absent
	// URI is the artifact URI exactly as reported. It is never dereferenced.
	// Use RelativePath for the confined repository-relative form.
	URI       string
	StartLine int
	EndLine   int
	// SecuritySeverity is the rule `security-severity` (0.0 to 10.0), nil when absent.
	SecuritySeverity *float64
	Tags             []string
	// The fields below are read for the mapper and are not written back by
	// WriteSARIF.
	RuleName   string // rule `name`, empty when absent
	Snippet    string // region snippet text, empty when absent
	Suppressed bool   // an in-source suppression applies to this result
}

// ResultError describes one result dropped during parsing.
type ResultError struct {
	Run    int
	Result int
	Field  string // ruleId, message, security-severity, location, uri, result
	Reason string
}

func (e ResultError) Error() string {
	return fmt.Sprintf("run %d result %d: %s: %s", e.Run, e.Result, e.Field, e.Reason)
}

// ParseResult is the outcome of Parse. Skipped always equals len(Errors).
type ParseResult struct {
	Results []UsableResult
	Skipped int
	Errors  []ResultError
}

// rawResult holds the parts of one result needed after the run's rules are known.
type rawResult struct {
	index     int
	ruleID    string
	ruleIndex int
	message   string
	level     string
	uri       string
	hasLoc    bool
	start     int
	end       int
	sev       json.RawMessage
	tags      []string
	snippet   string
	suppr     bool
	bad       string // non-empty when the result object had a wrong-typed field
}

type sarifProps struct {
	SecuritySeverity json.RawMessage `json:"security-severity"`
	Tags             []string        `json:"tags"`
}

type sarifRule struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Properties sarifProps `json:"properties"`
}

type sarifResultIn struct {
	RuleID    string `json:"ruleId"`
	RuleIndex *int   `json:"ruleIndex"`
	Rule      *struct {
		ID    string `json:"id"`
		Index *int   `json:"index"`
	} `json:"rule"`
	Message struct {
		Text string `json:"text"`
	} `json:"message"`
	Level     string `json:"level"`
	Locations []struct {
		PhysicalLocation *struct {
			ArtifactLocation *struct {
				URI string `json:"uri"`
			} `json:"artifactLocation"`
			Region *struct {
				StartLine int  `json:"startLine"`
				EndLine   *int `json:"endLine"`
				Snippet   *struct {
					Text string `json:"text"`
				} `json:"snippet"`
			} `json:"region"`
		} `json:"physicalLocation"`
	} `json:"locations"`
	Suppressions []struct {
		Kind   string `json:"kind"`
		Status string `json:"status"`
	} `json:"suppressions"`
	Properties sarifProps `json:"properties"`
}

// Parse reads a SARIF 2.1.0 document from r. The input is walked with
// json.Decoder tokens and each result is decoded on its own, so memory use
// does not grow with a second copy of the document.
//
// Whole-document failures return an error wrapping ErrMalformedSARIF or
// ErrSARIFVersion together with an empty ParseResult. Per-result failures are
// collected in ParseResult.Errors and the remaining results are still parsed.
func Parse(r io.Reader) (ParseResult, error) {
	dec := json.NewDecoder(r)
	var (
		out        ParseResult
		version    string
		haveVer    bool
		versionBad bool
		haveRuns   bool
	)
	err := readObject(dec, func(key string) error {
		switch key {
		case "version":
			tok, err := dec.Token()
			if err != nil {
				return err
			}
			if s, ok := tok.(string); ok {
				version, haveVer = s, true
			} else {
				versionBad = true
				version = fmt.Sprint(tok)
				if d, ok := tok.(json.Delim); ok {
					version = string(d)
					return skipRest(dec, d)
				}
			}
			return nil
		case "runs":
			tok, err := dec.Token()
			if err != nil {
				return err
			}
			if d, ok := tok.(json.Delim); !ok || d != '[' {
				if ok {
					return skipRest(dec, d)
				}
				return nil
			}
			haveRuns = true
			for run := 0; dec.More(); run++ {
				if err := parseRun(dec, run, &out); err != nil {
					return err
				}
			}
			_, err = dec.Token() // closing ']'
			return err
		default:
			return skipValue(dec)
		}
	})
	if err != nil {
		return ParseResult{}, fmt.Errorf("%w: %v", ErrMalformedSARIF, err)
	}
	switch {
	case !haveVer && !versionBad:
		return ParseResult{}, fmt.Errorf("%w: version is absent", ErrSARIFVersion)
	case versionBad || version != SARIFVersion:
		return ParseResult{}, fmt.Errorf("%w: found %q, want %q", ErrSARIFVersion, version, SARIFVersion)
	case !haveRuns:
		return ParseResult{}, fmt.Errorf("%w: missing runs array", ErrMalformedSARIF)
	}
	out.Skipped = len(out.Errors)
	return out, nil
}

func parseRun(dec *json.Decoder, run int, out *ParseResult) error {
	var (
		rules []sarifRule
		raws  []rawResult
	)
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		if ok {
			return skipRest(dec, d)
		}
		return nil // a scalar run has no results
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := kt.(string)
		switch key {
		case "tool":
			var t struct {
				Driver struct {
					Rules []sarifRule `json:"rules"`
				} `json:"driver"`
			}
			if err := dec.Decode(&t); err != nil {
				if isTypeErr(err) {
					continue
				}
				return err
			}
			rules = t.Driver.Rules
		case "results":
			tok, err := dec.Token()
			if err != nil {
				return err
			}
			d, ok := tok.(json.Delim)
			if !ok {
				continue // null or scalar: no results
			}
			if d != '[' {
				if err := skipRest(dec, d); err != nil {
					return err
				}
				continue
			}
			for i := 0; dec.More(); i++ {
				var in sarifResultIn
				if err := dec.Decode(&in); err != nil {
					if isTypeErr(err) {
						raws = append(raws, rawResult{index: i, bad: err.Error()})
						continue
					}
					return err
				}
				raws = append(raws, toRaw(i, &in))
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
		default:
			if err := skipValue(dec); err != nil {
				return err
			}
		}
	}
	if _, err := dec.Token(); err != nil { // closing '}'
		return err
	}
	for i := range raws {
		finalize(run, &raws[i], rules, out)
	}
	return nil
}

func toRaw(i int, in *sarifResultIn) rawResult {
	rr := rawResult{
		index:     i,
		ruleID:    in.RuleID,
		ruleIndex: -1,
		message:   in.Message.Text,
		level:     strings.ToLower(strings.TrimSpace(in.Level)),
		sev:       in.Properties.SecuritySeverity,
		tags:      in.Properties.Tags,
	}
	if in.RuleIndex != nil {
		rr.ruleIndex = *in.RuleIndex
	}
	if in.Rule != nil {
		if rr.ruleID == "" {
			rr.ruleID = in.Rule.ID
		}
		if rr.ruleIndex < 0 && in.Rule.Index != nil {
			rr.ruleIndex = *in.Rule.Index
		}
	}
	for _, sp := range in.Suppressions {
		st := strings.ToLower(strings.TrimSpace(sp.Status))
		if strings.EqualFold(sp.Kind, "inSource") && st != "rejected" && st != "underreview" {
			rr.suppr = true
		}
	}
	if len(in.Locations) > 0 {
		if pl := in.Locations[0].PhysicalLocation; pl != nil {
			if pl.ArtifactLocation != nil {
				rr.uri = pl.ArtifactLocation.URI
				rr.hasLoc = true
			}
			if pl.Region != nil {
				rr.start = pl.Region.StartLine
				rr.end = rr.start
				if pl.Region.EndLine != nil {
					rr.end = *pl.Region.EndLine
				}
				if pl.Region.Snippet != nil {
					rr.snippet = pl.Region.Snippet.Text
				}
			}
		}
	}
	return rr
}

func finalize(run int, rr *rawResult, rules []sarifRule, out *ParseResult) {
	fail := func(field, reason string) {
		out.Errors = append(out.Errors, ResultError{Run: run, Result: rr.index, Field: field, Reason: reason})
	}
	if rr.bad != "" {
		fail("result", rr.bad)
		return
	}
	var rule *sarifRule
	if rr.ruleIndex >= 0 && rr.ruleIndex < len(rules) {
		rule = &rules[rr.ruleIndex]
	} else if rr.ruleID != "" {
		for i := range rules {
			if rules[i].ID == rr.ruleID {
				rule = &rules[i]
				break
			}
		}
	}
	ruleID := rr.ruleID
	if ruleID == "" && rule != nil {
		ruleID = rule.ID
	}
	if strings.TrimSpace(ruleID) == "" {
		fail("ruleId", "rule id is missing")
		return
	}
	if strings.TrimSpace(rr.message) == "" {
		fail("message", "message text is missing")
		return
	}
	sevRaw, tags := rr.sev, rr.tags
	if len(sevRaw) == 0 && rule != nil {
		sevRaw = rule.Properties.SecuritySeverity
	}
	if tags == nil && rule != nil {
		tags = rule.Properties.Tags
	}
	sev, err := parseSecuritySeverity(sevRaw)
	if err != nil {
		fail("security-severity", err.Error())
		return
	}
	if !rr.hasLoc || strings.TrimSpace(rr.uri) == "" {
		fail("location", "no primary physical location")
		return
	}
	if rr.start < 1 {
		fail("location", fmt.Sprintf("start line %d is less than 1", rr.start))
		return
	}
	if rr.end < rr.start {
		fail("location", fmt.Sprintf("end line %d is less than start line %d", rr.end, rr.start))
		return
	}
	if _, err := RelativePath(rr.uri); err != nil {
		fail("uri", err.Error())
		return
	}
	level := rr.level
	if level == "" {
		level = "warning"
	}
	if len(tags) > maxTags {
		tags = tags[:maxTags]
	}
	u := UsableResult{
		RunIndex:         run,
		ResultIndex:      rr.index,
		RuleID:           ruleID,
		Message:          rr.message,
		Level:            level,
		URI:              rr.uri,
		StartLine:        rr.start,
		EndLine:          rr.end,
		SecuritySeverity: sev,
		Tags:             append([]string(nil), tags...),
		Snippet:          rr.snippet,
		Suppressed:       rr.suppr,
	}
	if rule != nil {
		u.RuleName = rule.Name
	}
	out.Results = append(out.Results, u)
}

// parseSecuritySeverity accepts a JSON number or a numeric string, 0.0 to 10.0.
func parseSecuritySeverity(raw json.RawMessage) (*float64, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil, nil
	}
	if strings.HasPrefix(s, `"`) {
		var str string
		if err := json.Unmarshal(raw, &str); err != nil {
			return nil, errors.New("not a number")
		}
		s = strings.TrimSpace(str)
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return nil, errors.New("not a number from 0.0 to 10.0")
	}
	if v < 0 || v > 10 {
		return nil, fmt.Errorf("%v is outside 0.0 to 10.0", v)
	}
	return &v, nil
}

var uriScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// RelativePath validates a SARIF artifact URI and returns its cleaned,
// slash-separated, repository-relative path. It works on the string alone and
// never touches the filesystem. A non-file scheme, an absolute path or any
// `..` segment is rejected.
func RelativePath(uri string) (string, error) {
	p := strings.TrimSpace(uri)
	if strings.HasPrefix(strings.ToLower(p), "file://") {
		p = p[len("file://"):]
	} else if uriScheme.MatchString(p) {
		return "", fmt.Errorf("URI scheme in %q is not file", uri)
	}
	if dec, err := url.PathUnescape(p); err == nil {
		p = dec
	}
	p = strings.ReplaceAll(p, `\`, "/")
	if p == "" || strings.ContainsRune(p, 0) {
		return "", errors.New("URI path is empty or invalid")
	}
	if strings.HasPrefix(p, "/") {
		return "", fmt.Errorf("URI %q is an absolute path outside the repository", uri)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return "", fmt.Errorf("URI %q escapes the repository", uri)
		}
	}
	c := path.Clean(p)
	if c == "." {
		return "", errors.New("URI does not name a file")
	}
	return c, nil
}

// WriteSARIF serializes results as a SARIF 2.1.0 document. Results are
// grouped into runs in order, starting a new run whenever RunIndex changes.
// Runs that held no usable result are not represented.
func WriteSARIF(w io.Writer, results []UsableResult) error {
	bw := bufio.NewWriter(w)
	bw.WriteString(`{"version":"2.1.0","runs":[`)
	for i := 0; i < len(results); {
		j := i
		for j < len(results) && results[j].RunIndex == results[i].RunIndex {
			j++
		}
		if i > 0 {
			bw.WriteByte(',')
		}
		bw.WriteString(`{"tool":{"driver":{"name":"foxguard"}},"results":[`)
		for k := i; k < j; k++ {
			if k > i {
				bw.WriteByte(',')
			}
			b, err := json.Marshal(encodeResult(&results[k]))
			if err != nil {
				return err
			}
			bw.Write(b)
		}
		bw.WriteString(`]}`)
		i = j
	}
	bw.WriteString(`]}`)
	if err := bw.Flush(); err != nil {
		return err
	}
	return nil
}

type outProps struct {
	SecuritySeverity string   `json:"security-severity,omitempty"`
	Tags             []string `json:"tags,omitempty"`
}

type outResult struct {
	RuleID  string            `json:"ruleId"`
	Message map[string]string `json:"message"`
	Level   string            `json:"level"`
	Locs    []any             `json:"locations"`
	Props   *outProps         `json:"properties,omitempty"`
}

func encodeResult(r *UsableResult) outResult {
	o := outResult{
		RuleID:  r.RuleID,
		Message: map[string]string{"text": r.Message},
		Level:   r.Level,
		Locs: []any{map[string]any{"physicalLocation": map[string]any{
			"artifactLocation": map[string]string{"uri": r.URI},
			"region":           map[string]int{"startLine": r.StartLine, "endLine": r.EndLine},
		}}},
	}
	if r.SecuritySeverity != nil || len(r.Tags) > 0 {
		o.Props = &outProps{Tags: r.Tags}
		if r.SecuritySeverity != nil {
			o.Props.SecuritySeverity = strconv.FormatFloat(*r.SecuritySeverity, 'f', -1, 64)
		}
	}
	return o
}

// readObject consumes one JSON object, calling fn after each key has been read.
// fn must consume the value.
func readObject(dec *json.Decoder, fn func(key string) error) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return errors.New("top-level value is not an object")
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return err
		}
		key, _ := kt.(string)
		if err := fn(key); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return errors.New("unexpected data after document")
		}
		return err
	}
	return nil
}

// skipValue consumes the next value without keeping it.
func skipValue(dec *json.Decoder) error {
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); ok {
		return skipRest(dec, d)
	}
	return nil
}

// skipRest consumes the remainder of a container whose opening delimiter was read.
func skipRest(dec *json.Decoder, open json.Delim) error {
	if open != '[' && open != '{' {
		return nil
	}
	for depth := 1; depth > 0; {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		if d, ok := tok.(json.Delim); ok {
			if d == '[' || d == '{' {
				depth++
			} else {
				depth--
			}
		}
	}
	return nil
}

func isTypeErr(err error) bool {
	var te *json.UnmarshalTypeError
	return errors.As(err, &te)
}
