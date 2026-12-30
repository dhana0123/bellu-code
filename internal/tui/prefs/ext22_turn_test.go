package prefs

import "testing"

func TestTurnPrefsDefaultsAndEnv(t *testing.T) {
	p := Default()
	if p.TurnSummary() != TurnSummaryBasic || !p.ShowTPS() {
		t.Fatalf("defaults %q %v", p.TurnSummary(), p.ShowTPS())
	}
	env := map[string]string{"BELLU_TUI_TURN_SUMMARY": "detailed", "BELLU_TUI_TPS": "false"}
	q, _ := Load(nil, func(k string) string { return env[k] })
	if q.TurnSummary() != TurnSummaryDetailed || q.ShowTPS() {
		t.Fatalf("env %q %v", q.TurnSummary(), q.ShowTPS())
	}
	env["BELLU_TUI_TURN_SUMMARY"] = "bogus"
	q, warns := Load(nil, func(k string) string { return env[k] })
	if q.TurnSummary() != TurnSummaryBasic || len(warns) == 0 {
		t.Fatalf("invalid value kept: %q %v", q.TurnSummary(), warns)
	}
}

func TestNextTurnSummaryCycles(t *testing.T) {
	cur := TurnSummaryOff
	var seen []string
	for i := 0; i < 3; i++ {
		cur = NextTurnSummary(cur)
		seen = append(seen, cur)
	}
	if seen[0] != "basic" || seen[1] != "detailed" || seen[2] != "off" {
		t.Fatalf("%v", seen)
	}
}
