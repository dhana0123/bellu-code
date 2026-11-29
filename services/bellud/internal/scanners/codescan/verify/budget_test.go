package verify

import (
	"testing"
	"time"

	"github.com/bellu/bellucode/services/bellud/internal/scanners/codescan"
)

func testLimits() codescan.Budget {
	return codescan.Budget{MaxCostUSD: 1, MaxInputTokens: 1000, MaxOutputTokens: 1000, MaxFindingsChecked: 2, MaxWallClock: time.Minute}
}

func TestBudgetWorstCaseRefused(t *testing.T) {
	b := NewBudget(testLimits(), Prices{InputPerToken: 0.001, OutputPerToken: 0.001}, nil)
	if r := b.Reserve(400, 200); r != StopNone {
		t.Fatalf("got %q", r)
	}
	b.Record(400, 200)
	if r := b.Reserve(300, 200); r != StopCost {
		t.Fatalf("want cost, got %q", r)
	}
	if got := b.Report(); got.SpentUSD < 0.599 || got.SpentUSD > 0.601 || got.Stopped != StopCost {
		t.Fatalf("report %+v", got)
	}
}

func TestBudgetFindingsAndTime(t *testing.T) {
	now := time.Unix(0, 0)
	b := NewBudget(testLimits(), Prices{}, func() time.Time { return now })
	b.FindingReviewed()
	b.FindingReviewed()
	if r := b.CheckFinding(); r != StopFindings {
		t.Fatalf("got %q", r)
	}
	b = NewBudget(testLimits(), Prices{}, func() time.Time { return now })
	now = now.Add(time.Minute)
	if r := b.Reserve(1, 1); r != StopTime {
		t.Fatalf("got %q", r)
	}
}

func TestBudgetTokens(t *testing.T) {
	b := NewBudget(testLimits(), Prices{}, nil)
	if r := b.Reserve(1001, 1); r != StopTokens {
		t.Fatalf("got %q", r)
	}
}
