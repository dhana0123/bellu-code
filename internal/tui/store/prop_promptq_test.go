package store_test

import (
	"fmt"
	"testing"

	"pgregory.net/rapid"

	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/termtest"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// pqModel is the queue model computed from the event history.
type pqModel struct {
	perms []wire.PermissionRequest
	qs    []wire.QuestionRequest
}

func pqUpsertPerm(l []wire.PermissionRequest, p wire.PermissionRequest) []wire.PermissionRequest {
	for i := range l {
		if l[i].ID == p.ID {
			l[i] = p
			return l
		}
	}
	return append(l, p)
}

func pqUpsertQ(l []wire.QuestionRequest, q wire.QuestionRequest) []wire.QuestionRequest {
	for i := range l {
		if l[i].ID == q.ID {
			l[i] = q
			return l
		}
	}
	return append(l, q)
}

func pqPerm(t *rapid.T, label string) wire.PermissionRequest {
	return wire.PermissionRequest{
		ID:        fmt.Sprintf("p%d", rapid.IntRange(0, 5).Draw(t, label+"id")),
		SessionID: fmt.Sprintf("s%d", rapid.IntRange(0, 2).Draw(t, label+"sess")),
		Tool:      rapid.SampledFrom([]string{"bash", "edit", "read"}).Draw(t, label+"tool"),
		Target:    rapid.SampledFrom([]string{"a", "b", "c"}).Draw(t, label+"target"),
	}
}

func pqQuestion(t *rapid.T, label string) wire.QuestionRequest {
	return wire.QuestionRequest{
		ID:        fmt.Sprintf("q%d", rapid.IntRange(0, 5).Draw(t, label+"id")),
		SessionID: fmt.Sprintf("s%d", rapid.IntRange(0, 2).Draw(t, label+"sess")),
		Kind:      rapid.SampledFrom([]string{"ask", "choose"}).Draw(t, label+"kind"),
	}
}

// Feature: bellu-code-tui, Property 27: Permission and question prompts are consistent with the event history
// **Validates: Requirements 8.1, 8.2, 8.4, 8.10, 8.13**
func TestPropPromptQueueConsistency(t *testing.T) {
	termtest.Check(t, func(t *rapid.T) {
		s := store.NewState()
		var m pqModel
		n := rapid.IntRange(1, 40).Draw(t, "n")
		for i := 0; i < n; i++ {
			var effs []store.Effect
			switch rapid.IntRange(0, 5).Draw(t, "kind") {
			case 0:
				p := pqPerm(t, "pa")
				m.perms = pqUpsertPerm(m.perms, p)
				s, effs = store.Reduce(s, store.PermissionRequested{Data: p})
			case 1:
				id := fmt.Sprintf("p%d", rapid.IntRange(0, 5).Draw(t, "prid"))
				var keep []wire.PermissionRequest
				for _, p := range m.perms {
					if p.ID != id {
						keep = append(keep, p)
					}
				}
				m.perms = keep
				s, effs = store.Reduce(s, store.PermissionReplied{Data: wire.PermissionRepliedData{ID: id, Reply: wire.ReplyAllowOnce}})
			case 2:
				q := pqQuestion(t, "qa")
				m.qs = pqUpsertQ(m.qs, q)
				s, effs = store.Reduce(s, store.QuestionAsked{Data: q})
			case 3:
				id := fmt.Sprintf("q%d", rapid.IntRange(0, 5).Draw(t, "qrid"))
				var keep []wire.QuestionRequest
				for _, q := range m.qs {
					if q.ID != id {
						keep = append(keep, q)
					}
				}
				m.qs = keep
				s, effs = store.Reduce(s, store.QuestionReplied{Data: wire.QuestionRepliedData{ID: id}})
			case 4:
				loaded := rapid.SliceOfNDistinct(rapid.IntRange(0, 5), 0, 6, func(i int) int { return i }).Draw(t, "pload")
				var reqs []wire.PermissionRequest
				seen := map[string]bool{}
				for _, k := range loaded {
					p := pqPerm(t, "pl")
					p.ID = fmt.Sprintf("p%d", k)
					reqs = append(reqs, p)
					seen[p.ID] = true
				}
				next := append([]wire.PermissionRequest(nil), reqs...)
				for _, p := range m.perms {
					if !seen[p.ID] {
						next = append(next, p)
					}
				}
				m.perms = next
				s, effs = store.Reduce(s, store.PermissionsLoaded{Requests: reqs})
			default:
				loaded := rapid.SliceOfNDistinct(rapid.IntRange(0, 5), 0, 6, func(i int) int { return i }).Draw(t, "qload")
				var reqs []wire.QuestionRequest
				seen := map[string]bool{}
				for _, k := range loaded {
					q := pqQuestion(t, "ql")
					q.ID = fmt.Sprintf("q%d", k)
					reqs = append(reqs, q)
					seen[q.ID] = true
				}
				next := append([]wire.QuestionRequest(nil), reqs...)
				for _, q := range m.qs {
					if !seen[q.ID] {
						next = append(next, q)
					}
				}
				m.qs = next
				s, effs = store.Reduce(s, store.QuestionsLoaded{Requests: reqs})
			}

			// replied events emit no reply effect
			for _, e := range effs {
				if e.Kind == store.EffReplyPermission || e.Kind == store.EffReplyQuestion {
					t.Fatalf("step %d emitted reply effect %v", i, e.Kind)
				}
			}

			if len(s.Prompts.Permissions) != len(m.perms) {
				t.Fatalf("step %d: permissions %v, model %v", i, s.Prompts.Permissions, m.perms)
			}
			for j := range m.perms {
				if s.Prompts.Permissions[j].ID != m.perms[j].ID || s.Prompts.Permissions[j].SessionID != m.perms[j].SessionID ||
					s.Prompts.Permissions[j].Tool != m.perms[j].Tool || s.Prompts.Permissions[j].Target != m.perms[j].Target {
					t.Fatalf("step %d: permissions %v, model %v", i, s.Prompts.Permissions, m.perms)
				}
			}
			if len(s.Prompts.Questions) != len(m.qs) {
				t.Fatalf("step %d: questions %v, model %v", i, s.Prompts.Questions, m.qs)
			}
			for j := range m.qs {
				if s.Prompts.Questions[j].ID != m.qs[j].ID || s.Prompts.Questions[j].SessionID != m.qs[j].SessionID ||
					s.Prompts.Questions[j].Kind != m.qs[j].Kind {
					t.Fatalf("step %d: questions %v, model %v", i, s.Prompts.Questions, m.qs)
				}
			}

			want := map[string]int{}
			for _, p := range m.perms {
				want[p.SessionID]++
			}
			for _, q := range m.qs {
				want[q.SessionID]++
			}
			for sid := 0; sid <= 2; sid++ {
				id := fmt.Sprintf("s%d", sid)
				if got := s.Pending[id]; got != want[id] {
					t.Fatalf("step %d: pending[%s]=%d, model %d", i, id, got, want[id])
				}
			}
			ids := map[string]bool{}
			for _, p := range s.Prompts.Permissions {
				if ids[p.ID] {
					t.Fatalf("duplicate permission id %s", p.ID)
				}
				ids[p.ID] = true
			}
		}
	})
}
