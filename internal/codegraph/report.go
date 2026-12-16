package codegraph

import (
	"encoding/json"
	"sort"
)

// Build statuses.
const (
	StatusSuccess             = "success"
	StatusSuccessWithWarnings = "success_with_warnings"
	StatusFailed              = "failed"
)

// EventBuild is the Event_Stream type published when a build ends. It equals
// event.TypeCodegraphBuild; the string is repeated here so that codegraph does
// not import the event bus, which pulls in net/http.
const EventBuild = "codegraph.build"

// BuildReport is the outcome of one build (Requirements 14.13, 14.16).
type BuildReport struct {
	RepoID    string        `json:"repo_id"`
	Revision  string        `json:"revision,omitempty"`
	Status    string        `json:"status"`
	Entities  int           `json:"entities"`
	Relations int           `json:"relations"`
	Retired   int           `json:"retired"`
	Ambiguous int           `json:"ambiguous"`
	Skipped   []SkippedFile `json:"skipped,omitempty"`
	// Cause is set when Status is failed.
	Cause string `json:"cause,omitempty"`
}

// Publisher receives the codegraph.build event. The core event bus satisfies
// it through its Publish method.
type Publisher func(typ string, data json.RawMessage)

func (r BuildReport) publish(p Publisher) {
	if p == nil {
		return
	}
	data, err := json.Marshal(r)
	if err != nil {
		return
	}
	p(EventBuild, data)
}

func sortSkipped(s []SkippedFile) {
	sort.Slice(s, func(i, j int) bool { return s[i].Path < s[j].Path })
}
