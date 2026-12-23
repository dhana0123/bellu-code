package agent

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestStepEffort(t *testing.T) {
	cases := []struct {
		rec                  provider.Effort
		capable, off, wrapUp bool
		want                 provider.Effort
	}{
		{provider.EffortHigh, false, false, false, ""},
		{provider.EffortHigh, true, true, false, ""},
		{provider.EffortHigh, true, false, true, ""},
		{provider.EffortNone, true, false, false, provider.EffortMedium},
		{provider.EffortOff, true, false, false, provider.EffortOff},
		{provider.EffortLow, true, false, false, provider.EffortLow},
	}
	for _, c := range cases {
		if got := StepEffort(c.rec, c.capable, c.off, c.wrapUp); got != c.want {
			t.Errorf("StepEffort(%q, %v, %v, %v) = %q, want %q", c.rec, c.capable, c.off, c.wrapUp, got, c.want)
		}
	}
}

func TestRecordEffort(t *testing.T) {
	if got := RecordEffort(provider.EffortHigh, false); got != "" {
		t.Errorf("not capable: %q", got)
	}
	if got := RecordEffort("", true); got != provider.EffortMedium {
		t.Errorf("omitted: %q", got)
	}
	if got := RecordEffort(provider.EffortOff, true); got != provider.EffortOff {
		t.Errorf("off: %q", got)
	}
}

func TestSubagentEffort(t *testing.T) {
	if got := SubagentEffort(provider.EffortOff, "a/m", "a/m", true); got != provider.EffortOff {
		t.Errorf("same model: %q", got)
	}
	if got := SubagentEffort(provider.EffortHigh, "a/m", "b/m", true); got != provider.EffortMedium {
		t.Errorf("other capable model: %q", got)
	}
	if got := SubagentEffort(provider.EffortHigh, "a/m", "b/m", false); got != "" {
		t.Errorf("other non-capable model: %q", got)
	}
}

func TestRecordedEffort(t *testing.T) {
	msg := func(role string, synthetic bool, effort string) session.MessageWithParts {
		return session.MessageWithParts{Message: session.Message{Role: role, Synthetic: synthetic, ReasoningEffort: effort}}
	}
	if got := recordedEffort(nil); got != "" {
		t.Errorf("empty history: %q", got)
	}
	h := []session.MessageWithParts{
		msg(session.RoleUser, false, "low"),
		msg(session.RoleUser, false, "high"),
		msg("assistant", false, ""),
		msg(session.RoleUser, true, "off"),
	}
	if got := recordedEffort(h); got != provider.EffortHigh {
		t.Errorf("got %q, want high", got)
	}
	h = append(h, msg(session.RoleUser, false, ""))
	if got := recordedEffort(h); got != "" {
		t.Errorf("newest without effort: %q", got)
	}
	h = append(h, msg(session.RoleUser, false, "HIGH"))
	if got := recordedEffort(h); got != "" {
		t.Errorf("invalid stored value: %q", got)
	}
}

func TestFallbackApplies(t *testing.T) {
	rejected := func(kind provider.ErrKind, sent bool) error {
		e := provider.NewError("anthropic", "m", 400, kind, "bad thinking")
		e.ReasoningSent = sent
		return e
	}
	ok := rejected(provider.KindInvalidRequest, true)
	if !fallbackApplies(ok, false, false) {
		t.Fatal("rejected reasoning request does not fall back")
	}
	if !fallbackApplies(fmt.Errorf("step: %w", ok), false, false) {
		t.Fatal("wrapped error does not fall back")
	}
	for name, c := range map[string]struct {
		err             error
		output, already bool
	}{
		"nil":         {nil, false, false},
		"output":      {ok, true, false},
		"already":     {ok, false, true},
		"not sent":    {rejected(provider.KindInvalidRequest, false), false, false},
		"other kind":  {rejected(provider.KindServer, true), false, false},
		"plain error": {fmt.Errorf("boom"), false, false},
	} {
		if fallbackApplies(c.err, c.output, c.already) {
			t.Errorf("%s: fell back", name)
		}
	}
}

func TestNoticeText(t *testing.T) {
	if got := noticeText("bad"); got != "Reasoning was turned off for this turn: bad" {
		t.Errorf("short: %q", got)
	}
	long := strings.Repeat("é", 600)
	got := noticeText(long)
	want := "Reasoning was turned off for this turn: " + strings.Repeat("é", 500)
	if got != want {
		t.Errorf("long message kept %d runes", len([]rune(got)))
	}
}
