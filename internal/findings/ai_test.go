package findings

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

type fakeVerifier struct {
	res  AIResult
	err  error
	wait bool
	got  string
}

func (v *fakeVerifier) Verify(ctx context.Context, _ Finding, code string) (AIResult, error) {
	v.got = code
	if v.wait {
		<-ctx.Done()
		return AIResult{}, ctx.Err()
	}
	return v.res, v.err
}

func codeFinding(id string) Finding {
	f := sample(id)
	f.Type = TypeCodeVulnerability
	f.Details = json.RawMessage(`{"context":"a\nb","end_line":2}`)
	return f
}

func assessmentOf(t *testing.T, s *Store, id string) (map[string]any, map[string]any) {
	t.Helper()
	f, _, err := s.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	var d map[string]any
	if err := json.Unmarshal(f.Details, &d); err != nil {
		t.Fatal(err)
	}
	a, _ := d["assessment"].(map[string]any)
	return d, a
}

// Requirement 21.2: verdict and evidence text are stored with the Finding.
func TestVerifyWithAIStoresVerdictAndEvidence(t *testing.T) {
	ctx := context.Background()
	for verdict, state := range map[string]string{
		VerdictSupports: VerificationAISupports, VerdictRejects: VerificationAIRejects, VerdictUnsure: VerificationUnverified,
	} {
		s, _, _ := newStore(t)
		if _, err := s.Report(ctx, ScanRef{}, []Finding{codeFinding("a")}); err != nil {
			t.Fatal(err)
		}
		v := &fakeVerifier{res: AIResult{Verdict: verdict, Evidence: "line 2 reaches sink", Model: "m1"}}
		if _, err := s.VerifyWithAI(ctx, "a", v, time.Second); err != nil {
			t.Fatal(err)
		}
		d, a := assessmentOf(t, s, "a")
		if v.got != "a\nb" || a["verdict"] != verdict || a["reason"] != "line 2 reaches sink" || d["verification_state"] != state {
			t.Fatalf("%s: got ctx=%q assessment=%v state=%v", verdict, v.got, a, d["verification_state"])
		}
		if d["context"] != "a\nb" {
			t.Fatalf("existing details lost: %v", d)
		}
	}
}

// Requirement 21.3: failure, timeout or a bad verdict gives unsure and keeps the Finding.
func TestVerifyWithAIFailureGivesUnsure(t *testing.T) {
	ctx := context.Background()
	cases := map[string]*fakeVerifier{
		"error":       {err: errors.New("boom")},
		"timeout":     {wait: true},
		"bad verdict": {res: AIResult{Verdict: "maybe", Evidence: "x"}},
	}
	for name, v := range cases {
		s, _, _ := newStore(t)
		if _, err := s.Report(ctx, ScanRef{}, []Finding{codeFinding("a")}); err != nil {
			t.Fatal(err)
		}
		res, err := s.VerifyWithAI(ctx, "a", v, 20*time.Millisecond)
		if err != nil || res.Verdict != VerdictUnsure {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
		f, _, err := s.Get(ctx, "a")
		if err != nil || f.Status != StatusOpen {
			t.Fatalf("%s: finding not kept: %v", name, err)
		}
		if d, a := assessmentOf(t, s, "a"); a["verdict"] != VerdictUnsure || d["verification_state"] != VerificationUnverified {
			t.Fatalf("%s: %v", name, a)
		}
	}
}

func TestVerifyWithAIKeepsHumanDecisionAndRejectsNonCode(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newStore(t)
	if _, err := s.Report(ctx, ScanRef{}, []Finding{codeFinding("a"), sample("b")}); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordHumanDecision(ctx, "a", VerificationConfirmed, Actor{ID: "u1"}); err != nil {
		t.Fatal(err)
	}
	v := &fakeVerifier{res: AIResult{Verdict: VerdictRejects, Evidence: "e"}}
	if _, err := s.VerifyWithAI(ctx, "a", v, time.Second); err != nil {
		t.Fatal(err)
	}
	if d, _ := assessmentOf(t, s, "a"); d["verification_state"] != VerificationConfirmed || d["evidence_method"] != EvidenceHuman {
		t.Fatalf("human decision overwritten: %v", d)
	}
	var inv *InvalidError
	if _, err := s.VerifyWithAI(ctx, "b", v, time.Second); !errors.As(err, &inv) {
		t.Fatalf("non-code: %v", err)
	}
	if _, err := s.VerifyWithAI(ctx, "zz", v, time.Second); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}
