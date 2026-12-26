package dialogs

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestProviderListMarksConnection(t *testing.T) {
	s := NewProviderList([]ProviderItem{{ID: "a", Name: "Alpha", Connected: true}, {ID: "b", Name: "Beta"}}, "")
	out := strings.Join(s.Render(60, 12), "\n")
	if !strings.Contains(out, "Alpha") || !strings.Contains(out, "connected") || !strings.Contains(out, "not connected") {
		t.Fatalf("marks missing:\n%s", out)
	}
	if !strings.Contains(out, "Sign in") {
		t.Fatalf("login entry missing:\n%s", out)
	}
}

func TestProviderListLoadErrorOffersRetry(t *testing.T) {
	s := NewProviderList(nil, "Could not load the providers: the Core is unreachable")
	if r := s.Key(k("enter")); r.Value != RetryLoadID {
		t.Fatalf("cursor not on retry: %+v", r)
	}
}

func TestSecretPromptMasksAndKeepsInputOnFailure(t *testing.T) {
	ForgetSecrets()
	t.Cleanup(ForgetSecrets)
	const secret = "sk-secretvalue123456"
	fail := true
	p := NewSecretPrompt("Key", func(got string) error {
		if got != secret {
			t.Fatalf("submitted %q", got)
		}
		if fail {
			return fmt.Errorf("%w: key %s refused", ErrCoreUnreachable, got)
		}
		return nil
	})
	typeStr(p, secret)
	if out := strings.Join(p.Render(60, 6), "\n"); strings.Contains(out, "secret") || !strings.Contains(out, Bullet) {
		t.Fatalf("input not masked:\n%s", out)
	}
	if r := p.Key(k("enter")); r.Done {
		t.Fatal("closed on failure")
	}
	if p.Length() != len(secret) || !strings.Contains(p.Error(), "unreachable") || strings.Contains(p.Error(), secret) {
		t.Fatalf("len=%d err=%q", p.Length(), p.Error())
	}
	fail = false
	if r := p.Key(k("enter")); !r.Done || !r.Accepted {
		t.Fatalf("retry failed: %+v", r)
	}
}

func TestSecretPromptRejectsEmptyAndRedactsAPIErrors(t *testing.T) {
	ForgetSecrets()
	t.Cleanup(ForgetSecrets)
	p := NewSecretPrompt("Key", func(s string) error { return errors.New("rejected " + s) })
	p.Key(k("enter"))
	if !strings.Contains(p.Error(), "required") {
		t.Fatalf("err=%q", p.Error())
	}
	typeStr(p, "abcdefghijkl")
	p.Key(k("enter"))
	if strings.Contains(p.Error(), "abcdefghijkl") || !strings.Contains(p.Error(), "rejected") {
		t.Fatalf("err=%q", p.Error())
	}
}

func TestLoginPromptShowsURLAndCodeAndCancels(t *testing.T) {
	url := "https://example.test/device?user_code=ABCD-EFGH&very=long" + strings.Repeat("x", 80)
	n := 0
	l := &LoginPrompt{Title: "Sign in", URL: url, Code: "ABCD-EFGH", Cancel: func() { n++ }}
	rows := l.Render(40, 14)
	joined := strings.ReplaceAll(strings.Join(rows, ""), " ", "")
	if !strings.Contains(joined, strings.ReplaceAll(url, " ", "")) || !strings.Contains(strings.Join(rows, "\n"), "ABCD-EFGH") {
		t.Fatalf("url or code missing:\n%s", strings.Join(rows, "\n"))
	}
	if r := l.Key(k("esc")); r.Done {
		t.Fatal("login prompt closes only when the poller ends")
	}
	l.Key(k("esc"))
	if n != 1 || !l.Cancelled() {
		t.Fatalf("cancel calls=%d", n)
	}
}

func TestLoginFailedOffersRetry(t *testing.T) {
	l := &LoginFailed{Title: "Sign-in failed", Reason: "The sign-in code expired."}
	if !strings.Contains(strings.Join(l.Render(50, 8), "\n"), "expired") {
		t.Fatal("reason missing")
	}
	if r := l.Key(typed("r")); !r.Accepted || r.Value != "retry" {
		t.Fatalf("%+v", r)
	}
	if r := l.Key(k("esc")); !r.Done || r.Accepted {
		t.Fatalf("%+v", r)
	}
}
