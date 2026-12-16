package httpapi

import (
	"net/http"

	"github.com/dhana0123/bellu-code/internal/core/event"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
)

// EventQuery is the query of GET /api/event. The Last-Event-ID header works
// as well.
type EventQuery struct {
	LastEventID string `json:"last_event_id,omitempty" jsonschema:"Resume after this event id"`
}

func init() {
	declare(contract.Op{ID: "event.subscribe", Method: "GET", Path: "/api/event", Query: EventQuery{},
		Stream: &contract.StreamSpec{Event: "Event"}, Errors: []int{400}})
}

// eventSubscribe streams the Event_Stream as server-sent events.
func (c *Core) eventSubscribe(w http.ResponseWriter, r *http.Request) error {
	if c.d.Bus == nil {
		return ErrUnavailable
	}
	event.NewSSEHandler(c.d.Bus, nil).ServeHTTP(w, r)
	return nil
}
