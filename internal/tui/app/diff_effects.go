package app

import (
	"context"
	"strconv"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// DiffAPI is the part of *api.Client the Diff_Viewer effect uses.
type DiffAPI interface {
	DiffTurn(ctx context.Context, sessionID, messageID string) ([]wire.FileChange, error)
}

// RegisterDiffEffects adds the load effect of the Diff_Viewer to r.Custom. The
// answer is a panels.DiffLoaded or panels.DiffFailed message.
func RegisterDiffEffects(r *Runner, a DiffAPI) {
	if r.Custom == nil {
		r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	r.Custom[panels.EffDiffLoad] = func(ctx context.Context, e store.Effect) []any {
		args := e.Args
		src := panels.SourceSession
		if args["source"] == panels.SourceLastTurn.Key() {
			src = panels.SourceLastTurn
		}
		req, _ := strconv.Atoi(args["req"])
		cctx, cancel := context.WithTimeout(ctx, PanelCallTimeout)
		defer cancel()
		files, err := a.DiffTurn(cctx, args["session_id"], args["message_id"])
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return []any{panels.DiffFailed{Session: args["session_id"], Source: src, Req: req, Err: dialogs.Redact(err.Error())}}
		}
		return []any{panels.DiffLoaded{Session: args["session_id"], Source: src, Req: req, Files: files}}
	}
}
