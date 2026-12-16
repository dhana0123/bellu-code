package posture

import (
	"testing"

	"github.com/dhana0123/bellu-code/internal/findings"
	"github.com/dhana0123/bellu-code/internal/graph/schema"
)

func TestFindingTypeAICategoryIsAIRisk(t *testing.T) {
	if got := findingType(Rule{Category: schema.OvAI}); got != findings.TypeAIRisk {
		t.Fatalf("got %q, want ai_risk", got)
	}
}
