package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 14: Session operations match a model
//
// **Validates: Requirements 8.1, 8.4, 8.5, 8.6, 8.7**

type modelMsg struct{ id, role, outcome string }

type modelSession struct {
	snap Session // last observed stored session
	msgs []modelMsg
}

type sessionModel struct {
	projects []string
	sessions map[string]*modelSession // live sessions by id
	deleted  map[string]bool
	seen     map[string]bool // every id ever issued, for uniqueness
}

func (m *sessionModel) liveIDs() []string {
	ids := make([]string, 0, len(m.sessions))
	for id := range m.sessions {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

// expectedFork returns the history a fork at atIdx (len(msgs) for "all") must hold.
func expectedFork(msgs []modelMsg, atIdx int) []modelMsg {
	var out []modelMsg
	for _, mm := range msgs[:atIdx] {
		if mm.role == RoleUser || mm.outcome != "" {
			out = append(out, mm)
		}
	}
	return out
}

// modelForkTitle states the fork-title rule independently of the store (short titles only).
func modelForkTitle(title string) string {
	base, n := title, 1
	if i := strings.LastIndex(title, " (fork #"); i > 0 && strings.HasSuffix(title, ")") {
		if k, err := strconv.Atoi(title[i+len(" (fork #") : len(title)-1]); err == nil {
			base, n = title[:i], k+1
		}
	}
	suffix := " (fork #" + strconv.Itoa(n) + ")"
	if room := MaxTitleLen - utf8.RuneCountInString(suffix); utf8.RuneCountInString(base) > room {
		base = string([]rune(base)[:room]) // keep the result within the title limit
	}
	return base + suffix
}

func TestSessionOperationsMatchModelProperty(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	n := 0
	rapid.Check(t, func(rt *rapid.T) {
		n++
		db, err := Open(ctx, filepath.Join(root, "bellu"+strconv.Itoa(n)+".db"))
		if err != nil {
			rt.Fatal(err)
		}
		defer db.Close()
		defer os.Remove(filepath.Join(root, "bellu"+strconv.Itoa(n)+".db"))
		m := &sessionModel{
			projects: []string{"prj_1", "prj_2", "prj_3"},
			sessions: map[string]*modelSession{},
			deleted:  map[string]bool{},
			seen:     map[string]bool{},
		}
		for _, p := range m.projects {
			if _, err := db.Exec(`INSERT INTO project (id, root, name, time_created) VALUES (?,?,?,1)`, p, "/"+p, p); err != nil {
				rt.Fatal(err)
			}
		}
		s := NewStore(db, nil)
		tick := int64(1_700_000_000_000)
		s.now = func() time.Time { tick++; return time.UnixMilli(tick) }

		titleGen := rapid.OneOf(
			rapid.StringMatching(`[ a-zA-Z0-9]{0,20}`),
			rapid.Just(strings.Repeat("x", 256)),
			rapid.Just(strings.Repeat("y", 257)),
			rapid.Just("  padded  "),
		)
		validTitle := func(in string) (string, bool) {
			tr := strings.TrimSpace(in)
			c := utf8.RuneCountInString(tr)
			return tr, c >= 1 && c <= MaxTitleLen
		}
		register := func(ses Session) *modelSession {
			if m.seen[ses.ID] {
				rt.Fatalf("duplicate id %s", ses.ID)
			}
			m.seen[ses.ID] = true
			ms := &modelSession{snap: ses}
			m.sessions[ses.ID] = ms
			return ms
		}
		pickLive := func(label string) (*modelSession, bool) {
			ids := m.liveIDs()
			if len(ids) == 0 {
				return nil, false
			}
			return m.sessions[rapid.SampledFrom(ids).Draw(rt, label)], true
		}
		// A target id that is live, deleted, or never existed.
		pickAny := func(label string) string {
			c := append(m.liveIDs(), "ses_unknown")
			for id := range m.deleted {
				c = append(c, id)
			}
			sort.Strings(c)
			return rapid.SampledFrom(c).Draw(rt, label)
		}
		// state of everything must be unchanged by a failed operation
		snapshotAll := func() map[string]Session {
			out := map[string]Session{}
			for id := range m.sessions {
				got, err := s.GetSession(ctx, id)
				if err != nil {
					rt.Fatalf("get %s: %v", id, err)
				}
				out[id] = got
			}
			return out
		}

		verify := func() {
			// list: per project, only that project's sessions, ordered by time_updated DESC, id DESC
			for _, p := range m.projects {
				list, err := s.ListSessions(ctx, p)
				if err != nil {
					rt.Fatal(err)
				}
				var want []string
				for id, ms := range m.sessions {
					if ms.snap.ProjectID == p {
						want = append(want, id)
					}
				}
				var got []string
				for i, ses := range list {
					got = append(got, ses.ID)
					if ses.ProjectID != p {
						rt.Fatalf("list of %s contains %s of %s", p, ses.ID, ses.ProjectID)
					}
					if i > 0 {
						prev := list[i-1]
						if prev.TimeUpdated < ses.TimeUpdated || (prev.TimeUpdated == ses.TimeUpdated && prev.ID < ses.ID) {
							rt.Fatalf("list order violated at %d: %+v then %+v", i, prev, ses)
						}
					}
					if ms, ok := m.sessions[ses.ID]; ok && !reflect.DeepEqual(ms.snap, ses) {
						rt.Fatalf("session %s drifted:\nmodel %+v\nstore %+v", ses.ID, ms.snap, ses)
					}
				}
				sort.Strings(want)
				sorted := append([]string(nil), got...)
				sort.Strings(sorted)
				if !reflect.DeepEqual(want, sorted) {
					rt.Fatalf("list of %s = %v, want set %v", p, sorted, want)
				}
			}
			for id, ms := range m.sessions {
				msgs, err := s.Messages(ctx, id)
				if err != nil {
					rt.Fatal(err)
				}
				if len(msgs) != len(ms.msgs) {
					rt.Fatalf("%s has %d messages, model %d", id, len(msgs), len(ms.msgs))
				}
				for i, mw := range msgs {
					e := ms.msgs[i]
					if mw.Message.ID != e.id || mw.Message.Role != e.role || mw.Message.Outcome != e.outcome || mw.Message.SessionID != id {
						rt.Fatalf("%s message %d = %+v, model %+v", id, i, mw.Message, e)
					}
				}
			}
			for id := range m.deleted {
				if _, err := s.GetSession(ctx, id); !errors.Is(err, ErrNotFound) {
					rt.Fatalf("get deleted %s err = %v", id, err)
				}
				if _, err := s.Messages(ctx, id); !errors.Is(err, ErrNotFound) {
					rt.Fatalf("messages of deleted %s err = %v", id, err)
				}
			}
		}

		steps := rapid.IntRange(1, 40).Draw(rt, "steps")
		for i := 0; i < steps; i++ {
			switch rapid.IntRange(0, 6).Draw(rt, "op") {
			case 0: // create, optionally as a child
				in := CreateSession{ProjectID: rapid.SampledFrom(m.projects).Draw(rt, "project")}
				var parent *modelSession
				if rapid.Bool().Draw(rt, "child") {
					if p, ok := pickLive("parent"); ok {
						parent, in.ProjectID, in.ParentID = p, p.snap.ProjectID, p.snap.ID
					}
				}
				want := ""
				if rapid.Bool().Draw(rt, "withTitle") {
					raw := titleGen.Draw(rt, "title")
					in.Title = &raw
					tr, ok := validTitle(raw)
					if !ok {
						before := snapshotAll()
						if _, err := s.CreateSession(ctx, in); !errors.Is(err, ErrInvalidTitle) {
							rt.Fatalf("create with bad title err = %v", err)
						}
						if !reflect.DeepEqual(before, snapshotAll()) {
							rt.Fatal("failed create changed state")
						}
						continue
					}
					want = tr
				}
				ses, err := s.CreateSession(ctx, in)
				if err != nil {
					rt.Fatal(err)
				}
				if ses.TimeCreated != ses.TimeUpdated || ses.ProjectID != in.ProjectID || ses.ParentID != in.ParentID {
					rt.Fatalf("bad created session %+v", ses)
				}
				if want != "" && ses.Title != want {
					rt.Fatalf("title = %q, want %q", ses.Title, want)
				}
				register(ses)
				_ = parent
			case 1: // rename
				id := pickAny("renameTarget")
				raw := titleGen.Draw(rt, "newTitle")
				before := snapshotAll()
				got, err := s.RenameSession(ctx, id, raw)
				ms, live := m.sessions[id]
				tr, ok := validTitle(raw)
				switch {
				case !live:
					// An invalid title on an unknown id may report either error.
					if !errors.Is(err, ErrNotFound) && !(!ok && errors.Is(err, ErrInvalidTitle)) {
						rt.Fatalf("rename unknown %s err = %v", id, err)
					}
					if !reflect.DeepEqual(before, snapshotAll()) {
						rt.Fatal("rename of unknown id changed state")
					}
				case !ok:
					if !errors.Is(err, ErrInvalidTitle) {
						rt.Fatalf("rename bad title err = %v", err)
					}
					if !reflect.DeepEqual(before, snapshotAll()) {
						rt.Fatal("rename with bad title changed state")
					}
				default:
					if err != nil {
						rt.Fatal(err)
					}
					exp := ms.snap
					// A rename also makes the title non-automatic.
					exp.Title, exp.TimeUpdated, exp.TitleAuto = tr, got.TimeUpdated, false
					if got.TimeUpdated <= ms.snap.TimeUpdated || !reflect.DeepEqual(got, exp) {
						rt.Fatalf("rename changed more than the title:\nbefore %+v\nafter  %+v", ms.snap, got)
					}
					ms.snap = got
				}
			case 2: // append a message
				id := pickAny("appendTarget")
				role := rapid.SampledFrom([]string{RoleUser, RoleAssistant}).Draw(rt, "role")
				outcome := ""
				if role == RoleAssistant {
					outcome = rapid.SampledFrom([]string{"", OutcomeCompleted, OutcomeAborted, OutcomeFailed}).Draw(rt, "outcome")
				}
				msg := Message{ID: NewMessageID(), SessionID: id, Role: role, Outcome: outcome}
				before := snapshotAll()
				err := s.AppendMessage(ctx, msg)
				ms, live := m.sessions[id]
				if !live {
					if !errors.Is(err, ErrNotFound) {
						rt.Fatalf("append to unknown %s err = %v", id, err)
					}
					if !reflect.DeepEqual(before, snapshotAll()) {
						rt.Fatal("append to unknown id changed state")
					}
					continue
				}
				if err != nil {
					rt.Fatal(err)
				}
				ms.msgs = append(ms.msgs, modelMsg{msg.ID, role, outcome})
				got, _ := s.GetSession(ctx, id)
				if got.TimeUpdated <= ms.snap.TimeUpdated {
					rt.Fatal("append did not bump update time")
				}
				ms.snap = got
			case 3: // fork
				id := pickAny("forkTarget")
				ms, live := m.sessions[id]
				at, idx := "", 0
				if live {
					idx = len(ms.msgs)
					if len(ms.msgs) > 0 && rapid.Bool().Draw(rt, "forkAt") {
						idx = rapid.IntRange(0, len(ms.msgs)-1).Draw(rt, "forkIdx")
						at = ms.msgs[idx].id
					}
				}
				if live && rapid.Bool().Draw(rt, "forkBadMsg") && len(ms.msgs) == 0 {
					at = "msg_unknown"
				}
				before := snapshotAll()
				fork, err := s.ForkSession(ctx, id, at)
				if !live || at == "msg_unknown" {
					if !errors.Is(err, ErrNotFound) {
						rt.Fatalf("fork %s at %q err = %v", id, at, err)
					}
					if !reflect.DeepEqual(before, snapshotAll()) {
						rt.Fatal("failed fork changed state")
					}
					continue
				}
				if err != nil {
					rt.Fatal(err)
				}
				if fork.ID == id || fork.ForkedFrom != id || fork.ProjectID != ms.snap.ProjectID ||
					fork.Revert != nil || fork.ParentID != "" || fork.Title != modelForkTitle(ms.snap.Title) {
					rt.Fatalf("bad fork %+v of %+v", fork, ms.snap)
				}
				if !reflect.DeepEqual(before[id], mustGet(rt, s, id)) {
					rt.Fatal("fork changed its source")
				}
				fm := register(fork)
				exp := expectedFork(ms.msgs, idx)
				got, err := s.Messages(ctx, fork.ID)
				if err != nil {
					rt.Fatal(err)
				}
				if len(got) != len(exp) {
					rt.Fatalf("fork has %d messages, want %d", len(got), len(exp))
				}
				for j, mw := range got {
					if mw.Message.Role != exp[j].role || mw.Message.Outcome != exp[j].outcome {
						rt.Fatalf("fork message %d = %+v, want %+v", j, mw.Message, exp[j])
					}
					if m.seen[mw.Message.ID] {
						rt.Fatalf("fork reused message id %s", mw.Message.ID)
					}
					m.seen[mw.Message.ID] = true
					fm.msgs = append(fm.msgs, modelMsg{mw.Message.ID, mw.Message.Role, mw.Message.Outcome})
				}
			case 4: // revert
				id := pickAny("revertTarget")
				ms, live := m.sessions[id]
				target := "msg_unknown"
				if live && len(ms.msgs) > 0 && rapid.Bool().Draw(rt, "revertKnown") {
					target = rapid.SampledFrom(ms.msgs).Draw(rt, "revertMsg").id
				} else if other, ok := pickLive("revertOther"); ok && other != ms && len(other.msgs) > 0 {
					target = other.msgs[0].id // a message of a different session
				}
				known := live && func() bool {
					for _, mm := range ms.msgs {
						if mm.id == target {
							return true
						}
					}
					return false
				}()
				before := snapshotAll()
				got, err := s.RevertSession(ctx, id, target)
				if !known {
					if !errors.Is(err, ErrNotFound) {
						rt.Fatalf("revert %s to %s err = %v", id, target, err)
					}
					if !reflect.DeepEqual(before, snapshotAll()) {
						rt.Fatal("failed revert changed state")
					}
					continue
				}
				if err != nil {
					rt.Fatal(err)
				}
				exp := ms.snap
				exp.Revert, exp.TimeUpdated = &Revert{MessageID: target}, got.TimeUpdated
				if got.TimeUpdated <= ms.snap.TimeUpdated || !reflect.DeepEqual(got, exp) {
					rt.Fatalf("revert result %+v, want %+v", got, exp)
				}
				ms.snap = got // messages are kept
			case 5: // delete (removes descendants)
				id := pickAny("deleteTarget")
				before := snapshotAll()
				err := s.DeleteSession(ctx, id)
				if _, live := m.sessions[id]; !live {
					if !errors.Is(err, ErrNotFound) {
						rt.Fatalf("delete %s err = %v", id, err)
					}
					if !reflect.DeepEqual(before, snapshotAll()) {
						rt.Fatal("failed delete changed state")
					}
					continue
				}
				if err != nil {
					rt.Fatal(err)
				}
				gone := map[string]bool{id: true}
				for changed := true; changed; {
					changed = false
					for cid, c := range m.sessions {
						if !gone[cid] && gone[c.snap.ParentID] {
							gone[cid], changed = true, true
						}
					}
				}
				for gid := range gone {
					delete(m.sessions, gid)
					m.deleted[gid] = true
				}
			case 6: // list is checked by verify below
			}
			verify()
		}
	})
}

func mustGet(rt *rapid.T, s *Store, id string) Session {
	got, err := s.GetSession(context.Background(), id)
	if err != nil {
		rt.Fatal(err)
	}
	return got
}
