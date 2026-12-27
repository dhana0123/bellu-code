package app

import (
	"context"
	"encoding/base64"
	"os"
	"strconv"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

// Dialog kinds of the extended dialogs (Requirement 20). Image preview and the
// MCP list are opened by kind; the others are also bound to actions.
const (
	DialogJump         = dialogs.KindJump
	DialogSubagents    = dialogs.KindSubagents
	DialogStash        = dialogs.KindStash
	DialogErrorDetails = dialogs.KindErrorDetails
	DialogImage        = dialogs.KindImage
	DialogMCP          = dialogs.KindMCP
)

// JumpToMessage is offered to the message views when the user picks a message
// in the jump dialog. The Session_View scrolls the Timeline to the message.
type JumpToMessage struct{ SessionID, MessageID string }

func init() {
	// Actions the root opens as dialogs, next to the core dialogs.
	rootDialogs[keys.ActJumpMessage] = DialogJump
	rootDialogs[keys.ActSubagentPicker] = DialogSubagents
	rootDialogs[keys.ActStashList] = DialogStash
	rootDialogs[keys.ActErrorDetails] = DialogErrorDetails
	rootDialogs[keys.ActProviderConnect] = DialogProvider
	rootDialogs[keys.ActMCPList] = DialogMCP
}

// ExtendedAPI is the part of *api.Client the extended dialogs use.
type ExtendedAPI interface {
	MCP(ctx context.Context) ([]api.MCPStatus, error)
	File(ctx context.Context, sessionID, path string) (api.FileContent, error)
}

var _ ExtendedAPI = (*api.Client)(nil)

// ExtendedDialogs configures RegisterExtendedDialogs.
type ExtendedDialogs struct {
	// API loads the MCP list and image files; nil disables both.
	API ExtendedAPI
	// Stash is the stash storage; nil makes the stash list report it is
	// unavailable.
	Stash dialogs.StashSource
	// NoColor reports whether NO_COLOR is set; nil reads the environment.
	NoColor func() bool
}

func (o ExtendedDialogs) noColor() bool {
	if o.NoColor != nil {
		return o.NoColor()
	}
	return os.Getenv("NO_COLOR") != ""
}

func sessionOf(env Env, d store.DialogState) string {
	if id := d.Args["session_id"]; id != "" {
		return id
	}
	return env.State.Route.SessionID
}

// RegisterExtendedDialogs registers the jump, subagent, stash, error details,
// image and MCP dialogs in reg and the effects they need in r.Custom.
func RegisterExtendedDialogs(reg *Registry, r *Runner, o ExtendedDialogs) {
	reg.Dialog(DialogJump, func(env Env, d store.DialogState) *DialogEntry {
		id := sessionOf(env, d)
		if id == "" {
			return nil
		}
		return &DialogEntry{Dialog: dialogs.NewJumpDialog(id, dialogs.JumpRows(env.State, id), env.Now),
			Done: func(_ Env, res dialogs.Result) Outcome {
				if j, ok := res.Value.(dialogs.Jump); ok && res.Accepted {
					return Outcome{Msgs: []any{JumpToMessage{SessionID: j.SessionID, MessageID: j.MessageID}}}
				}
				return Outcome{}
			}}
	})
	reg.Dialog(DialogSubagents, func(env Env, d store.DialogState) *DialogEntry {
		id := sessionOf(env, d)
		if id == "" {
			return nil
		}
		return &DialogEntry{Dialog: dialogs.NewSubagentDialog(env.State, id, env.Now),
			Done: func(_ Env, res dialogs.Result) Outcome {
				if p, ok := res.Value.(dialogs.SessionPick); ok && res.Accepted && p.ID != id {
					return Outcome{Msgs: []any{store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: p.ID}}}}
				}
				return Outcome{}
			}}
	})
	reg.Dialog(DialogStash, func(env Env, _ store.DialogState) *DialogEntry {
		if o.Stash == nil {
			return &DialogEntry{Dialog: dialogs.NewAlert("Stash", "The stash is not available.")}
		}
		return &DialogEntry{Dialog: dialogs.NewStashDialog(o.Stash), Done: func(env Env, res dialogs.Result) Outcome {
			s, ok := res.Value.(dialogs.StashRestore)
			if !ok || !res.Accepted {
				return Outcome{}
			}
			if env.Composer != nil {
				env.Composer.SetText(s.Entry.Text)
			}
			return Outcome{}
		}}
	})
	reg.Dialog(DialogErrorDetails, func(env Env, d store.DialogState) *DialogEntry {
		text := d.Args["text"]
		if text == "" {
			text = dialogs.ErrorText(env.State, sessionOf(env, d))
		}
		if text == "" {
			return &DialogEntry{Dialog: dialogs.NewAlert("Error details", "This session has no errors.")}
		}
		return &DialogEntry{Dialog: dialogs.NewErrorDetails(text)}
	})
	reg.Dialog(DialogImage, func(env Env, d store.DialogState) *DialogEntry {
		id := sessionOf(env, d)
		return &DialogEntry{Dialog: dialogs.NewImagePreview(id, dialogs.ImageItems(env.State, id, d.Args["message_id"]), o.noColor())}
	})
	reg.Dialog(DialogMCP, func(env Env, d store.DialogState) *DialogEntry {
		l := dialogs.NewMCPListFor(env.State)
		if name := d.Args["select"]; name != "" {
			l.Select(name) // opened from a sidebar row (Requirement 21.160)
		}
		return &DialogEntry{Dialog: l}
	})
	if r == nil {
		return
	}
	if r.Custom == nil {
		r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	r.Custom[EffStashPush] = func(_ context.Context, e store.Effect) []any {
		sink, ok := o.Stash.(stashSink)
		text := e.Args["text"]
		return []any{StashPushed{Text: text, OK: ok && sink.StashPush(statefiles.StashEntry{Text: text, At: time.Now()})}}
	}
	r.Custom[EffStashPop] = func(_ context.Context, _ store.Effect) []any {
		src, ok := o.Stash.(dialogs.StashSource)
		if !ok || src == nil {
			return []any{StashPopped{}}
		}
		e, got := src.StashTake(0)
		return []any{StashPopped{Text: e.Text, OK: got}}
	}
	r.Custom[dialogs.EffLoadMCP] = func(ctx context.Context, _ store.Effect) []any {
		if o.API == nil {
			return []any{dialogs.MCPLoaded{Err: "Core connection unavailable"}}
		}
		list, err := o.API.MCP(ctx)
		if err != nil {
			return []any{dialogs.MCPLoaded{Err: coreErr(err).Error()}}
		}
		out := make([]dialogs.MCPServer, 0, len(list))
		for _, s := range list {
			out = append(out, dialogs.MCPServer{Name: s.Name, Status: s.Status, Tools: s.Tools, Error: s.Error, Auth: s.Auth})
		}
		return []any{dialogs.MCPLoaded{Servers: out}}
	}
	r.Custom[dialogs.EffLoadImage] = func(ctx context.Context, e store.Effect) []any {
		idx, _ := strconv.Atoi(e.Args["index"])
		return []any{loadImage(ctx, o.API, e.Args["session_id"], e.Args["ref"], idx)}
	}
}

// loadImage fetches an image through the Core file endpoint and falls back to
// a local path, which marks the result partial.
func loadImage(ctx context.Context, a ExtendedAPI, sessionID, ref string, idx int) dialogs.ImageLoaded {
	res := dialogs.ImageLoaded{Index: idx}
	if a != nil {
		if fc, err := a.File(ctx, sessionID, ref); err == nil && fc.Binary {
			if b, err := base64.StdEncoding.DecodeString(fc.Content); err == nil && len(b) > 0 {
				res.Data = b
				return res
			}
		} else if err != nil {
			res.Err = coreErr(err).Error()
		}
	}
	res.Partial = true
	if b, err := dialogs.LoadLocalImage(ref); err == nil {
		res.Data, res.Err = b, ""
	} else if res.Err == "" {
		res.Err = "file not found"
	}
	return res
}
