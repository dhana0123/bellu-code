package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/permission"
)

// askPending starts a permission check in session sid and waits until it is
// pending; the returned channel gets the verdict.
func askPending(t *testing.T, e *env, sid, tool, target string) (chan permission.Verdict, permission.Request) {
	t.Helper()
	pm := e.core.d.Permissions
	before := len(pm.List(sid))
	ch := make(chan permission.Verdict, 1)
	go func() {
		ch <- pm.CheckVerdict(context.Background(), permission.Check{SessionID: sid, ProjectID: "prj_1", Tool: tool, Target: target})
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(pm.List(sid)) == before {
		if time.Now().After(deadline) {
			t.Fatal("no pending request")
		}
		time.Sleep(time.Millisecond)
	}
	l := pm.List(sid)
	return ch, l[len(l)-1]
}

func TestPermissionReplyFeedback(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	ch, req := askPending(t, e, s.ID, "write", "a.go")
	url := "/api/session/" + s.ID + "/permission/" + req.ID + "/reply"
	if rec := e.do("POST", url, `{"reply":"allow-once","message":"no"}`); rec.Code != 400 {
		t.Fatalf("message with allow-once: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", url, `{"reply":"reject","message":"use a branch"}`); rec.Code != 204 {
		t.Fatalf("reject: %d %s", rec.Code, rec.Body)
	}
	if v := <-ch; v.Decision != permission.Rejected || v.Feedback != "use a branch" {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestPermissionRuleRoutes(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	ch, req := askPending(t, e, s.ID, "write", "a.go")
	if rec := e.do("POST", "/api/session/"+s.ID+"/permission/"+req.ID+"/reply", `{"reply":"allow-always"}`); rec.Code != 204 {
		t.Fatalf("allow-always: %d %s", rec.Code, rec.Body)
	}
	<-ch
	rules := decode[DataList[permission.Rule]](t, e.do("GET", "/api/permission/rule?project=prj_1", ""))
	if len(rules.Data) != 1 || rules.Data[0].Pattern != "*" || rules.Data[0].Tool != "write" {
		t.Fatalf("rules = %+v", rules.Data)
	}
	id := rules.Data[0].ID
	rec := e.do("PATCH", "/api/permission/rule/"+id, `{"pattern":"src/*"}`)
	if rec.Code != 200 || decode[permission.Rule](t, rec).Pattern != "src/*" {
		t.Fatalf("edit: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("PATCH", "/api/permission/rule/prl_missing", `{"pattern":"x"}`); rec.Code != 404 {
		t.Fatalf("edit missing: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("DELETE", "/api/permission/rule/"+id, ""); rec.Code != 204 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("DELETE", "/api/permission/rule/"+id, ""); rec.Code != 404 {
		t.Fatalf("delete again: %d %s", rec.Code, rec.Body)
	}
	if got := decode[DataList[permission.Rule]](t, e.do("GET", "/api/permission/rule", "")); len(got.Data) != 0 {
		t.Fatalf("after delete = %+v", got.Data)
	}
}

func TestPermissionRuleEditConflict(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	for _, tool := range []string{"write", "edit"} {
		ch, req := askPending(t, e, s.ID, tool, "a.go")
		if rec := e.do("POST", "/api/session/"+s.ID+"/permission/"+req.ID+"/reply", `{"reply":"allow-always"}`); rec.Code != 204 {
			t.Fatalf("allow-always: %d", rec.Code)
		}
		<-ch
	}
	rules := decode[DataList[permission.Rule]](t, e.do("GET", "/api/permission/rule", ""))
	if len(rules.Data) != 2 {
		t.Fatalf("rules = %+v", rules.Data)
	}
	if rec := e.do("PATCH", "/api/permission/rule/"+rules.Data[1].ID, `{"tool":"`+rules.Data[0].Tool+`"}`); rec.Code != 409 {
		t.Fatalf("duplicate edit: %d %s", rec.Code, rec.Body)
	}
}

func TestPermissionAllowProject(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	ch, req := askPending(t, e, s.ID, "shell", "go build ./...")
	other, _ := askPending(t, e, s.ID, "edit", "b.go")
	if rec := e.do("POST", "/api/session/"+s.ID+"/permission/"+req.ID+"/reply", `{"reply":"allow-project"}`); rec.Code != 204 {
		t.Fatalf("allow-project: %d %s", rec.Code, rec.Body)
	}
	for _, c := range []chan permission.Verdict{ch, other} {
		if v := <-c; v.Decision != permission.Allowed {
			t.Fatalf("verdict = %+v", v)
		}
	}
	rules := decode[DataList[permission.Rule]](t, e.do("GET", "/api/permission/rule?project=prj_1", ""))
	if len(rules.Data) != 1 || rules.Data[0].Tool != "*" || rules.Data[0].Pattern != "*" {
		t.Fatalf("rules = %+v", rules.Data)
	}
}

func TestPermissionRuleCreate(t *testing.T) {
	e := newEnv(t)
	s := decode[SessionInfo](t, e.do("POST", "/api/session", `{}`))
	ch, _ := askPending(t, e, s.ID, "write", "a.go")
	rec := e.do("POST", "/api/permission/rule", `{"project_id":"prj_1","tool":"*","pattern":"*"}`)
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if v := <-ch; v.Decision != permission.Allowed {
		t.Fatalf("pending request not released: %+v", v)
	}
	if rec := e.do("POST", "/api/permission/rule", `{"project_id":"prj_1","tool":"shell","pattern":"rm *"}`); rec.Code != 400 {
		t.Fatalf("a narrower rule must come from Allow always: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/permission/rule", `{"project_id":"","tool":"*","pattern":"*"}`); rec.Code != 400 {
		t.Fatalf("empty project: %d %s", rec.Code, rec.Body)
	}
}
