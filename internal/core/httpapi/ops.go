package httpapi

import (
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
)

// Handler serves one operation. A returned error is mapped by Classify.
type Handler func(w http.ResponseWriter, r *http.Request) error

var (
	tableMu sync.Mutex
	table   []contract.Op
)

// Declare adds operations to the core Op table. Handler files call it from
// init, so the table lists every core route.
func Declare(ops ...contract.Op) {
	tableMu.Lock()
	defer tableMu.Unlock()
	table = append(table, ops...)
}

// Ops returns the core Op table sorted by path, then method.
func Ops() []contract.Op {
	tableMu.Lock()
	defer tableMu.Unlock()
	out := append([]contract.Op(nil), table...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Method < out[j].Method
	})
	return out
}

// Mount registers handlers on mux, only for operations of ops. It fails
// without registering anything when the table is invalid, a handler has no
// declaration, or a declaration has no handler. auth wraps every non-public
// route; nil means no wrapper.
func Mount(mux *http.ServeMux, ops []contract.Op, handlers map[string]Handler, auth func(http.Handler) http.Handler) error {
	if err := contract.ValidateTable(ops); err != nil {
		return err
	}
	declared := make(map[string]bool, len(ops))
	var problems []string
	for _, op := range ops {
		declared[op.ID] = true
		if handlers[op.ID] == nil {
			problems = append(problems, fmt.Sprintf("op %q has no handler", op.ID))
		}
	}
	for id := range handlers {
		if !declared[id] {
			problems = append(problems, fmt.Sprintf("handler %q has no declaration", id))
		}
	}
	vals := make(map[string]*validator, len(ops))
	for _, op := range ops {
		v, err := newValidator(op)
		if err != nil {
			problems = append(problems, err.Error())
			continue
		}
		vals[op.ID] = v
	}
	if len(problems) > 0 {
		sort.Strings(problems)
		return fmt.Errorf("httpapi: %s", strings.Join(problems, "; "))
	}
	for _, op := range ops {
		var h http.Handler = wrap(vals[op.ID], handlers[op.ID])
		if !op.Public && auth != nil {
			h = auth(h)
		}
		mux.Handle(op.Pattern(), h)
	}
	return nil
}

// wrap validates the request before the handler runs. A rejected request
// never reaches the handler.
func wrap(v *validator, h Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r, err := v.check(r)
		if err == nil {
			err = h(w, r)
		}
		if err != nil {
			WriteError(w, err)
		}
	})
}
