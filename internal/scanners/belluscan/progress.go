package belluscan

import (
	"encoding/json"
	"time"
)

// supportedSchemaVersion is the only progress-line schema_version the adapter
// understands. Lines with any other version are discarded (Req 6.3).
const supportedSchemaVersion = 1

// Progress line types and event kinds, as written by bellu-scan's --progress
// stream (bellu-scan-core/src/progress.rs).
const (
	progressTypeProgress = "progress"
	progressTypeEvent    = "event"

	EventEngineStart = "engine_start"
	EventEngineEnd   = "engine_end"
	EventFile        = "file"
	EventWarning     = "warning"
)

// ProgressLine is one decoded line of the progress stream.
type ProgressLine struct {
	SchemaVersion int            `json:"schema_version"`
	Type          string         `json:"type"` // "progress" | "event"
	TS            string         `json:"ts"`
	Percent       *int           `json:"percent,omitempty"`
	Event         *ScanEventWire `json:"event,omitempty"`
}

// ScanEventWire is the event payload as it appears on the wire.
type ScanEventWire struct {
	Kind    string `json:"kind"`
	Engine  string `json:"engine,omitempty"`
	Status  string `json:"status,omitempty"`
	Path    string `json:"path,omitempty"`
	Message string `json:"message,omitempty"`
}

// ScanEvent is the stored form of an event. Seq is assigned by the store.
type ScanEvent struct {
	Seq     uint64
	TS      time.Time
	Kind    string // "engine_start" | "engine_end" | "file" | "warning"
	Engine  string
	File    string
	Status  string // for engine_end: "ran" | "skipped" | "failed"
	Reason  string
	Message string
}

// ParseProgressLine decodes one progress line. It returns ok=false, never an
// error, for invalid JSON, an unsupported schema_version, a missing or
// unknown type, a progress line without a percent in 0..100, and an event
// line without an event or with an unknown kind or missing required field.
func ParseProgressLine(line []byte) (ProgressLine, bool) {
	var pl ProgressLine
	if err := json.Unmarshal(line, &pl); err != nil {
		return ProgressLine{}, false
	}
	if pl.SchemaVersion != supportedSchemaVersion {
		return ProgressLine{}, false
	}
	switch pl.Type {
	case progressTypeProgress:
		if pl.Percent == nil || *pl.Percent < 0 || *pl.Percent > 100 {
			return ProgressLine{}, false
		}
	case progressTypeEvent:
		if pl.Event == nil || !pl.Event.valid() {
			return ProgressLine{}, false
		}
	default:
		return ProgressLine{}, false
	}
	return pl, true
}

func (e *ScanEventWire) valid() bool {
	switch e.Kind {
	case EventEngineStart:
		return e.Engine != ""
	case EventEngineEnd:
		if e.Engine == "" {
			return false
		}
		switch e.Status {
		case "ran", "skipped", "failed":
			return true
		}
		return false
	case EventFile:
		return e.Path != ""
	case EventWarning:
		return true
	}
	return false
}

// ScanEvent converts a parsed event line to the stored data model. Seq is
// left 0 for the store to assign. ok is false when the line is not an event
// line. An unparseable ts yields the zero time.
func (pl ProgressLine) ScanEvent() (ScanEvent, bool) {
	if pl.Type != progressTypeEvent || pl.Event == nil {
		return ScanEvent{}, false
	}
	ts, _ := time.Parse(time.RFC3339Nano, pl.TS)
	return ScanEvent{
		TS:      ts,
		Kind:    pl.Event.Kind,
		Engine:  pl.Event.Engine,
		File:    pl.Event.Path,
		Status:  pl.Event.Status,
		Message: pl.Event.Message,
	}, true
}
