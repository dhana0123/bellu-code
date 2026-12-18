package event

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// HeartbeatInterval is the longest silence allowed on an open connection.
const HeartbeatInterval = 30 * time.Second

// SSEHandler serves GET /api/event.
type SSEHandler struct {
	Bus   *Bus
	Clock Clock // nil means RealClock
}

// NewSSEHandler returns a handler that streams bus events.
func NewSSEHandler(bus *Bus, clock Clock) *SSEHandler {
	if clock == nil {
		clock = RealClock{}
	}
	return &SSEHandler{Bus: bus, Clock: clock}
}

// ServeHTTP writes the event stream. It sends server.connected, then either a
// replay of the ring after the client's last id or a server.resync, then live
// events. Only ring events carry an id: line, so the browser's Last-Event-ID
// always names the last replayable event; ephemeral events are written live
// without one.
func (h *SSEHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	fl, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	clock := h.Clock
	if clock == nil {
		clock = RealClock{}
	}

	raw := strings.TrimSpace(r.Header.Get("Last-Event-ID"))
	if raw == "" {
		raw = strings.TrimSpace(r.URL.Query().Get("last_event_id"))
	}

	// Subscribe before anything is written so no event falls between the
	// replay snapshot and the live feed.
	var (
		sub    *Subscription
		replay []Event
		resync bool
		oldest uint64
	)
	if raw == "" {
		sub = h.Bus.Subscribe()
	} else if last, err := strconv.ParseUint(raw, 10, 64); err != nil {
		sub, _, oldest, _ = h.Bus.Resume(^uint64(0)) // unknown id: always out of range
		resync = true
	} else {
		var found bool
		sub, replay, oldest, found = h.Bus.Resume(last)
		resync = !found
	}
	defer sub.Close()

	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-cache, no-transform")
	hd.Set("X-Accel-Buffering", "no")
	hd.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	write := func(id uint64, typ string, data []byte) bool {
		var err error
		if id != 0 {
			_, err = fmt.Fprintf(w, "id: %d\n", id)
		}
		if err == nil {
			_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", typ, data)
		}
		fl.Flush()
		return err == nil
	}

	if !write(0, TypeServerConnected, []byte("{}")) {
		return
	}
	var sent uint64 // highest id written so far; live events at or below it are duplicates
	if resync {
		data, _ := json.Marshal(struct {
			OldestID uint64 `json:"oldest_id"`
		}{oldest})
		if !write(0, TypeServerResync, data) {
			return
		}
	}
	for _, e := range replay {
		if !write(e.ID, e.Type, dataOrEmpty(e.Data)) {
			return
		}
		sent = e.ID
	}

	for {
		timer := clock.NewTimer(HeartbeatInterval)
		select {
		case <-r.Context().Done():
			timer.Stop()
			return
		case e, open := <-sub.C:
			timer.Stop()
			if !open {
				return // client fell behind; it reconnects with its last id
			}
			if e.ID == 0 {
				// Ephemeral: live only, no id, never a duplicate.
				if !write(0, e.Type, dataOrEmpty(e.Data)) {
					return
				}
				continue
			}
			if e.ID <= sent {
				continue
			}
			if !write(e.ID, e.Type, dataOrEmpty(e.Data)) {
				return
			}
			sent = e.ID
		case <-timer.C():
			data, _ := json.Marshal(struct {
				Time string `json:"time"`
			}{clock.Now().UTC().Format(time.RFC3339Nano)})
			if !write(0, TypeServerHeartbeat, data) {
				return
			}
		}
	}
}

func dataOrEmpty(d json.RawMessage) []byte {
	if len(d) == 0 {
		return []byte("{}")
	}
	var buf bytes.Buffer
	if err := json.Compact(&buf, d); err != nil {
		return []byte("{}") // a newline in data would break SSE framing
	}
	return buf.Bytes()
}
