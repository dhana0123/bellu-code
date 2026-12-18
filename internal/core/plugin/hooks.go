package plugin

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/hook"
)

// Register adds one handler per plugin hook point to r. Each handler asks
// the running plugins that subscribed to the point, in name order; a later
// plugin sees the changes of an earlier one.
func (m *Manager) Register(r *hook.Runner) {
	r.Register(hook.Prompt, m.handler(PointPrompt))
	r.Register(hook.ToolBefore, m.handler(PointToolBefore))
	r.Register(hook.ToolAfter, m.handler(PointToolAfter))
	r.Register(hook.PermissionEvaluate, m.handler(PointPermission))
	r.Register(hook.SessionIdle, m.handler(PointIdle))
	r.Register(hook.Retry, m.handler(PointRetry))
	r.Register(hook.ShellBefore, m.handler(PointShell))
	r.Register(hook.Context, m.handler(PointContext))
}

func (m *Manager) handler(point string) hook.Handler {
	return func(ctx context.Context, ev *hook.Event) error {
		var errs []error
		for _, s := range m.subscribers(point) {
			if err := m.fire(ctx, s, point, ev); err != nil {
				if point == PointToolBefore {
					return err // the first rejection stops the call
				}
				errs = append(errs, err)
			}
		}
		return errors.Join(errs...)
	}
}

func (m *Manager) fire(ctx context.Context, s namedConn, point string, ev *hook.Event) error {
	in := HookEvent{Point: point, SessionID: ev.SessionID, Agent: ev.Agent, Tool: ev.Tool, CallID: ev.CallID,
		Input: ev.Input, Output: ev.Output, Target: ev.Target}
	if ev.Effect != nil {
		in.Effect = *ev.Effect
	}
	if ev.Prompt != nil {
		in.Text, in.Delivery = ev.Prompt.Text, ev.Prompt.Delivery
	}
	if ev.Idle != nil {
		in.Outcome = ev.Idle.Outcome
	}
	if ev.Retry != nil {
		in.Attempt, in.DelayMS = ev.Retry.Attempt, ev.Retry.Delay.Milliseconds()
		if ev.Retry.Err != nil {
			in.Error = ev.Retry.Err.Error()
		}
	}
	if ev.Shell != nil {
		in.Command, in.Dir, in.Env = ev.Shell.Command, ev.Shell.Dir, ev.Shell.Env
	}
	if ev.Context != nil {
		in.Model, in.System = ev.Context.Model, ev.Context.System
		for _, t := range ev.Context.Tools {
			if !t.Remove {
				in.Tools = append(in.Tools, ContextTool{Name: t.Name, Description: t.Description})
			}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, HookTimeout)
	defer cancel()
	var out HookResult
	if err := s.c.Call(ctx, "hook/fire", in, &out); err != nil {
		return fmt.Errorf("plugin %s at %s: %w", s.name, point, err)
	}
	switch point {
	case PointToolBefore:
		if len(out.Input) > 0 {
			ev.Input = out.Input
		}
	case PointToolAfter:
		if out.Output != nil && ev.Output != nil {
			*ev.Output = *out.Output
		}
	case PointPermission:
		if out.Effect != "" && ev.Effect != nil {
			*ev.Effect = out.Effect
		}
	case PointPrompt:
		if ev.Prompt != nil {
			if out.Text != nil {
				ev.Prompt.Text = *out.Text
			}
			if out.Delivery != "" {
				ev.Prompt.Delivery = out.Delivery
			}
		}
	case PointRetry:
		if ev.Retry != nil {
			if out.Cancel {
				ev.Retry.Cancel = true
			}
			if out.DelayMS != nil {
				ev.Retry.Delay = time.Duration(*out.DelayMS) * time.Millisecond
			}
		}
	case PointShell:
		if ev.Shell != nil {
			if out.Dir != nil {
				ev.Shell.Dir = *out.Dir
			}
			if len(out.Env) > 0 && ev.Shell.Env == nil {
				ev.Shell.Env = map[string]string{}
			}
			for k, v := range out.Env {
				if v == nil {
					delete(ev.Shell.Env, k)
				} else {
					ev.Shell.Env[k] = *v
				}
			}
		}
	case PointContext:
		if c := ev.Context; c != nil {
			if out.System != nil {
				c.System = out.System
			}
			c.System = append(c.System, out.SystemAppend...)
			for i := range c.Tools {
				if e, ok := out.ToolEdits[c.Tools[i].Name]; ok {
					if e.Remove {
						c.Tools[i].Remove = true
					} else if e.Description != nil {
						c.Tools[i].Description = *e.Description
					}
				}
			}
		}
	case PointIdle:
		if ev.Idle != nil {
			for _, a := range out.Add {
				if a.Text != "" {
					ev.Idle.Add = append(ev.Idle.Add, hook.IdlePrompt{Text: a.Text, Delivery: a.Delivery})
				}
			}
		}
	}
	if out.Error != "" {
		return fmt.Errorf("plugin %s: %s", s.name, out.Error)
	}
	return nil
}
