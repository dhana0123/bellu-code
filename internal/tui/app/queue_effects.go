package app

import (
	"context"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
)

// queueManager is the part of the Core client that moves and cancels inbox
// items (Requirements 21.55 and 21.56).
type queueManager interface {
	InboxMove(ctx context.Context, sessionID, itemID, dir string) (api.InboxItem, error)
	InboxCancel(ctx context.Context, sessionID, itemID string) error
}

func registerQueueEffects(r *Runner, e *PanelEffects) {
	r.Custom[panels.EffQueueMove] = e.queueMove
	r.Custom[panels.EffQueueCancel] = e.queueCancel
}

// queueMove runs EffQueueMove: PATCH the item, then read the list as the Core
// returns it.
func (e *PanelEffects) queueMove(ctx context.Context, eff store.Effect) []any {
	return e.queueCall(ctx, eff, panels.QueueOpMove, func(cctx context.Context, m queueManager) error {
		_, err := m.InboxMove(cctx, eff.Args["session_id"], eff.Args["item_id"], eff.Args["dir"])
		return err
	})
}

// queueCancel runs EffQueueCancel: DELETE the item.
func (e *PanelEffects) queueCancel(ctx context.Context, eff store.Effect) []any {
	return e.queueCall(ctx, eff, panels.QueueOpCancel, func(cctx context.Context, m queueManager) error {
		return m.InboxCancel(cctx, eff.Args["session_id"], eff.Args["item_id"])
	})
}

func (e *PanelEffects) queueCall(ctx context.Context, eff store.Effect, op string, do func(context.Context, queueManager) error) []any {
	sid, id := eff.Args["session_id"], eff.Args["item_id"]
	res := panels.QueueResult{SessionID: sid, ItemID: id, Op: op}
	fail := func(text string) []any {
		res.Err = text
		return []any{res, dialogs.ToastReq{Level: store.ToastError, Text: text}}
	}
	m, ok := e.API.(queueManager)
	if !ok {
		return fail("managing the queue is not available in this build")
	}
	cctx, cancel := context.WithTimeout(ctx, PanelCallTimeout)
	defer cancel()
	if err := do(cctx, m); err != nil {
		if ctx.Err() != nil {
			return nil
		}
		text := dialogs.Redact(err.Error())
		if !api.IsConflict(err) {
			return fail(text)
		}
		// The Core already sent the item: show the list as it is now.
		res.Sent = true
		if items, lerr := e.API.Inbox(cctx, sid); lerr == nil {
			res.Items, res.HasItems = items, true
		}
		res.Err = text
		return []any{res, dialogs.ToastReq{Level: store.ToastError, Text: text}}
	}
	if op == panels.QueueOpCancel {
		return []any{res}
	}
	items, err := e.API.Inbox(cctx, sid)
	if err != nil {
		if ctx.Err() != nil {
			return nil
		}
		return fail(dialogs.Redact(err.Error()))
	}
	res.Items, res.HasItems = items, true
	return []any{res}
}
