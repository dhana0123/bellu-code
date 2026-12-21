package session_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/dhana0123/bellu-code/internal/core/session"
)

func TestSetupStateDefaultsAndReadsDoNotWrite(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bellu.db")
	db, err := session.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st := session.NewStore(db, nil)
	got, err := st.SetupState(ctx)
	if err != nil || got != (session.SetupState{}) {
		t.Fatalf("default = %+v %v", got, err)
	}
	for i := 0; i < 3; i++ {
		if _, err := st.SetupState(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM setup_state WHERE id=1 AND intel_skipped=0 AND finished_at IS NULL AND dismissed_at IS NULL`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("row changed by reads: %d %v", n, err)
	}
}

func TestSetupChoicesPersistAcrossReopen(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "bellu.db")
	st := ruleStore(t, path)
	if s, err := st.SkipIntel(ctx); err != nil || !s.IntelSkipped {
		t.Fatalf("skip = %+v %v", s, err)
	}
	fin, err := st.Finish(ctx)
	if err != nil || fin.FinishedAt == 0 {
		t.Fatalf("finish = %+v %v", fin, err)
	}
	dis, err := st.Dismiss(ctx)
	if err != nil || dis.DismissedAt == 0 {
		t.Fatalf("dismiss = %+v %v", dis, err)
	}
	again, err := st.Finish(ctx)
	if err != nil || again.FinishedAt != fin.FinishedAt {
		t.Fatalf("repeat finish moved time: %+v %v", again, err)
	}
	re := ruleStore(t, path)
	got, err := re.SetupState(ctx)
	if err != nil || got != again || !got.IntelSkipped || got.DismissedAt != dis.DismissedAt {
		t.Fatalf("after reopen = %+v %v", got, err)
	}
}
