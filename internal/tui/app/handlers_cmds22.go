package app

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// The app commands of task 23.8 (Requirements 22.11 to 22.17): Clear session,
// Clear completed todos, Show completed todos and the Debug Dialog.

// effDebugInfo reads GET /api/info and answers with DebugReady.
const effDebugInfo store.EffectKind = "debug_info"

// DebugReady carries the arguments of the Debug Dialog, with the Core version
// that GET /api/info returned ("" when the request failed).
type DebugReady struct{ Args map[string]string }

type debugInfoReader interface {
	Info(ctx context.Context) (wire.Info, error)
}

func init() {
	RegisterHandlers(map[keys.Action]Handler{
		keys.ActSessionClear:        clearSession,
		keys.ActTodosClearCompleted: clearCompletedTodos,
		keys.ActTodosShowCompleted:  showCompletedTodos,
		keys.ActDebugInfo:           openDebugInfo,
	})
	RegisterEffect(effDebugInfo, func(ctx context.Context, r *Runner, e store.Effect) []any {
		args := map[string]string{}
		for k, v := range e.Args {
			args[k] = v
		}
		if ir, ok := r.API.(debugInfoReader); ok {
			cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
			defer cancel()
			if info, err := ir.Info(cctx); err == nil {
				args["core_version"] = info.Version
			}
		}
		return []any{DebugReady{Args: args}}
	})
	RegisterMsgHandler("debug_info", 0, func(_ *Model, _ Env, msg any) (Outcome, bool) {
		v, ok := msg.(DebugReady)
		if !ok {
			return Outcome{}, false
		}
		return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: dialogs.KindDebug, Args: v.Args}}}}, true
	})
	// A hide of completed todos ends when its session is closed (Requirement
	// 22.14): forget the sessions that are no longer an open tab.
	RegisterMsgHandler("todos22_forget", 1000, func(m *Model, _ Env, _ any) (Outcome, bool) {
		if store.HiddenTodoSessions() > 0 {
			open := map[string]bool{}
			for _, id := range m.tabs.Items {
				open[id] = true
			}
			store.ForgetHiddenTodos(func(id string) bool { return open[id] })
		}
		return Outcome{}, false
	})
}

// clearSession closes the active Session_Tab and shows the Home_View with an
// empty Composer. The agent, model and variant stay as they are, and the closed
// session stays in the session list (Requirements 22.11 and 22.12).
func clearSession(m *Model, env Env, _ keys.Action) Outcome {
	if m.st.Route.Kind != store.RouteSession || m.tabs.ActiveID() == "" {
		return infoToast(env, "No session is open.")
	}
	m.tabs.Close()
	store.ForgetHiddenTodos(func(id string) bool { return m.tabs.index(id) >= 0 })
	return navigateTo(store.Route{Kind: store.RouteHome})
}

func todosOf(env Env) (string, []store.TodoItem) {
	id := env.State.Route.SessionID
	if env.State.Route.Kind != store.RouteSession || id == "" || store.TodoSource == nil {
		return "", nil
	}
	return id, store.TodoSource(env.State, id)
}

func clearCompletedTodos(_ *Model, env Env, _ keys.Action) Outcome {
	id, items := todosOf(env)
	if !store.HasCompletedTodo(items) {
		return infoToast(env, "No completed todos")
	}
	store.HideCompletedTodos(id, items)
	return infoToast(env, "Completed todos hidden")
}

func showCompletedTodos(_ *Model, env Env, _ keys.Action) Outcome {
	id, _ := todosOf(env)
	if id == "" || !store.ShowCompletedTodos(id) {
		return infoToast(env, "No completed todos are hidden")
	}
	return infoToast(env, "Completed todos shown")
}

// openDebugInfo collects the local rows and asks for the Core version.
func openDebugInfo(m *Model, env Env, _ keys.Action) Outcome {
	st := env.State
	term := m.getenv("TERM_PROGRAM")
	if term == "" {
		term = m.getenv("TERM")
	}
	args := map[string]string{
		"tui_version": installedVersion(),
		"time":        env.Now.Format("2006-01-02 15:04:05 MST"),
		"os":          m.goos,
		"arch":        runtime.GOARCH,
		"terminal":    term,
		"color_depth": colorDepth(m.getenv),
		"size":        fmt.Sprintf("%dx%d", st.Size.Width, st.Size.Height),
	}
	model := st.Selection.Model
	if st.Route.Kind == store.RouteSession {
		args["session"] = st.Route.SessionID
		if ss := st.Sessions[st.Route.SessionID]; ss != nil && ss.Meta.Model != nil {
			model = *ss.Meta.Model
		}
	}
	if model.ModelID != "" {
		args["model"] = strings.Trim(model.ProviderID+"/"+model.ModelID, "/")
	}
	if m.scr != nil && len(m.scr.failures) > 0 {
		f := m.scr.failures[len(m.scr.failures)-1]
		status := "no answer"
		if f.Status > 0 {
			status = fmt.Sprint(f.Status)
		}
		args["request"] = strings.TrimSpace(f.Method + " " + f.Path + " " + status)
	}
	kv := make([]string, 0, 2*len(args))
	for k, v := range args {
		kv = append(kv, k, v)
	}
	return Outcome{Effects: []store.Effect{store.NewEffect(effDebugInfo, kv...)}}
}

func colorDepth(getenv func(string) string) string {
	ct := strings.ToLower(getenv("COLORTERM"))
	t := strings.ToLower(getenv("TERM"))
	switch {
	case getenv("NO_COLOR") != "":
		return "none"
	case ct == "truecolor" || ct == "24bit":
		return "24-bit"
	case strings.Contains(t, "256"):
		return "256 colors"
	case t == "" || t == "dumb":
		return "unknown"
	}
	return "16 colors"
}
