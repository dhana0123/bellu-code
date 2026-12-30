package statefiles

import (
	"reflect"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"pgregory.net/rapid"
)

// Feature: bellu-code-tui, Property 59: Stash round trip and bound
// **Validates: Requirements 20.29, 20.30, 20.31, 20.32**

func st2Entry(rt *rapid.T) StashEntry {
	e := StashEntry{
		Text: rapid.SampledFrom([]string{"", "", "a", "line1\nline2", "héllo ✓", " "}).Draw(rt, "text"),
		At:   time.Unix(rapid.Int64Range(1, 2_000_000_000).Draw(rt, "at"), 0).UTC(),
	}
	n := rapid.IntRange(0, 3).Draw(rt, "nAtt")
	for i := 0; i < n; i++ {
		e.Attachments = append(e.Attachments, StashAttachment{
			Label: rapid.StringMatching(`[a-z]{1,6}\.png`).Draw(rt, "label"),
			Ref:   rapid.StringMatching(`[a-z0-9]{1,8}`).Draw(rt, "ref"),
			Mime:  rapid.SampledFrom([]string{"", "image/png"}).Draw(rt, "mime"),
		})
	}
	return e
}

func st2Equal(a, b []StashEntry) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Text != b[i].Text || !a[i].At.Equal(b[i].At) || len(a[i].Attachments) != len(b[i].Attachments) {
			return false
		}
		if len(a[i].Attachments) > 0 && !reflect.DeepEqual(a[i].Attachments, b[i].Attachments) {
			return false
		}
	}
	return true
}

func TestProp59StashModel(t *testing.T) {
	termtest.Check(t, func(rt *rapid.T) {
		dir := t.TempDir()
		s := Open(dir, nil)
		var model []StashEntry
		ops := rapid.IntRange(1, 140).Draw(rt, "ops")
		for i := 0; i < ops; i++ {
			switch rapid.IntRange(0, 9).Draw(rt, "op") {
			case 0, 1, 2, 3, 4, 5: // push (weighted so the cap is reached)
				e := st2Entry(rt)
				saved := s.StashPush(e)
				empty := e.Text == "" && len(e.Attachments) == 0
				if saved == empty {
					rt.Fatalf("push saved=%v for empty=%v", saved, empty)
				}
				if !empty {
					model = append([]StashEntry{e}, model...)
					if len(model) > StashLimit {
						model = model[:StashLimit]
					}
				}
			case 6: // pop
				got, ok := s.StashPop()
				if ok != (len(model) > 0) {
					rt.Fatalf("pop ok=%v with model len %d", ok, len(model))
				}
				if ok {
					if !st2Equal([]StashEntry{got}, model[:1]) {
						rt.Fatalf("pop returned %+v, want %+v", got, model[0])
					}
					model = model[1:]
				}
			case 7: // take at index
				idx := rapid.IntRange(-1, len(model)).Draw(rt, "takeIdx")
				got, ok := s.StashTake(idx)
				valid := idx >= 0 && idx < len(model)
				if ok != valid {
					rt.Fatalf("take(%d) ok=%v, want %v", idx, ok, valid)
				}
				if ok {
					if !st2Equal([]StashEntry{got}, []StashEntry{model[idx]}) {
						rt.Fatalf("take(%d) returned %+v, want %+v", idx, got, model[idx])
					}
					model = append(append([]StashEntry(nil), model[:idx]...), model[idx+1:]...)
				}
			default: // delete
				idx := rapid.IntRange(-1, len(model)).Draw(rt, "delIdx")
				ok := s.StashDelete(idx)
				valid := idx >= 0 && idx < len(model)
				if ok != valid {
					rt.Fatalf("delete(%d) ok=%v, want %v", idx, ok, valid)
				}
				if ok {
					model = append(append([]StashEntry(nil), model[:idx]...), model[idx+1:]...)
				}
			}
			l := s.StashList()
			if len(l) > StashLimit {
				rt.Fatalf("stash holds %d entries", len(l))
			}
			if !st2Equal(l, model) {
				rt.Fatalf("stash diverged from model:\n got %+v\nwant %+v", l, model)
			}
		}
		r := Open(dir, nil)
		if !st2Equal(r.StashList(), model) {
			rt.Fatalf("reopened stash differs:\n got %+v\nwant %+v", r.StashList(), model)
		}
		if !reflect.DeepEqual(r.StashList(), s.StashList()) {
			rt.Fatalf("reopened stash not equal to live stash")
		}
	})
}
