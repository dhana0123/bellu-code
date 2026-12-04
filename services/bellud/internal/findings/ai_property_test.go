package findings

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"pgregory.net/rapid"
)

// Feature: bellu-scan, Property 81: For any code Finding and any AI verifier outcome, a verifier error, a timeout or a verdict outside supports, rejects and unsure stores the verdict `unsure` and keeps the Finding open; a valid verdict is stored with its evidence text; a Human_Decision is never overwritten by an AI assessment.
// **Validates: Requirements 21.2, 21.3**
func TestPropertyVerifierFailureGivesUnsure(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newStore(t)
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		n++
		id := fmt.Sprintf("f%d", n)
		if _, err := s.Report(ctx, ScanRef{}, []Finding{codeFinding(id)}); err != nil {
			rt.Fatal(err)
		}
		human := rapid.SampledFrom([]string{"", VerificationConfirmed, VerificationDismissed}).Draw(rt, "human")
		if human != "" {
			if err := s.RecordHumanDecision(ctx, id, human, Actor{ID: "u1"}); err != nil {
				rt.Fatal(err)
			}
		}
		evidence := rapid.StringMatching(`[a-z ]{1,20}`).Draw(rt, "evidence")
		kind := rapid.SampledFrom([]string{"valid", "error", "timeout", "undefined"}).Draw(rt, "kind")
		v := &fakeVerifier{}
		want := VerdictUnsure
		switch kind {
		case "valid":
			want = rapid.SampledFrom([]string{VerdictSupports, VerdictRejects, VerdictUnsure}).Draw(rt, "verdict")
			v.res = AIResult{Verdict: want, Evidence: evidence, Model: "m"}
		case "error":
			v.err = errors.New(evidence)
		case "timeout":
			v.wait = true
		default:
			bad := rapid.StringMatching(`[A-Za-z_ -]{0,12}`).Filter(func(x string) bool { return !ValidVerdict(x) }).Draw(rt, "bad")
			v.res = AIResult{Verdict: bad, Evidence: evidence}
		}
		res, err := s.VerifyWithAI(ctx, id, v, 5*time.Millisecond)
		if err != nil {
			rt.Fatal(err)
		}
		if res.Verdict != want {
			rt.Fatalf("%s: verdict %q, want %q", kind, res.Verdict, want)
		}
		f, _, err := s.Get(ctx, id)
		if err != nil || f.Status != StatusOpen {
			rt.Fatalf("%s: finding not kept open: %v %v", kind, f.Status, err)
		}
		d, a := assessmentOf(t, s, id)
		if a["verdict"] != want {
			rt.Fatalf("%s: stored verdict %v, want %q", kind, a["verdict"], want)
		}
		if kind == "valid" || kind == "undefined" {
			if a["reason"] != evidence {
				rt.Fatalf("%s: evidence %v, want %q", kind, a["reason"], evidence)
			}
		}
		state := d["verification_state"]
		if human != "" {
			if state != human || d["evidence_method"] != EvidenceHuman {
				rt.Fatalf("human decision overwritten: %v", d)
			}
			return
		}
		wantState := map[string]string{
			VerdictSupports: VerificationAISupports, VerdictRejects: VerificationAIRejects, VerdictUnsure: VerificationUnverified,
		}[want]
		if state != wantState {
			rt.Fatalf("%s: state %v, want %q", kind, state, wantState)
		}
	})
}
