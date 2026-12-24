package httpapi

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/shell"
)

// ShellOutput is the response of GET /api/shell/{id}/output.
type ShellOutput struct {
	Output    string `json:"output"`
	Cursor    int64  `json:"cursor" jsonschema:"Byte offset to pass as cursor to read the next page"`
	Size      int64  `json:"size" jsonschema:"Bytes of output written so far"`
	Truncated bool   `json:"truncated" jsonschema:"True when output before the requested cursor was dropped"`
}

// ShellOutputQuery pages GET /api/shell/{id}/output. The handler validates
// the values itself and answers 400 for a bad cursor or limit.
type ShellOutputQuery struct {
	Cursor int64 `json:"cursor,omitempty" jsonschema:"Byte offset to read from; non-negative. Defaults to the start of the retained output"`
	Limit  int   `json:"limit,omitempty" jsonschema:"Maximum bytes to return; at least 1, clamped to 256 KiB"`
}

func init() {
	declare(
		contract.Op{ID: "shell.list", Method: "GET", Path: "/api/shell",
			Response: map[int]any{200: DataList[ShellEventData]{}}, Errors: []int{404}},
		contract.Op{ID: "shell.get", Method: "GET", Path: "/api/shell/{id}",
			Response: map[int]any{200: ShellEventData{}}, Errors: []int{404}},
		contract.Op{ID: "shell.output", Method: "GET", Path: "/api/shell/{id}/output", Query: ShellOutputQuery{},
			Response: map[int]any{200: ShellOutput{}}, Errors: []int{400, 404}},
		contract.Op{ID: "shell.kill", Method: "POST", Path: "/api/shell/{id}/kill",
			Response: map[int]any{204: nil}, Errors: []int{404}},
	)
}

func shellData(i shell.Info) ShellEventData {
	d := ShellEventData{ID: i.ID, PID: i.PID, Command: i.Command, Workdir: i.Workdir,
		SessionID: i.SessionID, Status: string(i.Status), ExitCode: i.ExitCode,
		Started: i.Started.UnixMilli(), Size: i.Size}
	if i.Ended != nil {
		e := i.Ended.UnixMilli()
		d.Ended = &e
	}
	return d
}

// shellAccess loads a shell and checks its session through Store.GetSession.
// An unknown shell and one of an inaccessible session give the same error.
func (c *Core) shellAccess(r *http.Request) (shell.Info, error) {
	if c.d.Shells == nil {
		return shell.Info{}, notFound("shell")
	}
	info, err := c.d.Shells.Get(r.PathValue("id"))
	if err != nil {
		if errors.Is(err, shell.ErrNotFound) {
			return shell.Info{}, notFound("shell")
		}
		return shell.Info{}, err
	}
	if _, err := c.d.Store.GetSession(r.Context(), info.SessionID); err != nil {
		if errors.Is(err, session.ErrNotFound) {
			return shell.Info{}, notFound("shell")
		}
		return shell.Info{}, err
	}
	return info, nil
}

// shellList lists the shells of accessible sessions, or of one session.
func (c *Core) shellList(w http.ResponseWriter, r *http.Request) error {
	want := r.URL.Query().Get("session")
	var out []ShellEventData
	if c.d.Shells != nil {
		allowed := map[string]bool{}
		for _, info := range c.d.Shells.List(want) {
			ok, seen := allowed[info.SessionID]
			if !seen {
				_, err := c.d.Store.GetSession(r.Context(), info.SessionID)
				switch {
				case err == nil:
					ok = true
				case errors.Is(err, session.ErrNotFound):
				default:
					return err
				}
				allowed[info.SessionID] = ok
			}
			if ok {
				out = append(out, shellData(info))
			}
		}
	}
	return ok(w, http.StatusOK, list(out))
}

func (c *Core) shellGet(w http.ResponseWriter, r *http.Request) error {
	info, err := c.shellAccess(r)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, shellData(info))
}

// shellOutput returns a page of output. cursor is a non-negative byte
// offset; limit is at least 1 and is clamped to shell.ReadLimit.
func (c *Core) shellOutput(w http.ResponseWriter, r *http.Request) error {
	q := r.URL.Query()
	var cursor *int64
	if v := q.Get("cursor"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			return invalid("cursor", "must be a non-negative integer")
		}
		cursor = &n
	}
	limit := shell.ReadLimit
	if v := q.Get("limit"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 1 {
			return invalid("limit", "must be an integer of at least 1")
		}
		limit = int(min(n, int64(shell.ReadLimit)))
	}
	info, err := c.shellAccess(r)
	if err != nil {
		return err
	}
	page, err := c.d.Shells.Output(info.ID, cursor, limit)
	if err != nil {
		if errors.Is(err, shell.ErrNotFound) {
			return notFound("shell")
		}
		return err
	}
	return ok(w, http.StatusOK, ShellOutput(page))
}

func (c *Core) shellKill(w http.ResponseWriter, r *http.Request) error {
	info, err := c.shellAccess(r)
	if err != nil {
		return err
	}
	if err := c.d.Shells.Kill(info.ID); err != nil {
		if errors.Is(err, shell.ErrNotFound) {
			return notFound("shell")
		}
		return err
	}
	return noContent(w)
}
