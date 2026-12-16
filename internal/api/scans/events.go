package scans

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/dhana0123/bellu-code/internal/scanners/belluscan"
)

// ProgressService is the scan progress store as the event stream uses it
// (belluscan.ScanRootStore).
type ProgressService interface {
	SubscribeScan(scanID string, after uint64) (snap belluscan.ProgressSnapshot, ch <-chan belluscan.ProgressItem, cancel func(), ok bool)
}

// eventsKeepalive is the interval between SSE keepalive comments.
const eventsKeepalive = 15 * time.Second

type wireProgress struct {
	Percent int `json:"percent"`
}

type wireScanEvent struct {
	Seq     uint64 `json:"seq"`
	TS      string `json:"ts"`
	Kind    string `json:"kind"`
	Engine  string `json:"engine,omitempty"`
	File    string `json:"file,omitempty"`
	Status  string `json:"status,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Message string `json:"message,omitempty"`
}

type wireDone struct {
	Status string `json:"status"`
}

// events streams the progress of one project scan as server-sent events
// (Requirements 7.1 to 7.8): a snapshot (percent, then stored events by
// ascending Seq after Last-Event-ID), then new items, then a `done` message.
// Only `event` messages carry an `id:` (their Seq), so the browser's
// Last-Event-ID is always the last event received; progress and done
// messages carry no id.
func (h *handler) events(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	if h.d.Progress == nil {
		notFound(w, "scan not found")
		return
	}
	after, err := strconv.ParseUint(r.Header.Get("Last-Event-ID"), 10, 64)
	if err != nil {
		after = 0 // non-numeric or overflowing: start from the beginning
	}
	snap, ch, cancel, found := h.d.Progress.SubscribeScan(id, after)
	if !found {
		notFound(w, "scan not found")
		return
	}
	defer cancel()
	fl, canFlush := w.(http.Flusher)
	if !canFlush {
		fail(w, fmt.Errorf("streaming unsupported"))
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fl.Flush()

	send := func(id, name string, v any) {
		data, err := json.Marshal(v)
		if err != nil {
			return
		}
		if id != "" {
			fmt.Fprintf(w, "id: %s\n", id)
		}
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", name, data)
	}
	sendEvent := func(e belluscan.ScanEvent) {
		send(strconv.FormatUint(e.Seq, 10), "event", wireScanEvent{Seq: e.Seq, TS: ts(e.TS), Kind: e.Kind,
			Engine: e.Engine, File: e.File, Status: e.Status, Reason: e.Reason, Message: e.Message})
	}

	if snap.HasPercent {
		send("", "progress", wireProgress{Percent: snap.Percent})
	}
	for _, e := range snap.Events {
		sendEvent(e)
	}
	if snap.Ended {
		send("", "done", wireDone{Status: snap.FinalStatus})
		fl.Flush()
		return
	}
	fl.Flush()

	tick := time.NewTicker(eventsKeepalive)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
			fmt.Fprint(w, ":keepalive\n\n")
			fl.Flush()
		case it, open := <-ch:
			if !open {
				// The subscriber fell behind or the scan was deleted: end the
				// response so the client reconnects with its Last-Event-ID.
				return
			}
			switch {
			case it.Percent != nil:
				send("", "progress", wireProgress{Percent: *it.Percent})
			case it.Event != nil:
				sendEvent(*it.Event)
			case it.Done != nil:
				send("", "done", wireDone{Status: *it.Done})
				fl.Flush()
				return
			}
			fl.Flush()
		}
	}
}
