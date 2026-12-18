package main

import (
	"context"
	"errors"

	"github.com/dhana0123/bellu-code/internal/core/httpapi"
	"github.com/dhana0123/bellu-code/internal/core/permission"
	"github.com/dhana0123/bellu-code/internal/core/session"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// coreHost gives the schedule and artifact tools the HTTP core's actions.
// core is set once the core exists, before any turn runs.
type coreHost struct{ core *httpapi.Core }

var errCoreNotReady = errors.New("the server is not ready")

var (
	_ tool.ScheduleHost = (*coreHost)(nil)
	_ tool.ArtifactHost = (*coreHost)(nil)
)

func (h *coreHost) CreateSchedule(ctx context.Context, sessionID string, in session.Schedule) (session.Schedule, error) {
	if h.core == nil {
		return session.Schedule{}, errCoreNotReady
	}
	return h.core.CreateSchedule(ctx, sessionID, in)
}

func (h *coreHost) ListSchedules(ctx context.Context, sessionID string) ([]session.Schedule, error) {
	if h.core == nil {
		return nil, errCoreNotReady
	}
	return h.core.ListSchedules(ctx, sessionID)
}

func (h *coreHost) SetScheduleActive(ctx context.Context, sessionID, id string, active bool) (session.Schedule, error) {
	if h.core == nil {
		return session.Schedule{}, errCoreNotReady
	}
	return h.core.SetScheduleActive(ctx, sessionID, id, active)
}

func (h *coreHost) DeleteSchedule(ctx context.Context, sessionID, id string) error {
	if h.core == nil {
		return errCoreNotReady
	}
	return h.core.DeleteSchedule(ctx, sessionID, id)
}

func (h *coreHost) CreateArtifact(ctx context.Context, sessionID string, in tool.ArtifactInput) (session.Artifact, error) {
	if h.core == nil {
		return session.Artifact{}, errCoreNotReady
	}
	return h.core.CreateArtifact(ctx, sessionID, in)
}

func (h *coreHost) UpdateArtifact(ctx context.Context, sessionID, id string, ch tool.ArtifactChange) (session.Artifact, error) {
	if h.core == nil {
		return session.Artifact{}, errCoreNotReady
	}
	return h.core.UpdateArtifact(ctx, sessionID, id, ch)
}

func (h *coreHost) ListArtifacts(ctx context.Context, sessionID string) ([]session.Artifact, error) {
	if h.core == nil {
		return nil, errCoreNotReady
	}
	return h.core.ListArtifacts(ctx, sessionID)
}

func (h *coreHost) ReadArtifact(ctx context.Context, sessionID, id, path string) (string, bool, error) {
	if h.core == nil {
		return "", false, errCoreNotReady
	}
	return h.core.ReadArtifact(ctx, sessionID, id, path)
}

// externalTools joins the tools of MCP servers and plugins. A plugin tool
// whose name an MCP tool already has is dropped.
func externalTools(sets ...[]tool.Tool) []tool.Tool {
	seen := map[string]bool{}
	var out []tool.Tool
	for _, set := range sets {
		for _, t := range set {
			if !seen[t.Name()] {
				seen[t.Name()] = true
				out = append(out, t)
			}
		}
	}
	return out
}

// pluginAsker answers permission/ask requests of plugins with the
// permission manager, under the key <plugin>_<action> of the session's
// project. Rules may allow or deny the key like a tool name; otherwise the
// user is asked in the session.
type pluginAsker struct {
	store *session.Store
	perms *permission.Manager
}

func (a pluginAsker) Ask(ctx context.Context, sessionID, key, target string, save []string) (string, string, error) {
	sess, err := a.store.GetSession(ctx, sessionID)
	if err != nil {
		return "", "", err
	}
	v := a.perms.CheckVerdict(ctx, permission.Check{SessionID: sessionID, ProjectID: sess.ProjectID, Tool: key, Target: target, Save: save})
	switch v.Decision {
	case permission.Allowed:
		return "allow", "", nil
	case permission.Denied:
		return "deny", "", nil
	}
	return "reject", v.Feedback, nil
}
