package golden

// Golden frames of the extended parity features (Requirement 20): find bar,
// jump, subagent picker, stash list, error details, image preview, tab strip,
// which-key panel and the missing directory screen.

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/keys"
	"github.com/dhana0123/bellu-code/internal/tui/prefs"
	"github.com/dhana0123/bellu-code/internal/tui/statefiles"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/theme"
	"github.com/dhana0123/bellu-code/internal/tui/views/home"
	"github.com/dhana0123/bellu-code/internal/tui/views/pages"
	"github.com/dhana0123/bellu-code/internal/tui/views/session"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// newExtApp is newApp plus the shell effects and the extended dialogs, wired
// as cmd/bellu buildTUIRegistry does. noColor drives the image preview and
// stash holds the stash entries.
func newExtApp(t *testing.T, sz size, noColor bool, stash *statefiles.Store, init ...func(*store.State)) *app.Headless {
	t.Helper()
	client := fakeCore(t)
	th, err := theme.NewActive()
	if err != nil {
		t.Fatal(err)
	}
	prof := theme.Profile{Mode: theme.Dark, Depth: theme.Truecolor, Theme: th.Theme()}
	reg := app.NewRegistry()
	runner := &app.Runner{API: client, Sleep: func(context.Context, time.Duration) error { return errors.New("no timers in golden tests") }}
	scope := home.Scope{Path: fixedDir}
	ctrl := home.NewController(client, scope, nil)
	ctrl.Register(runner)
	home.Register(reg, home.New(ctrl, home.Options{
		Version: "0.0.0-test", Path: fixedDir, Scope: scope, ProviderDialog: app.DialogProvider,
	}))
	session.Register(reg, session.Deps{Files: statefiles.NewMemory(), Profile: prof})
	app.RegisterSessionEffects(runner, app.SessionEffects{API: client, Dir: t.TempDir()})
	app.RegisterCoreDialogs(reg, app.CoreDialogs{})
	app.RegisterCoreDialogEffects(runner, &app.CoreDialogEffects{API: client,
		ConfigPaths: func() []string { return []string{"/home/u/.config/bellu/bellu.json"} }})
	app.RegisterProviderDialogs(reg, runner, client)
	app.RegisterShellEffects(runner, app.ShellEffects{})
	app.RegisterExtendedDialogs(reg, runner, app.ExtendedDialogs{API: client, Stash: stash, NoColor: func() bool { return noColor }})
	app.RegisterPanels(reg, app.Panels{Profile: prof})
	app.RegisterPanelEffects(runner, &app.PanelEffects{API: client})
	pages.Register(reg, pages.Options{})
	app.RegisterPageEffects(runner, client)
	h := app.NewHeadless(app.Options{Registry: reg, Runner: runner, Prefs: prefs.Default(), Init: func(st *store.State) {
		for _, f := range init {
			f(st)
		}
	}}, sz.w, sz.h)
	h.SendAll(
		api.StreamConnMsg{State: api.StreamConnected},
		store.CatalogLoaded{Providers: providerEntries, Models: modelEntries},
		store.SessionsLoaded{Sessions: sessionInfos},
	)
	return h
}

func typeText(h *app.Headless, s string) {
	for _, r := range s {
		h.Send(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func chatMessages() []wire.MessageWithParts {
	return []wire.MessageWithParts{
		message("m1", "user", 1, text("p1", "m1", "Why does the parser drop the last token?")),
		message("m2", "assistant", 2, text("p2", "m2", "The loop stops one early. The parser needs one more step.")),
		message("m3", "user", 3, text("p3", "m3", "Fix the parser and add a test for the last token.")),
		message("m4", "assistant", 4, text("p4", "m4", "Done: the parser now reads the final token.")),
	}
}

func openDialog(h *app.Headless, kind store.DialogKind) {
	h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: kind, Args: map[string]string{"session_id": session1}}})
}

func syntheticPNG() string {
	img := image.NewRGBA(image.Rect(0, 0, 16, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 16), G: uint8(y * 32), B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		panic(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestExtFindBar(t *testing.T) {
	eachSize(t, "ext_find_bar", func(t *testing.T, sz size) *app.Headless {
		h := newExtApp(t, sz, false, statefiles.NewMemory())
		openSession(h, chatMessages()...)
		h.Send(app.RunAction{Action: keys.ActFind})
		typeText(h, "parser")
		return h
	})
}

func TestExtJump(t *testing.T) {
	eachSize(t, "ext_jump", func(t *testing.T, sz size) *app.Headless {
		h := newExtApp(t, sz, false, statefiles.NewMemory())
		openSession(h, chatMessages()...)
		openDialog(h, app.DialogJump)
		return h
	})
}

func TestExtSubagents(t *testing.T) {
	eachSize(t, "ext_subagents", func(t *testing.T, sz size) *app.Headless {
		h := newExtApp(t, sz, false, statefiles.NewMemory())
		openSession(h, chatMessages()...)
		for i, title := range []string{"Explore the tokenizer", "Review the parser change"} {
			h.Send(store.SessionCreated{Data: wire.SessionData{Session: wire.SessionInfo{
				ID: "child" + itoa(i+1), ParentID: session1, Title: title, ProjectID: "p1", Agent: "review",
				Directory: fixedDir, TimeCreated: baseMS - 30000, TimeUpdated: baseMS - 20000}}})
		}
		openDialog(h, app.DialogSubagents)
		return h
	})
}

func TestExtStash(t *testing.T) {
	eachSize(t, "ext_stash", func(t *testing.T, sz size) *app.Headless {
		st := statefiles.NewMemory()
		at := time.Date(2025, 1, 1, 12, 0, 0, 0, time.UTC)
		st.StashPush(statefiles.StashEntry{Text: "refactor the lexer\nthen the parser", At: at.Add(-3 * time.Hour)})
		st.StashPush(statefiles.StashEntry{Text: "write release notes", At: at.Add(-5 * time.Minute)})
		h := newExtApp(t, sz, false, st)
		openSession(h, chatMessages()...)
		openDialog(h, app.DialogStash)
		return h
	})
}

func TestExtErrorDetails(t *testing.T) {
	eachSize(t, "ext_error_details", func(t *testing.T, sz size) *app.Headless {
		h := newExtApp(t, sz, false, statefiles.NewMemory())
		openSession(h, chatMessages()...)
		h.Send(store.SessionError{Data: wire.SessionErrorData{SessionID: session1, ProviderID: "acme", ModelID: "m1",
			Error: []byte(`{"name":"APIError","message":"rate limit exceeded, retry in 30 s","status":429,"body":"{\"error\":\"too many requests\"}"}`)}})
		h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: app.DialogErrorDetails, Args: map[string]string{
			"session_id": session1,
			"text":       "APIError\nHTTP 429\n\nrate limit exceeded, retry in 30 s\n\nResponse body:\n{\"error\":\"too many requests\"}",
		}}})
		return h
	})
}

func TestExtImagePreview(t *testing.T) {
	for _, noColor := range []bool{false, true} {
		noColor := noColor
		name := "ext_image_color"
		if noColor {
			name = "ext_image_nocolor"
		}
		t.Run(name, func(t *testing.T) {
			eachSize(t, name, func(t *testing.T, sz size) *app.Headless {
				h := newExtApp(t, sz, noColor, statefiles.NewMemory())
				msgs := chatMessages()
				msgs[0].Parts = append(msgs[0].Parts, part("pf", "m1", "file",
					map[string]string{"mime": "image/png", "filename": "shot.png", "url": syntheticPNG()}))
				openSession(h, msgs...)
				h.Send(store.DialogOpened{Dialog: store.DialogState{Kind: app.DialogImage,
					Args: map[string]string{"session_id": session1, "message_id": "m1"}}})
				return h
			})
		})
	}
}

func TestExtTabStrip(t *testing.T) {
	eachSize(t, "ext_tab_strip", func(t *testing.T, sz size) *app.Headless {
		h := newExtApp(t, sz, false, statefiles.NewMemory())
		openSession(h, chatMessages()...)
		for _, id := range []string{"s2", "s3"} {
			h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: id}})
		}
		h.Send(app.RunAction{Action: keys.ActTabPrev})
		return h
	})
}

func TestExtWhichKey(t *testing.T) {
	eachSize(t, "ext_which_key", func(t *testing.T, sz size) *app.Headless {
		h := newExtApp(t, sz, false, statefiles.NewMemory())
		openSession(h, chatMessages()...)
		h.Send(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
		return h
	})
}

func TestExtMissingDirectory(t *testing.T) {
	eachSize(t, "ext_missing_dir", func(t *testing.T, sz size) *app.Headless {
		gone := wire.SessionInfo{ID: "gone", Title: "Old work", ProjectID: "p1", Agent: "build",
			Directory: "/home/u/removed", DirectoryMissing: true, TimeCreated: baseMS - 1000, TimeUpdated: baseMS - 1000}
		h := newExtApp(t, sz, false, statefiles.NewMemory(), func(st *store.State) {
			st.Sessions["gone"] = &store.SessionState{Meta: gone}
		})
		h.Send(store.Navigate{Route: store.Route{Kind: store.RouteSession, SessionID: "gone"}})
		return h
	})
}
