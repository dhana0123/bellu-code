package belluscan

import (
	"testing"
	"time"
)

func TestParseProgressLine(t *testing.T) {
	const ts = `"ts":"2024-01-01T00:00:00.000Z"`
	cases := []struct {
		name string
		in   string
		ok   bool
	}{
		{"progress", `{"type":"progress","schema_version":1,` + ts + `,"percent":42}`, true},
		{"progress zero", `{"type":"progress","schema_version":1,` + ts + `,"percent":0}`, true},
		{"progress hundred", `{"type":"progress","schema_version":1,` + ts + `,"percent":100}`, true},
		{"engine_start", `{"type":"event","schema_version":1,` + ts + `,"event":{"kind":"engine_start","engine":"secrets"}}`, true},
		{"engine_end", `{"type":"event","schema_version":1,` + ts + `,"event":{"kind":"engine_end","engine":"secrets","status":"skipped"}}`, true},
		{"file", `{"type":"event","schema_version":1,` + ts + `,"event":{"kind":"file","path":"a/b.go"}}`, true},
		{"warning", `{"type":"event","schema_version":1,` + ts + `,"event":{"kind":"warning","message":"x"}}`, true},
		{"invalid json", `{"type":`, false},
		{"empty", ``, false},
		{"unknown version", `{"type":"progress","schema_version":2,` + ts + `,"percent":1}`, false},
		{"missing version", `{"type":"progress",` + ts + `,"percent":1}`, false},
		{"missing type", `{"schema_version":1,` + ts + `,"percent":1}`, false},
		{"unknown type", `{"type":"other","schema_version":1,` + ts + `,"percent":1}`, false},
		{"progress without percent", `{"type":"progress","schema_version":1,` + ts + `}`, false},
		{"percent negative", `{"type":"progress","schema_version":1,` + ts + `,"percent":-1}`, false},
		{"percent over 100", `{"type":"progress","schema_version":1,` + ts + `,"percent":101}`, false},
		{"percent fractional", `{"type":"progress","schema_version":1,` + ts + `,"percent":4.5}`, false},
		{"event without event", `{"type":"event","schema_version":1,` + ts + `}`, false},
		{"unknown kind", `{"type":"event","schema_version":1,` + ts + `,"event":{"kind":"nope"}}`, false},
		{"engine_end bad status", `{"type":"event","schema_version":1,` + ts + `,"event":{"kind":"engine_end","engine":"e","status":"weird"}}`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, ok := ParseProgressLine([]byte(tc.in))
			if ok != tc.ok {
				t.Fatalf("ok = %v, want %v", ok, tc.ok)
			}
		})
	}
}

func TestProgressLineScanEvent(t *testing.T) {
	in := `{"type":"event","schema_version":1,"ts":"2024-01-01T00:00:00.000Z","event":{"kind":"engine_end","engine":"secrets","status":"skipped"}}`
	pl, ok := ParseProgressLine([]byte(in))
	if !ok {
		t.Fatal("parse failed")
	}
	ev, ok := pl.ScanEvent()
	if !ok {
		t.Fatal("not an event")
	}
	want := ScanEvent{
		TS:     time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		Kind:   EventEngineEnd,
		Engine: "secrets",
		Status: "skipped",
	}
	if ev != want {
		t.Fatalf("got %+v, want %+v", ev, want)
	}

	pl, _ = ParseProgressLine([]byte(`{"type":"progress","schema_version":1,"ts":"t","percent":5}`))
	if _, ok := pl.ScanEvent(); ok {
		t.Fatal("progress line converted to event")
	}
}

// A cross-file "linked N of M files" note is a warning event that the adapter
// accepts and stores with its message intact.
func TestProgressLineLinkedFilesWarning(t *testing.T) {
	in := `{"type":"event","schema_version":1,"ts":"2024-01-01T00:00:00.000Z","event":{"kind":"warning","message":"code: linked 2 of 2 files"}}`
	pl, ok := ParseProgressLine([]byte(in))
	if !ok {
		t.Fatal("parse failed")
	}
	ev, ok := pl.ScanEvent()
	if !ok {
		t.Fatal("not an event")
	}
	if ev.Kind != EventWarning || ev.Message != "code: linked 2 of 2 files" {
		t.Fatalf("got %+v", ev)
	}
}
