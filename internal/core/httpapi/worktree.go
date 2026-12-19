package httpapi

import (
	"context"
	"errors"
	"net/http"
	"path/filepath"

	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/worktree"
)

// WorktreeListQuery is the query of GET /api/worktree.
type WorktreeListQuery struct {
	Project string `json:"project,omitempty" jsonschema:"Project whose worktrees are listed; empty is the current project"`
}

// WorktreeCreateRequest is the body of POST /api/worktree.
type WorktreeCreateRequest struct {
	Branch string `json:"branch" jsonschema:"Branch of the worktree; a new branch starts at the commit the project folder has checked out"`
	// SessionID, when set, switches that session to the new worktree.
	SessionID string `json:"session_id,omitempty" jsonschema:"Session to switch to the new worktree"`
	// ProjectID is the project of the worktree; empty is the current project.
	// With session_id it must be the session's project.
	ProjectID string `json:"project_id,omitempty" jsonschema:"Project of the worktree; empty is the current project, or the project of session_id"`
}

// WorktreeRemoveRequest is the body of POST /api/worktree/remove.
type WorktreeRemoveRequest struct {
	Directory string `json:"directory" jsonschema:"Folder of the worktree"`
	Force     bool   `json:"force,omitempty" jsonschema:"Remove it even with uncommitted changes"`
	ProjectID string `json:"project_id,omitempty" jsonschema:"Project of the worktree; empty is the current project"`
}

// WorktreeFinishRequest is the body of POST /api/worktree/finish.
type WorktreeFinishRequest struct {
	Directory string `json:"directory" jsonschema:"Folder of the worktree"`
	Merge     bool   `json:"merge,omitempty" jsonschema:"Merge its branch into the branch of the project folder; false discards the changes and deletes the branch"`
	ProjectID string `json:"project_id,omitempty" jsonschema:"Project of the worktree; empty is the current project"`
}

// SessionDirectoryRequest is the body of PATCH /api/session/{id}/directory.
type SessionDirectoryRequest struct {
	Directory string `json:"directory" jsonschema:"Folder of a worktree of the project; empty switches back to the project folder"`
}

func init() {
	declare(
		contract.Op{ID: "worktree.list", Method: "GET", Path: "/api/worktree", Query: WorktreeListQuery{},
			Response: map[int]any{200: DataList[worktree.Worktree]{}}, Errors: []int{404, 409}},
		contract.Op{ID: "worktree.create", Method: "POST", Path: "/api/worktree", Request: WorktreeCreateRequest{},
			Response: map[int]any{201: worktree.Worktree{}}, Errors: []int{400, 404, 409}},
		contract.Op{ID: "worktree.remove", Method: "POST", Path: "/api/worktree/remove", Request: WorktreeRemoveRequest{},
			Response: map[int]any{204: nil}, Errors: []int{400, 404, 409}},
		contract.Op{ID: "worktree.finish", Method: "POST", Path: "/api/worktree/finish", Request: WorktreeFinishRequest{},
			Response: map[int]any{204: nil}, Errors: []int{400, 404, 409}},
		contract.Op{ID: "session.directory", Method: "PATCH", Path: "/api/session/{id}/directory", Request: SessionDirectoryRequest{},
			Response: map[int]any{200: SessionInfo{}}, Errors: []int{400, 404, 409}},
	)
}

// worktreeError maps the worktree errors to API errors.
func worktreeError(err error) error {
	switch {
	case errors.Is(err, worktree.ErrNotFound):
		return notFoundReason("worktree", err.Error())
	case errors.Is(err, worktree.ErrInvalidBranch):
		return invalid("body.branch", "invalid")
	case errors.Is(err, worktree.ErrDirty), errors.Is(err, worktree.ErrBranchInUse),
		errors.Is(err, worktree.ErrMainDirty), errors.Is(err, worktree.ErrNotRepo):
		return &codedError{code: CodeConflict, message: err.Error()}
	case err != nil:
		// A git failure (merge conflict, locked worktree) is a conflict.
		return &codedError{code: CodeConflict, message: err.Error()}
	}
	return nil
}

func (c *Core) worktrees() (*worktree.Manager, error) {
	if c.d.Worktrees == nil {
		return nil, notFoundReason("worktree", "worktrees are not available on this server")
	}
	return c.d.Worktrees, nil
}

// worktreesFor returns the worktree manager of a project: the server's own
// for the current project, otherwise one over the project's folder with its
// worktrees under WorktreeBase/<project id>. An unknown or closed project is 404.
func (c *Core) worktreesFor(ctx context.Context, projectID string) (*worktree.Manager, error) {
	if projectID == "" || projectID == c.d.ProjectID {
		return c.worktrees()
	}
	p, err := c.d.Store.GetProject(ctx, projectID)
	if err != nil {
		return nil, err
	}
	if c.d.WorktreeBase == "" {
		return nil, notFoundReason("worktree", "worktrees are not available on this server")
	}
	return &worktree.Manager{Root: p.Root, Dir: filepath.Join(c.d.WorktreeBase, p.ID)}, nil
}

// sessionProject is the project id of a session; empty is the current project.
func (c *Core) sessionProject(ctx context.Context, sessionID string) (string, error) {
	s, err := c.d.Store.GetSession(ctx, sessionID)
	if err != nil {
		return "", err
	}
	return s.ProjectID, nil
}

func (c *Core) worktreeList(w http.ResponseWriter, r *http.Request) error {
	q, err := DecodeQuery[WorktreeListQuery](r)
	if err != nil {
		return err
	}
	m, err := c.worktreesFor(r.Context(), q.Project)
	if err != nil {
		return err
	}
	items, err := m.List(r.Context())
	if err != nil {
		return worktreeError(err)
	}
	return ok(w, http.StatusOK, list(items))
}

func (c *Core) worktreeCreate(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[WorktreeCreateRequest](r)
	if err != nil {
		return err
	}
	projectID := req.ProjectID
	if req.SessionID != "" {
		sp, err := c.sessionProject(r.Context(), req.SessionID)
		if err != nil {
			return err
		}
		if projectID != "" && projectID != sp {
			return invalid("body.project_id", "differs from the project of the session")
		}
		projectID = sp
		if c.busy(req.SessionID) {
			return &codedError{code: CodeConflict, message: "the session is running a turn"}
		}
	}
	info, err := c.createWorktree(r.Context(), projectID, req.SessionID, req.Branch)
	if err != nil {
		return err
	}
	return ok(w, http.StatusCreated, info)
}

func (c *Core) worktreeRemove(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[WorktreeRemoveRequest](r)
	if err != nil {
		return err
	}
	if err := c.removeWorktree(r.Context(), req.ProjectID, req.Directory, func(m *worktree.Manager, dir string) error {
		return m.Remove(r.Context(), dir, req.Force)
	}); err != nil {
		return err
	}
	return noContent(w)
}

func (c *Core) worktreeFinish(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[WorktreeFinishRequest](r)
	if err != nil {
		return err
	}
	if err := c.removeWorktree(r.Context(), req.ProjectID, req.Directory, func(m *worktree.Manager, dir string) error {
		return m.Finish(r.Context(), dir, req.Merge)
	}); err != nil {
		return err
	}
	return noContent(w)
}

// removeWorktree runs end on the worktree at dir after checking that no
// session working in it runs a turn; afterwards those sessions work in the
// project folder again.
func (c *Core) removeWorktree(ctx context.Context, projectID, dir string, end func(*worktree.Manager, string) error) error {
	m, err := c.worktreesFor(ctx, projectID)
	if err != nil {
		return err
	}
	wt, err := m.Get(ctx, dir)
	if err != nil {
		return worktreeError(err)
	}
	users, err := c.sessionsIn(ctx, projectID, wt.Directory)
	if err != nil {
		return err
	}
	for _, id := range users {
		if c.busy(id) {
			return &codedError{code: CodeConflict, message: "a session working in the worktree is running a turn"}
		}
	}
	if err := end(m, wt.Directory); err != nil {
		return worktreeError(err)
	}
	for _, id := range users {
		if _, err := c.d.Store.SetSessionDirectory(ctx, id, ""); err != nil {
			return err
		}
	}
	return nil
}

// sessionsIn lists the sessions of the project that work in dir.
func (c *Core) sessionsIn(ctx context.Context, projectID, dir string) ([]string, error) {
	if projectID == "" {
		projectID = c.d.ProjectID
	}
	list, err := c.d.Store.ListSessions(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range list {
		if s.Directory != "" && filepath.Clean(s.Directory) == dir {
			out = append(out, s.ID)
		}
	}
	return out, nil
}

func (c *Core) sessionDirectory(w http.ResponseWriter, r *http.Request) error {
	req, err := DecodeBody[SessionDirectoryRequest](r)
	if err != nil {
		return err
	}
	id := r.PathValue("id")
	if _, err := c.d.Store.GetSession(r.Context(), id); err != nil {
		return err
	}
	if c.busy(id) {
		return &codedError{code: CodeConflict, message: "the session is running a turn"}
	}
	s, err := c.SwitchSession(r.Context(), id, req.Directory)
	if err != nil {
		return err
	}
	return ok(w, http.StatusOK, c.info(s))
}

// CreateWorktree creates a worktree on branch and, when sessionID is set,
// switches that session to it. The worktree tool calls it too.
func (c *Core) CreateWorktree(ctx context.Context, sessionID, branch string) (worktree.Worktree, error) {
	projectID := ""
	if sessionID != "" {
		var err error
		if projectID, err = c.sessionProject(ctx, sessionID); err != nil {
			return worktree.Worktree{}, err
		}
	}
	return c.createWorktree(ctx, projectID, sessionID, branch)
}

func (c *Core) createWorktree(ctx context.Context, projectID, sessionID, branch string) (worktree.Worktree, error) {
	m, err := c.worktreesFor(ctx, projectID)
	if err != nil {
		return worktree.Worktree{}, err
	}
	info, err := m.Create(ctx, branch)
	if err != nil {
		return worktree.Worktree{}, worktreeError(err)
	}
	if sessionID != "" {
		if _, err := c.d.Store.SetSessionDirectory(ctx, sessionID, info.Directory); err != nil {
			return worktree.Worktree{}, err
		}
	}
	return info, nil
}

// SwitchSession sets the folder a session works in: a worktree of the
// project, or "" for the project folder.
func (c *Core) SwitchSession(ctx context.Context, id, dir string) (session.Session, error) {
	if dir == "" {
		// "" is the session's own project folder; for another project that is its root.
		if s, err := c.d.Store.GetSession(ctx, id); err == nil && s.ProjectID != c.d.ProjectID {
			if p, err := c.d.Store.GetProject(ctx, s.ProjectID); err == nil {
				return c.d.Store.SetSessionDirectory(ctx, id, p.Root)
			}
		}
	}
	if dir != "" {
		projectID, err := c.sessionProject(ctx, id)
		if err != nil {
			return session.Session{}, err
		}
		m, err := c.worktreesFor(ctx, projectID)
		if err != nil {
			return session.Session{}, err
		}
		wt, err := m.Get(ctx, dir)
		if err != nil {
			return session.Session{}, worktreeError(err)
		}
		dir = wt.Directory
	}
	return c.d.Store.SetSessionDirectory(ctx, id, dir)
}

// LeaveWorktree switches a session back to the project folder and removes
// the worktree it worked in. The worktree tool calls it.
func (c *Core) LeaveWorktree(ctx context.Context, id string, force bool) (string, error) {
	s, err := c.d.Store.GetSession(ctx, id)
	if err != nil {
		return "", err
	}
	if s.Directory == "" {
		return "", invalid("session", "the session does not work in a worktree")
	}
	m, err := c.worktreesFor(ctx, s.ProjectID)
	if err != nil {
		return "", err
	}
	dir := s.Directory
	if err := m.Remove(ctx, dir, force); err != nil {
		return "", worktreeError(err)
	}
	others, err := c.sessionsIn(ctx, s.ProjectID, filepath.Clean(dir))
	if err != nil {
		return "", err
	}
	for _, o := range append(others, id) {
		if _, err := c.d.Store.SetSessionDirectory(ctx, o, ""); err != nil {
			return "", err
		}
	}
	return dir, nil
}
