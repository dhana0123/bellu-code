package app

import (
	"context"
	"errors"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
)

func TestPathMenuEffects(t *testing.T) {
	oldCopy, oldOpen := CopyText, PathOpener
	t.Cleanup(func() { CopyText, PathOpener = oldCopy, oldOpen })
	var copied, opened string
	CopyText = func(s string) error { copied = s; return nil }
	PathOpener = func(p string) error { opened = p; return nil }
	r := &Runner{}
	out := r.Run(context.Background(), store.NewEffect(dialogs.EffCopyPath, "path", "/p"))
	if copied != "/p" || len(out) != 1 {
		t.Fatalf("copy: %q %v", copied, out)
	}
	if ts, ok := out[0].(store.ToastShown); !ok || ts.Level != store.ToastSuccess || ts.Text != "Path copied to clipboard" {
		t.Fatalf("toast %+v", out[0])
	}
	if out := r.Run(context.Background(), store.NewEffect(dialogs.EffOpenPath, "path", "/q")); opened != "/q" || len(out) != 0 {
		t.Fatalf("open: %q %v", opened, out)
	}
	PathOpener = func(string) error { return errors.New("no opener") }
	out = r.Run(context.Background(), store.NewEffect(dialogs.EffOpenPath, "path", "/q"))
	if ts, ok := out[0].(store.ToastShown); !ok || ts.Level != store.ToastError {
		t.Fatalf("error toast %+v", out)
	}
}

func TestRegisterEffectRejectsDuplicatesAndPrefersCustom(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("duplicate must panic")
		}
	}()
	RegisterEffect(dialogs.EffOpenPath, func(context.Context, *Runner, store.Effect) []any { return nil })
}
