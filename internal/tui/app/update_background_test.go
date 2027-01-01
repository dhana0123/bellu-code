package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/views/screens"
)

func bgRig(t *testing.T, policy string, procs map[string]*fakeProc) (*scrRig, *scrSeams) {
	t.Helper()
	s := newSeams(t)
	s.proc = func(args []string) screens.Proc {
		if p, ok := procs[strings.Join(args, " ")]; ok {
			return p
		}
		return newProc(1)
	}
	r := newScrRig(t, true)
	r.core.config = api.Config{}
	if policy != "" {
		r.core.config["update"], _ = json.Marshal(policy)
	}
	return r, s
}

func TestBackgroundUpdateNotifyShowsBannerWithoutInstalling(t *testing.T) {
	r, s := bgRig(t, "notify", map[string]*fakeProc{
		"update check": newProc(0, "update available: installed 1.0.0, latest 2.0.0"),
	})
	res := r.h.Model().scr.updateBackground(t.Context())[0].(bgUpdateResult)
	if !res.Available || res.Latest != "2.0.0" || res.Installed || res.Stop {
		t.Fatalf("result %+v", res)
	}
	if len(s.execs) != 1 {
		t.Fatalf("execs %v", s.execs)
	}
	fx := r.h.Model().updateResult(res)
	if u := r.h.Model().st.Update; u == nil || u.Version != "2.0.0" || u.Installed {
		t.Fatalf("banner %+v", u)
	}
	if len(fx) != 1 {
		t.Fatalf("the next check is not scheduled: %v", fx)
	}
}

// With no `update` key the policy is auto.
func TestBackgroundUpdateAutoInstalls(t *testing.T) {
	r, s := bgRig(t, "", map[string]*fakeProc{
		"update check":   newProc(0, "update available: installed 1.0.0, latest 2.0.0"),
		"update install": newProc(0, "updated to 2.0.0"),
	})
	res := r.h.Model().scr.updateBackground(t.Context())[0].(bgUpdateResult)
	if !res.Installed || !res.Stop {
		t.Fatalf("result %+v", res)
	}
	if len(s.execs) != 2 {
		t.Fatalf("execs %v", s.execs)
	}
	if fx := r.h.Model().updateResult(res); len(fx) != 0 {
		t.Fatalf("checks go on after an install: %v", fx)
	}
	if u := r.h.Model().st.Update; u == nil || !u.Installed {
		t.Fatalf("banner %+v", u)
	}
}

func TestBackgroundUpdateDisabledByPolicyRunsNothing(t *testing.T) {
	r, s := bgRig(t, "disable", nil)
	res := r.h.Model().scr.updateBackground(t.Context())[0].(bgUpdateResult)
	if !res.Stop || len(s.execs) != 0 {
		t.Fatalf("result %+v execs %v", res, s.execs)
	}
}

func TestBackgroundUpdateFailureKeepsChecking(t *testing.T) {
	r, _ := bgRig(t, "", nil)
	res := r.h.Model().scr.updateBackground(t.Context())[0].(bgUpdateResult)
	if res.Available || res.Stop {
		t.Fatalf("result %+v", res)
	}
	if len(r.h.Model().updateResult(res)) != 1 {
		t.Fatal("the next check is not scheduled")
	}
}

func TestAutoUpdateDisabledEnv(t *testing.T) {
	for v, want := range map[string]bool{"1": true, "true": true, "TRUE": true, "0": false, "": false} {
		if got := autoUpdateDisabled(func(string) string { return v }); got != want {
			t.Errorf("%q: got %v", v, got)
		}
	}
}
