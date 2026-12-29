package session

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/store"
)

func extEnv(r *rig) app.Env {
	res, _ := keys.Resolve(keys.Defaults(), nil)
	return app.Env{State: r.h.State(), Keys: res, Composer: r.h.Model().Composer(), Input: r.h.Model().Input()}
}

func TestClearKeyEmptiesComposerAndUndoRestoresIt(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hi"))
	r.typ("draft one")
	in := r.h.Model().Input()
	_ = in.InsertChip(composer.Chip{Kind: composer.ChipAttachment, Label: "a.png", Ref: "r1", Mime: "image/png"})
	r.h.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}) // clear
	if in.Text() != "" || len(in.Chips()) != 0 {
		t.Fatalf("not cleared: %q", in.Display())
	}
	r.h.Send(tea.KeyPressMsg{Code: '-', Mod: tea.ModCtrl}) // undo
	if in.Expand() != "draft one" || len(in.Chips()) != 1 {
		t.Fatalf("undo gave %q chips %v", in.Expand(), in.Chips())
	}
}

func TestQueueKeySendsDeliveryQueueWhileBusy(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hi"))
	r.typ("next step")
	busy(r)
	out, ok := r.v.Action(extEnv(r), keys.ActComposerQueue)
	if !ok || len(out.Effects) != 1 || out.Effects[0].Kind != app.EffSessionSubmit || out.Effects[0].Args["delivery"] != "queue" {
		t.Fatalf("queue key: %+v ok %v", out, ok)
	}
	// The submit key in the same state uses the delivery of Requirement 5.14.
	out, _ = r.v.Action(extEnv(r), keys.ActSubmit)
	if len(out.Effects) != 1 || out.Effects[0].Args["delivery"] != "queue" || out.Effects[0].Args["text"] != "next step" {
		t.Fatalf("submit key: %+v", out)
	}
}

func TestQueueKeyWhileIdleIsANormalPrompt(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hi"))
	r.typ("do it")
	out, ok := r.v.Action(extEnv(r), keys.ActComposerQueue)
	if !ok || len(out.Effects) != 1 || out.Effects[0].Args["text"] != "do it" {
		t.Fatalf("%+v", out)
	}
	if d, has := out.Effects[0].Args["delivery"]; has {
		t.Fatalf("idle prompt carries delivery %q", d)
	}
	// An empty composer sends nothing.
	r.h.Send(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}) // clear
	out, _ = r.v.Action(extEnv(r), keys.ActComposerQueue)
	if len(out.Effects) != 0 {
		t.Fatalf("empty composer queued: %+v", out)
	}
}

func TestQueueKeyIsLeaderReturn(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hi"))
	r.typ("via keys")
	busy(r)
	r.h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	r.h.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(r.api.prompts) != 1 || r.api.prompts[0] != "via keys" {
		t.Fatalf("prompts %v", r.api.prompts)
	}
}

func TestSubmitWithPendingAttachmentUploadsFirst(t *testing.T) {
	r := newRig(t, 100, 24, textMsg("m1", "s1", "user", 1, "hi"))
	in := r.h.Model().Input()
	_ = in.InsertPending(composer.PendingAttachment{ID: "p1", Name: "a.txt", Mime: "text/plain", Path: "/x/a.txt"})
	r.typ("with file")
	out, _ := r.v.Action(extEnv(r), keys.ActSubmit)
	if len(out.Effects) != 1 || out.Effects[0].Kind != "composer_upload_pending" || out.Effects[0].Args["resubmit"] != "1" || out.Effects[0].Args["session_id"] != "s1" {
		t.Fatalf("%+v", out)
	}
	if len(r.api.prompts) != 0 {
		t.Fatal("prompt sent before the upload")
	}
	_ = store.ToastError
}

func TestPromptFooterShowsAgentModelAndContext(t *testing.T) {
	r := newRigPrefs(t, 100, 24, map[string]any{prefs.KeySessionHeader: true}, textMsg("m1", "s1", "user", 1, "hi"))
	r.want(t, "Secure Build", "Default · Model One", "# Work", "500", "50%") // the usage is in the title row
}
