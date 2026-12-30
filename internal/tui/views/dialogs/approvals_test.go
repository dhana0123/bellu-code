package dialogs

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type fakeRules struct {
	rules   []Rule
	failOps bool
	err     error
	n       int
}

func (f *fakeRules) List(context.Context) ([]Rule, error) {
	return append([]Rule(nil), f.rules...), nil
}

func (f *fakeRules) check() error {
	if f.failOps {
		if f.err != nil {
			return f.err
		}
		return errors.New("rejected")
	}
	return nil
}

func (f *fakeRules) Create(_ context.Context, tool, pattern string) (Rule, error) {
	if err := f.check(); err != nil {
		return Rule{}, err
	}
	f.n++
	r := Rule{ID: fmt.Sprintf("r%d", f.n), Tool: tool, Pattern: pattern}
	f.rules = append(f.rules, r)
	return r, nil
}

func (f *fakeRules) Update(_ context.Context, id, tool, pattern string) (Rule, error) {
	if err := f.check(); err != nil {
		return Rule{}, err
	}
	for i := range f.rules {
		if f.rules[i].ID == id {
			f.rules[i] = Rule{ID: id, Tool: tool, Pattern: pattern}
			return f.rules[i], nil
		}
	}
	return Rule{}, errors.New("not found")
}

func (f *fakeRules) Delete(_ context.Context, id string) error {
	if err := f.check(); err != nil {
		return err
	}
	for i := range f.rules {
		if f.rules[i].ID == id {
			f.rules = append(f.rules[:i], f.rules[i+1:]...)
			break
		}
	}
	return nil
}

func typeStr(d Dialog, s string) {
	for _, r := range s {
		d.Key(typed(string(r)))
	}
}

func screenOf(d Dialog) string { return strings.Join(d.Render(60, 14), "\n") }

func TestApprovalsCreateEditDelete(t *testing.T) {
	f := &fakeRules{rules: []Rule{{ID: "a", Tool: "bash", Pattern: "ls *"}}}
	d := NewApprovals(f, f.rules)
	if s := screenOf(d); !strings.Contains(s, "bash") || !strings.Contains(s, "New rule") {
		t.Fatalf("list not drawn:\n%s", s)
	}
	// Create: cursor starts on "+ New rule".
	d.Key(k("enter"))
	typeStr(d, "edit")
	d.Key(k("enter"))
	typeStr(d, "src/*")
	d.Key(k("enter"))
	if len(f.rules) != 2 || len(d.Rules()) != 2 || d.Rules()[1].Tool != "edit" {
		t.Fatalf("create not applied: core=%v dialog=%v", f.rules, d.Rules())
	}
	// Edit the first rule: cursor to it, enter, Edit, change pattern.
	d.Key(k("down"))
	d.Key(k("down"))
	d.Key(k("enter")) // a rule: action menu
	d.Key(k("enter")) // Edit
	d.Key(k("enter")) // keep tool
	d.Key(k("ctrl+u"))
	typeStr(d, "git *")
	d.Key(k("enter"))
	if f.rules[0].Pattern != "git *" || d.Rules()[0].Pattern != "git *" {
		t.Fatalf("edit not applied: %v %v", f.rules, d.Rules())
	}
	// Delete it (confirm with y).
	d.Key(k("enter"))
	d.Key(k("down"))
	d.Key(k("enter"))
	d.Key(typed("y"))
	if len(f.rules) != 1 || len(d.Rules()) != 1 {
		t.Fatalf("delete not applied: %v %v", f.rules, d.Rules())
	}
}

func TestApprovalsFailureKeepsListAndShowsError(t *testing.T) {
	f := &fakeRules{rules: []Rule{{ID: "a", Tool: "bash", Pattern: "ls *"}}}
	d := NewApprovals(f, f.rules)
	f.failOps = true
	d.Key(k("enter"))
	typeStr(d, "edit")
	d.Key(k("enter"))
	typeStr(d, "x")
	if r := d.Key(k("enter")); r.Done {
		t.Fatal("dialog closed on failure")
	}
	if !strings.Contains(d.Notice(), "Could not create the rule") || len(d.Rules()) != 1 {
		t.Fatalf("notice=%q rules=%v", d.Notice(), d.Rules())
	}
	if !strings.Contains(screenOf(d), "Could not create the rule") {
		t.Fatal("error not drawn")
	}
	// Delete failure.
	d.Key(k("esc")) // pattern prompt back to the menu... then list
	d.Key(k("esc"))
	d.Key(k("down"))
	d.Key(k("enter"))
	d.Key(k("down"))
	d.Key(k("enter"))
	d.Key(typed("y"))
	if len(d.Rules()) != 1 || !strings.Contains(d.Notice(), "Could not delete the rule") {
		t.Fatalf("delete failure: notice=%q rules=%v", d.Notice(), d.Rules())
	}
}

func TestApprovalsUnreachableCore(t *testing.T) {
	f := &fakeRules{failOps: true, err: fmt.Errorf("x: %w", ErrCoreUnreachable)}
	d := NewApprovals(f, nil)
	d.Key(k("enter"))
	typeStr(d, "bash")
	d.Key(k("enter"))
	typeStr(d, "p")
	d.Key(k("enter"))
	if !strings.Contains(d.Notice(), "unreachable") {
		t.Fatalf("notice=%q", d.Notice())
	}
}

func TestApprovalsEscClosesAndEmptyToolRejected(t *testing.T) {
	d := NewApprovals(&fakeRules{}, nil)
	d.Key(k("enter"))
	d.Key(k("enter")) // empty tool
	if !strings.Contains(screenOf(d), "required") {
		t.Fatal("empty tool accepted")
	}
	d.Key(k("esc"))
	if r := d.Key(k("esc")); !r.Done || r.Accepted {
		t.Fatalf("esc did not close: %+v", r)
	}
}
