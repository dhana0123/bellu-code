package belluscan

import (
	"reflect"
	"testing"

	"github.com/dhana0123/bellu-code/internal/scanners"
	"pgregory.net/rapid"
)

var stageKinds = []scanners.Kind{
	scanners.KindSBOM, scanners.KindVulnerability, scanners.KindMisconfiguration, scanners.KindSecret,
	scanners.KindPosture, scanners.KindDataClassification, scanners.KindAIInventory, scanners.KindCode,
}

func TestPlanStages(t *testing.T) {
	all := EnginesForKinds(stageKinds)
	got := planStages(stageKinds, all)
	if len(got) != 2 {
		t.Fatalf("stages = %d, want 2", len(got))
	}
	if want := []string{EngineAI, EngineIaC, EngineSBOM, EngineSecrets, EngineVuln}; !reflect.DeepEqual(got[0].Engines, want) {
		t.Errorf("stage 1 engines = %v, want %v", got[0].Engines, want)
	}
	if want := []string{EngineAI, EngineCode, EngineCrypto}; !reflect.DeepEqual(got[1].Engines, want) {
		t.Errorf("stage 2 engines = %v, want %v", got[1].Engines, want)
	}
	if want := []scanners.Kind{scanners.KindCode}; !reflect.DeepEqual(got[1].Kinds, want) {
		t.Errorf("stage 2 kinds = %v, want %v", got[1].Kinds, want)
	}
	if len(got[0].Kinds) != len(stageKinds)-1 {
		t.Errorf("stage 1 kinds = %v", got[0].Kinds)
	}

	// Without code, or with only code engines, the scan runs once.
	for name, engines := range map[string][]string{
		"no code":   {EngineSecrets, EngineVuln, EngineCrypto},
		"code only": {EngineCode, EngineCrypto},
	} {
		if got := planStages(stageKinds, engines); len(got) != 1 || !reflect.DeepEqual(got[0].Engines, engines) {
			t.Errorf("%s: stages = %+v, want one stage with every engine", name, got)
		}
	}
}

// Every Kind the scan feeds is covered by exactly one stage, and every engine
// of the scan runs in some stage.
func TestPlanStagesCoverEveryKindOnce(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		pool := EnginesForKinds(stageKinds)
		engines := rapid.SliceOfNDistinct(rapid.SampledFrom(pool), 1, len(pool), rapid.ID[string]).Draw(t, "engines")
		kinds := KindsWithEngines(stageKinds, engines)
		stages := planStages(kinds, engines)
		seen := map[scanners.Kind]int{}
		ran := map[string]bool{}
		for _, s := range stages {
			for _, k := range s.Kinds {
				seen[k]++
			}
			for _, e := range s.Engines {
				ran[e] = true
			}
		}
		for _, k := range kinds {
			if seen[k] != 1 {
				t.Fatalf("kind %s covered %d times in %+v", k, seen[k], stages)
			}
		}
		for _, e := range engines {
			if !ran[e] {
				t.Fatalf("engine %s runs in no stage: %+v", e, stages)
			}
		}
	})
}

func TestStagePartialAndCoverage(t *testing.T) {
	stage := ScanOptions{Engines: []string{EngineSecrets}, Covers: []scanners.Kind{scanners.KindSecret}}
	if stage.Partial() {
		t.Error("a stage of a full scan must not be partial")
	}
	if !(ScanOptions{Engines: []string{EngineSecrets}}).Partial() {
		t.Error("a user subset must stay partial")
	}
	sub := stage
	sub.Subset = true
	if !sub.Partial() {
		t.Error("a stage of a user subset must be partial")
	}
	rep := &Report{covers: map[scanners.Kind]bool{scanners.KindSecret: true}}
	if rep.PartialFor(scanners.KindSecret) {
		t.Error("covered kind must not be partial")
	}
	if !rep.PartialFor(scanners.KindCode) {
		t.Error("a kind the stage does not cover must be partial")
	}
	if (&Report{}).PartialFor(scanners.KindCode) {
		t.Error("a single full run covers every kind")
	}
}
