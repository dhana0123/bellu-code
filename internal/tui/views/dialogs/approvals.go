package dialogs

import (
	"context"
	"errors"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"strings"
	"time"
)

// ErrCoreUnreachable marks a failure to reach the Core at all, as opposed to
// an answer that rejects the request. Backends wrap transport failures in it.
var ErrCoreUnreachable = errors.New("the Core is unreachable")

// CallTimeout bounds one blocking Core call made from inside a dialog.
const CallTimeout = 5 * time.Second

// ErrText formats a failed action for the user: "<action>: <reason>". The
// reason is redacted, and a transport failure reads as an unreachable Core.
func ErrText(action string, err error, secrets ...string) string {
	if err == nil {
		return action
	}
	if errors.Is(err, ErrCoreUnreachable) {
		return action + ": the Core is unreachable"
	}
	return Redact(action+": "+err.Error(), secrets...)
}

// Rule is one saved permission rule.
type Rule struct {
	ID      string
	Tool    string
	Pattern string
}

// RuleStore is the Core permission rule endpoints as the approvals dialog
// uses them.
type RuleStore interface {
	List(ctx context.Context) ([]Rule, error)
	Create(ctx context.Context, tool, pattern string) (Rule, error)
	Update(ctx context.Context, id, tool, pattern string) (Rule, error)
	Delete(ctx context.Context, id string) error
}

type approvalsMode int

const (
	apList approvalsMode = iota
	apActions
	apTool
	apPattern
	apConfirm
)

const (
	newRuleID    = "\x00new"
	actEditID    = "edit"
	actDeleteID  = "delete"
	actBackID    = "back"
	noticePrefix = "! "
)

// Approvals lists permission rules and lets the user create, edit and delete
// them (Requirements 8.11, 8.12). Every change goes to the Core first; the
// list shows only what the Core accepted. A failure keeps the dialog open,
// leaves the list unchanged and shows an error line.
type Approvals struct {
	store RuleStore
	rules []Rule

	mode    approvalsMode
	cur     Dialog
	editing *Rule // rule being edited or deleted, nil when creating
	tool    string
	notice  string
}

// NewApprovals creates the dialog over the rules already loaded.
func NewApprovals(store RuleStore, rules []Rule) *Approvals {
	a := &Approvals{store: store, rules: append([]Rule(nil), rules...)}
	a.showList("")
	return a
}

// Rules returns the rules currently listed.
func (a *Approvals) Rules() []Rule { return append([]Rule(nil), a.rules...) }

// Notice returns the error line, "" when none.
func (a *Approvals) Notice() string { return a.notice }

func (a *Approvals) showList(cursorID string) {
	items := []Item{{ID: newRuleID, Title: "+ New rule"}}
	for _, r := range a.rules {
		items = append(items, Item{ID: r.ID, Title: r.Tool + "  " + r.Pattern})
	}
	s := NewSelect("Permission rules", items)
	s.Empty = "No permission rules"
	for i, it := range s.Visible() {
		if it.ID == cursorID {
			s.SetCursor(i)
		}
	}
	a.mode, a.cur, a.editing = apList, s, nil
}

func (a *Approvals) showActions(r Rule) {
	a.mode = apActions
	a.editing = &r
	a.cur = NewSelect(r.Tool+" "+r.Pattern, []Item{
		{ID: actEditID, Title: "Edit"},
		{ID: actDeleteID, Title: "Delete"},
		{ID: actBackID, Title: "Back"},
	})
}

func required(what string) func(string) error {
	return func(v string) error {
		if strings.TrimSpace(v) == "" {
			return errors.New(what + " is required")
		}
		return nil
	}
}

func (a *Approvals) showTool(initial string) {
	p := NewPrompt(a.formTitle("Tool"), initial)
	p.Placeholder = "tool name, for example bash"
	p.Validate = required("the tool name")
	a.mode, a.cur = apTool, p
}

func (a *Approvals) showPattern(initial string) {
	p := NewPrompt(a.formTitle("Pattern"), initial)
	p.Placeholder = "pattern, for example git *"
	p.Validate = required("the pattern")
	a.mode, a.cur = apPattern, p
}

func (a *Approvals) formTitle(field string) string {
	if a.editing != nil {
		return "Edit rule: " + field
	}
	return "New rule: " + field
}

func callCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), CallTimeout)
}

// Key implements Dialog.
func (a *Approvals) Key(k Key) Result {
	a.notice = ""
	res := a.cur.Key(k)
	if !res.Done {
		return Result{}
	}
	switch a.mode {
	case apList:
		if !res.Accepted {
			return Result{Done: true}
		}
		id, _ := res.Value.(string)
		if id == newRuleID {
			a.editing = nil
			a.showTool("")
			return Result{}
		}
		for _, r := range a.rules {
			if r.ID == id {
				a.showActions(r)
			}
		}
	case apActions:
		r := *a.editing
		switch {
		case !res.Accepted, res.Value == actBackID:
			a.showList(r.ID)
		case res.Value == actEditID:
			a.showTool(r.Tool)
		case res.Value == actDeleteID:
			a.mode = apConfirm
			a.cur = NewConfirm("Delete permission rule", "Delete the rule "+r.Tool+" "+r.Pattern+"?")
		}
	case apTool:
		if !res.Accepted {
			a.back()
			return Result{}
		}
		a.tool = strings.TrimSpace(res.Value.(string))
		init := ""
		if a.editing != nil {
			init = a.editing.Pattern
		}
		a.showPattern(init)
	case apPattern:
		if !res.Accepted {
			a.back()
			return Result{}
		}
		a.save(strings.TrimSpace(res.Value.(string)))
	case apConfirm:
		if !res.Accepted {
			a.back()
			return Result{}
		}
		a.remove()
	}
	return Result{}
}

// back returns from a sub-dialog to the list, or to the action menu of the
// rule being edited.
func (a *Approvals) back() {
	if a.editing != nil {
		a.showActions(*a.editing)
		return
	}
	a.showList("")
}

func (a *Approvals) fail(action string, err error) {
	a.notice = ErrText(action, err)
}

// refresh reloads the list from the Core and falls back to the local result
// when the reload fails.
func (a *Approvals) refresh(local []Rule) {
	ctx, cancel := callCtx()
	defer cancel()
	if rules, err := a.store.List(ctx); err == nil {
		a.rules = rules
		return
	}
	a.rules = local
}

func (a *Approvals) save(pattern string) {
	ctx, cancel := callCtx()
	defer cancel()
	var (
		saved Rule
		err   error
	)
	local := append([]Rule(nil), a.rules...)
	if a.editing == nil {
		saved, err = a.store.Create(ctx, a.tool, pattern)
		if err == nil {
			local = append(local, saved)
		}
	} else {
		saved, err = a.store.Update(ctx, a.editing.ID, a.tool, pattern)
		if err == nil {
			for i := range local {
				if local[i].ID == a.editing.ID {
					local[i] = saved
				}
			}
		}
	}
	if err != nil {
		// Stay in the pattern prompt so the typed text is not lost; the
		// listed rules are unchanged.
		verb := "Could not create the rule"
		if a.editing != nil {
			verb = "Could not save the rule"
		}
		a.fail(verb, err)
		return
	}
	cancel()
	a.refresh(local)
	a.showList(saved.ID)
}

func (a *Approvals) remove() {
	ctx, cancel := callCtx()
	defer cancel()
	r := *a.editing
	if err := a.store.Delete(ctx, r.ID); err != nil {
		a.fail("Could not delete the rule", err)
		a.showList(r.ID)
		return
	}
	local := make([]Rule, 0, len(a.rules))
	for _, x := range a.rules {
		if x.ID != r.ID {
			local = append(local, x)
		}
	}
	cancel()
	a.refresh(local)
	a.showList("")
}

// Mouse implements MouseHandler by forwarding to the current step.
func (a *Approvals) Mouse(m Mouse) Result {
	if mh, ok := a.cur.(MouseHandler); ok && a.mode == apList {
		if r := mh.Mouse(m); r.Done {
			// A click chooses a row exactly as enter does.
			return a.Key(Key{Chord: enterChord()})
		}
	}
	return Result{}
}

// Render implements Dialog.
func (a *Approvals) Render(w, h int) []string {
	if a.notice == "" {
		return a.cur.Render(w, h)
	}
	rows := a.cur.Render(w, h-1)
	return append(rows, fit(noticePrefix+a.notice, w))
}

func enterChord() keys.Chord {
	c, _ := keys.ParseChord("enter")
	return c
}
