package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/agent"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

// RecoveredSession is the result of crash recovery for one session.
type RecoveredSession struct {
	SessionID string
	agent.Recovered
	Err error
}

// Recover resumes, at server start and before the routes are mounted, every
// session whose claim has had no heartbeat for session.ClaimStale: it takes
// the claim over, adds the synthetic restart message and runs the turn on
// with the session's agent and model. A turn resumed session.MaxResumes
// times is failed instead. Sessions with a fresh claim are not touched. It
// needs Deps.Runner.Instance; without it nothing is recovered.
func (c *Core) Recover(ctx context.Context) ([]RecoveredSession, error) {
	if c.d.Runner.Instance == "" || c.d.Store == nil {
		return nil, nil
	}
	orphans, err := c.d.Store.Orphans(ctx, time.Now())
	if err != nil {
		return nil, err
	}
	out := make([]RecoveredSession, 0, len(orphans))
	for _, cl := range orphans {
		if c.d.Subagents != nil && c.d.Subagents.IsBackground(ctx, cl.SessionID) {
			continue // the subagent host resumes it and reports to the parent
		}
		res := RecoveredSession{SessionID: cl.SessionID}
		res.Recovered, res.Err = c.recoverOne(ctx, cl.SessionID)
		if errors.Is(res.Err, session.ErrNotFound) || errors.Is(res.Err, session.ErrClaimed) {
			continue // deleted, or renewed meanwhile by its live owner
		}
		out = append(out, res)
	}
	return out, nil
}

func (c *Core) recoverOne(ctx context.Context, id string) (agent.Recovered, error) {
	sess, err := c.d.Store.GetSession(ctx, id)
	if err != nil {
		return agent.Recovered{}, err
	}
	cfg := c.cfg()
	ag, err := agent.Resolve(cfg, sess.Agent)
	if err != nil {
		// The agent was removed from the config: go on with the default.
		if ag, err = agent.Resolve(cfg, session.DefaultAgent); err != nil {
			return agent.Recovered{}, err
		}
	}
	in := agent.PromptInput{Agent: ag, Resolve: agent.TurnResolve(c.resolver(), c.d.Store, id, ag.Model)}
	return c.runner(id).Recover(ctx, in)
}

// Shutdown is the graceful stop of the session runners: running turns are
// aborted and their claims kept, so the next start resumes them. It waits
// for the turns to end, at most until ctx is done.
func (c *Core) Shutdown(ctx context.Context) error {
	c.mu.Lock()
	runners := make([]*agent.Runner, 0, len(c.runners))
	for _, r := range c.runners {
		runners = append(runners, r)
	}
	c.mu.Unlock()
	var first error
	for _, r := range runners {
		if err := r.Shutdown(ctx); err != nil && first == nil {
			first = err
		}
	}
	return first
}
