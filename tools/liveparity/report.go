package main

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
)

// CaseResult is the outcome of one Parity_Check_Case.
type CaseResult struct {
	Case    Case
	Skipped string // reason; empty when the case ran
	Diffs   []Diff
}

// Exit codes (Req 17.7, 17.11).
const (
	ExitOK       = 0
	ExitMismatch = 1
	ExitFailure  = 2
)

// NoKeysLine is printed when every case was skipped.
const NoKeysLine = "skipped: no keys"

// ExitCode returns 2 for a tool failure, 1 when any case has a mismatch and 0
// otherwise (all skipped included).
func ExitCode(results []CaseResult, toolFailure bool) int {
	if toolFailure {
		return ExitFailure
	}
	for _, r := range results {
		if HasMismatch(r.Diffs) {
			return ExitMismatch
		}
	}
	return ExitOK
}

// WriteReport prints one table of differences per case that ran, then the
// skipped list. Every value in secrets is replaced in the output.
func WriteReport(w io.Writer, results []CaseResult, secrets []string) {
	var sb strings.Builder
	ran, skipped, noKey := 0, 0, 0
	for _, r := range results {
		if r.Skipped != "" {
			skipped++
			if strings.HasPrefix(r.Skipped, "no ") {
				noKey++
			}
			continue
		}
		ran++
		fmt.Fprintf(&sb, "case %s\n", r.Case)
		if len(r.Diffs) == 0 {
			sb.WriteString("  no differences\n")
			continue
		}
		tw := tabwriter.NewWriter(&sb, 0, 4, 2, ' ', 0)
		fmt.Fprintln(tw, "  SEVERITY\tFIELD\tOPENCODE\tBELLU")
		for _, d := range r.Diffs {
			fmt.Fprintf(tw, "  %s\t%s\t%s\t%s\n", d.Severity, d.Field, cell(d.Oracle), cell(d.Bellu))
		}
		_ = tw.Flush()
	}
	if ran == 0 && skipped > 0 && noKey == skipped {
		sb.WriteString(NoKeysLine + "\n")
	}
	if skipped > 0 {
		sb.WriteString("skipped cases:\n")
		for _, r := range results {
			if r.Skipped != "" {
				fmt.Fprintf(&sb, "  %s: %s\n", r.Case, r.Skipped)
			}
		}
	}
	mism := 0
	for _, r := range results {
		for _, d := range r.Diffs {
			if d.Severity == SevMismatch {
				mism++
			}
		}
	}
	if ran > 0 {
		fmt.Fprintf(&sb, "summary: %d ran, %d skipped, %d mismatches\n", ran, skipped, mism)
	}
	out := sb.String()
	var long []string
	for _, s := range secrets {
		if len(s) >= 4 {
			long = append(long, s)
		}
	}
	out = redactForms(out, secretForms(long))
	_, _ = io.WriteString(w, out)
}

func cell(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > 80 {
		s = s[:77] + "..."
	}
	return s
}
