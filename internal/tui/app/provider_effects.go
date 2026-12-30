package app

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// Dialog kinds of the approvals, provider connection and search dialogs.
const (
	DialogApprovals     store.DialogKind = "approvals"
	DialogProvider      store.DialogKind = "provider"
	DialogProviderKey   store.DialogKind = "provider.key"
	DialogProviderLogin store.DialogKind = "provider.login"
	DialogProviderRetry store.DialogKind = "provider.retry"
	DialogSearch        store.DialogKind = "search"
)

// Effect kinds of the provider connection dialog, run through Runner.Custom.
const (
	// EffProviderLoginPoll polls the Core every 2 seconds for the login
	// started by the provider dialog (args: flow).
	EffProviderLoginPoll store.EffectKind = "provider_login_poll"
	// EffRefreshCatalog reloads the provider and model lists.
	EffRefreshCatalog store.EffectKind = "refresh_catalog"
)

// FileSearchTimeout bounds the Core file search of one keystroke so that the
// search dialog updates within 200 ms (Requirement 10.4).
const FileSearchTimeout = 150 * time.Millisecond

// DialogAPI is the part of *api.Client the approvals, provider and search
// dialogs use. *api.Client satisfies it; tests pass a fake.
type DialogAPI interface {
	PermissionRules(ctx context.Context, projectID string) ([]api.PermissionRule, error)
	CreateRule(ctx context.Context, in api.CreateRule) (api.PermissionRule, error)
	UpdateRule(ctx context.Context, id string, in api.UpdateRule) (api.PermissionRule, error)
	DeleteRule(ctx context.Context, id string) error
	Providers(ctx context.Context) ([]wire.ProviderEntry, error)
	ProviderAuth(ctx context.Context, provider string, cred api.Credential) error
	ProviderLogin(ctx context.Context) (api.DeviceStart, error)
	PollLogin(ctx context.Context) (api.DevicePoll, error)
	Models(ctx context.Context, providerID string) ([]wire.ModelEntry, error)
	Commands(ctx context.Context, sessionID string) ([]api.CommandInfo, error)
	FindFiles(ctx context.Context, sessionID, query string, limit int) ([]string, error)
}

var _ DialogAPI = (*api.Client)(nil)

// maxPollErrors is the number of failed polls in a row after which a login
// is reported as failed. Until then a failed poll counts as still pending.
const maxPollErrors = 5

// DialogEffects owns the Core access, the clock and the login flow of the
// approvals, provider connection and search dialogs.
type DialogEffects struct {
	API DialogAPI
	// Now returns the current time; nil uses time.Now.
	Now func() time.Time
	// Sleep waits for d or until ctx is done; nil uses a timer that also ends
	// when the user cancels the login.
	Sleep func(ctx context.Context, d time.Duration) error
	// Browser opens the login address and Clipboard copies it. Remote
	// reports a terminal reached over SSH, where the browser of the server
	// is not the user's: the login prompt then copies the address instead
	// of opening it. Nil leaves the action out.
	Browser   func(url string) error
	Clipboard func(text string) error
	Remote    func() bool

	mu   sync.Mutex
	flow *loginFlow
	seq  int
}

// loginFlow is one running login.
type loginFlow struct {
	id      string
	started time.Time
	done    chan struct{} // closed on cancel
	once    sync.Once
	mu      sync.Mutex
	stopped bool
}

func (f *loginFlow) cancel() {
	f.once.Do(func() {
		f.mu.Lock()
		f.stopped = true
		f.mu.Unlock()
		close(f.done)
	})
}

func (f *loginFlow) cancelled() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.stopped
}

// RegisterProviderDialogs registers the approvals, provider connection and
// search dialogs in reg and the effects they need in r.Custom. It returns the
// DialogEffects so that callers can set the clock in tests.
func RegisterProviderDialogs(reg *Registry, r *Runner, a DialogAPI) *DialogEffects {
	e := &DialogEffects{API: a}
	reg.Dialog(DialogApprovals, e.approvals)
	reg.Dialog(DialogProvider, e.providerList)
	reg.Dialog(DialogProviderKey, e.providerKey)
	reg.Dialog(DialogProviderLogin, e.providerLogin)
	reg.Dialog(DialogProviderRetry, e.providerRetry)
	reg.Dialog(DialogSearch, e.search)
	intelEffects.Store(e)
	if r != nil {
		if r.Custom == nil {
			r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
		}
		r.Custom[EffProviderLoginPoll] = e.pollLogin
		r.Custom[EffRefreshCatalog] = e.refreshCatalog
	}
	return e
}

func (e *DialogEffects) now() time.Time {
	if e.Now != nil {
		return e.Now()
	}
	return time.Now()
}

func (e *DialogEffects) nowMS() int64 { return e.now().UnixMilli() }

// coreErr marks a failure that is not an answer of the Core as an unreachable
// Core, so that dialogs say so (Requirement 11.8).
func coreErr(err error) error {
	if err == nil {
		return nil
	}
	var ae *api.APIError
	if errors.As(err, &ae) {
		return err
	}
	return fmt.Errorf("%w: %v", dialogs.ErrCoreUnreachable, err)
}

func (e *DialogEffects) toast(level store.ToastLevel, text string) store.ToastShown {
	return store.ToastShown{Level: level, Text: store.ErrorToastText(dialogs.Redact(text)), At: e.nowMS()}
}

func callCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), dialogs.CallTimeout)
}

// ---- approvals ----

type ruleBackend struct {
	api       DialogAPI
	projectID string
}

func toRule(r api.PermissionRule) dialogs.Rule {
	return dialogs.Rule{ID: r.ID, Tool: r.Tool, Pattern: r.Pattern}
}

func (b ruleBackend) List(ctx context.Context) ([]dialogs.Rule, error) {
	list, err := b.api.PermissionRules(ctx, b.projectID)
	if err != nil {
		return nil, coreErr(err)
	}
	out := make([]dialogs.Rule, len(list))
	for i, r := range list {
		out[i] = toRule(r)
	}
	return out, nil
}

func (b ruleBackend) Create(ctx context.Context, tool, pattern string) (dialogs.Rule, error) {
	r, err := b.api.CreateRule(ctx, api.CreateRule{ProjectID: b.projectID, Tool: tool, Pattern: pattern})
	return toRule(r), coreErr(err)
}

func (b ruleBackend) Update(ctx context.Context, id, tool, pattern string) (dialogs.Rule, error) {
	r, err := b.api.UpdateRule(ctx, id, api.UpdateRule{Tool: tool, Pattern: pattern})
	return toRule(r), coreErr(err)
}

func (b ruleBackend) Delete(ctx context.Context, id string) error {
	return coreErr(b.api.DeleteRule(ctx, id))
}

func projectOf(env Env, d store.DialogState) string {
	if id := d.Args["project_id"]; id != "" {
		return id
	}
	if ss := env.State.Sessions[env.State.Route.SessionID]; ss != nil {
		return ss.Meta.ProjectID
	}
	return ""
}

func (e *DialogEffects) approvals(env Env, d store.DialogState) *DialogEntry {
	b := ruleBackend{api: e.API, projectID: projectOf(env, d)}
	ctx, cancel := callCtx()
	defer cancel()
	rules, err := b.List(ctx)
	if err != nil {
		return &DialogEntry{Dialog: dialogs.NewAlert("Permission rules", dialogs.ErrText("Could not load the permission rules", err))}
	}
	return &DialogEntry{Dialog: dialogs.NewApprovals(b, rules)}
}

// ---- provider connection ----

func (e *DialogEffects) providerList(env Env, d store.DialogState) *DialogEntry {
	var items []dialogs.ProviderItem
	loadErr := ""
	ctx, cancel := callCtx()
	defer cancel()
	list, err := e.API.Providers(ctx)
	if err != nil {
		loadErr = dialogs.ErrText("Could not load the providers", coreErr(err))
		list = env.State.Models.Providers // last known list, marks may be stale
	}
	names := map[string]string{}
	for _, p := range list {
		items = append(items, dialogs.ProviderItem{ID: p.ID, Name: p.Name, Connected: p.HasCredentials})
		names[p.ID] = p.Name
	}
	return &DialogEntry{
		Dialog: dialogs.NewProviderList(items, loadErr),
		Done: func(env Env, r dialogs.Result) Outcome {
			id, _ := r.Value.(string)
			if !r.Accepted {
				return Outcome{}
			}
			switch id {
			case dialogs.RetryLoadID:
				return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{Kind: DialogProvider}}}}
			case dialogs.LoginItemID:
				return e.startLogin()
			}
			return Outcome{Msgs: []any{store.DialogOpened{Dialog: store.DialogState{
				Kind: DialogProviderKey, Args: map[string]string{"provider": id, "name": names[id]},
			}}}}
		},
	}
}

// providerKey asks for the API key of one provider in a masked input.
func (e *DialogEffects) providerKey(env Env, d store.DialogState) *DialogEntry {
	id, name := d.Args["provider"], d.Args["name"]
	if name == "" {
		name = id
	}
	submit := func(secret string) error {
		ctx, cancel := callCtx()
		defer cancel()
		return coreErr(e.API.ProviderAuth(ctx, id, api.Credential{Type: "key", Key: secret}))
	}
	return &DialogEntry{
		Dialog: dialogs.NewSecretPrompt(name+": API key", submit),
		Done: func(env Env, r dialogs.Result) Outcome {
			if !r.Accepted {
				return Outcome{}
			}
			return Outcome{
				Msgs:    []any{e.toast(store.ToastSuccess, name+" is connected")},
				Effects: []store.Effect{store.NewEffect(EffRefreshCatalog)},
			}
		},
	}
}

// startLogin starts the Core login and opens the prompt that shows its URL
// and code, or the retry dialog when the Core cannot start it.
func (e *DialogEffects) startLogin() Outcome {
	ctx, cancel := callCtx()
	defer cancel()
	ds, err := e.API.ProviderLogin(ctx)
	if err != nil {
		reason := dialogs.ErrText("Could not start the sign-in", coreErr(err))
		return Outcome{Msgs: []any{
			e.toast(store.ToastError, reason),
			store.DialogOpened{Dialog: store.DialogState{Kind: DialogProviderRetry, Args: map[string]string{"reason": reason}}},
		}}
	}
	url := ds.VerificationURIComplete
	if url == "" {
		url = ds.VerificationURI
	}
	e.mu.Lock()
	if e.flow != nil {
		e.flow.cancel() // a new login replaces the old one, as the Core does
	}
	e.seq++
	f := &loginFlow{id: strconv.Itoa(e.seq), started: e.now(), done: make(chan struct{})}
	e.flow = f
	e.mu.Unlock()
	return Outcome{
		Msgs: []any{store.DialogOpened{Dialog: store.DialogState{
			Kind: DialogProviderLogin, Args: map[string]string{"url": url, "code": ds.UserCode, "flow": f.id},
		}}},
		Effects: []store.Effect{store.NewEffect(EffProviderLoginPoll, "flow", f.id)},
	}
}

// CancelLogin cancels the running login, as esc in the login prompt does.
func (e *DialogEffects) CancelLogin() {
	e.mu.Lock()
	f := e.flow
	e.mu.Unlock()
	if f != nil {
		f.cancel()
	}
}

func (e *DialogEffects) providerLogin(_ Env, d store.DialogState) *DialogEntry {
	url := d.Args["url"]
	p := &dialogs.LoginPrompt{
		Title:  "Connect to Bellu Intel",
		URL:    url,
		Code:   d.Args["code"],
		Cancel: e.CancelLogin,
	}
	if e.Clipboard != nil {
		p.Copy = func() string {
			if e.Clipboard(url) != nil {
				return "Could not copy the address. Select it with the mouse instead."
			}
			return "Copied the address to your clipboard. Paste it in your browser."
		}
	}
	if e.Browser != nil {
		p.Open = func() string {
			if e.Browser(url) != nil {
				if p.Copy != nil {
					return "Could not open a browser. " + p.Copy()
				}
				return "Could not open a browser. Open the address yourself."
			}
			return "Opened the address in your browser."
		}
	}
	// Start the sign-in right away: open the browser on this machine, or
	// copy the address when the terminal is reached over SSH, since the
	// browser of the server would not be the user's.
	switch {
	case e.Remote != nil && e.Remote() && p.Copy != nil:
		p.Note = p.Copy()
	case p.Open != nil:
		open := e.Browser
		go func() { _ = open(url) }()
		p.Note = "Opening your browser. If it does not open, press c to copy the address."
	}
	return &DialogEntry{Dialog: p}
}

func (e *DialogEffects) providerRetry(_ Env, d store.DialogState) *DialogEntry {
	return &DialogEntry{
		Dialog: &dialogs.LoginFailed{Title: "Sign-in failed", Reason: d.Args["reason"]},
		Done: func(_ Env, r dialogs.Result) Outcome {
			if !r.Accepted {
				return Outcome{}
			}
			return e.startLogin()
		},
	}
}

func (e *DialogEffects) flowByID(id string) *loginFlow {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.flow != nil && e.flow.id == id {
		return e.flow
	}
	return nil
}

func (e *DialogEffects) wait(ctx context.Context, f *loginFlow, d time.Duration) error {
	if e.Sleep != nil {
		return e.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-f.done:
		return nil
	case <-t.C:
		return nil
	}
}

// loginStatus maps a Core poll answer to the poll status and, for a failure,
// the reason to show.
func loginStatus(result string) (store.LoginStatus, string) {
	switch result {
	case "connected":
		return store.LoginComplete, ""
	case "denied":
		return store.LoginFailed, "The sign-in was denied."
	case "expired":
		return store.LoginFailed, "The sign-in code expired."
	}
	return store.LoginPending, ""
}

// pollLogin runs the poll loop of one login: every 2 seconds it asks the Core
// and applies store.LoginPollStep until the login completes, fails, is
// cancelled or 10 minutes pass. It returns the messages that close the login
// prompt and report the outcome (Requirements 11.5 to 11.7).
func (e *DialogEffects) pollLogin(ctx context.Context, eff store.Effect) []any {
	f := e.flowByID(eff.Args["flow"])
	if f == nil {
		return nil
	}
	defer func() {
		e.mu.Lock()
		if e.flow == f {
			e.flow = nil
		}
		e.mu.Unlock()
	}()
	failures := 0
	for {
		if err := e.wait(ctx, f, time.Duration(store.LoginPollIntervalMS)*time.Millisecond); err != nil {
			return nil // the program is ending
		}
		status, reason := store.LoginPending, ""
		if !f.cancelled() {
			pctx, cancel := context.WithTimeout(ctx, dialogs.CallTimeout)
			res, err := e.API.PollLogin(pctx)
			cancel()
			switch {
			case err == nil:
				failures = 0
				status, reason = loginStatus(res.Result)
			case ctx.Err() != nil:
				return nil
			default:
				failures++
				if failures >= maxPollErrors {
					status, reason = store.LoginFailed, dialogs.ErrText("The sign-in could not be checked", coreErr(err))
				}
			}
		}
		elapsed := e.now().Sub(f.started).Milliseconds()
		switch store.LoginPollStep(f.cancelled(), status, elapsed) {
		case store.LoginContinue:
			continue
		case store.LoginDone:
			out := []any{store.DialogClosed{}, e.toast(store.ToastSuccess, "Connected to Bellu Intel"), IntelConnected{}}
			return append(out, e.catalogMsgs(ctx)...)
		case store.LoginFail:
			return e.loginFailed(reason)
		case store.LoginCancel:
			return e.loginFailed("The sign-in was cancelled.")
		default: // store.LoginTimeout
			return e.loginFailed("The sign-in timed out after 10 minutes.")
		}
	}
}

func (e *DialogEffects) loginFailed(reason string) []any {
	reason = dialogs.Redact(reason)
	return []any{
		store.DialogClosed{},
		e.toast(store.ToastError, reason),
		store.DialogOpened{Dialog: store.DialogState{Kind: DialogProviderRetry, Args: map[string]string{"reason": reason}}},
	}
}

// catalogMsgs reloads providers and models. A failure returns nothing; the
// previous lists stay.
func (e *DialogEffects) catalogMsgs(ctx context.Context) []any {
	cctx, cancel := context.WithTimeout(ctx, dialogs.CallTimeout)
	defer cancel()
	provs, err := e.API.Providers(cctx)
	if err != nil {
		return nil
	}
	models, err := e.API.Models(cctx, "")
	if err != nil {
		return nil
	}
	return []any{store.CatalogLoaded{Providers: provs, Models: models}}
}

func (e *DialogEffects) refreshCatalog(ctx context.Context, _ store.Effect) []any {
	return e.catalogMsgs(ctx)
}

// ---- search ----

// Destination is a navigation destination of the Web_App, in route order.
type Destination struct{ ID, Title string }

// Destinations lists the navigation destinations in Web_App route order
// (Requirement 10.1).
var Destinations = []Destination{
	{"home", "Home"},
	{"session", "Session"},
	{PageFindings, "Security Findings"},
	{PageBOM, "Security BOM"},
	{PageScanners, "Security Scanners"},
	{PageCustomize, "Customize"},
	{PageProjects, "Projects"},
	{PageSettings, "Settings"},
}

func (e *DialogEffects) search(env Env, _ store.DialogState) *DialogEntry {
	st := env.State
	src := dialogs.SearchSource{}
	for _, s := range st.SessionList {
		title := s.Title
		if title == "" {
			title = s.ID
		}
		src.Sessions = append(src.Sessions, dialogs.SearchEntry{ID: s.ID, Title: title})
	}
	for _, d := range Destinations {
		src.Destinations = append(src.Destinations, dialogs.SearchEntry{ID: d.ID, Title: d.Title})
	}
	sid := st.Route.SessionID
	src.LoadCommands = func() ([]dialogs.SearchEntry, error) {
		ctx, cancel := callCtx()
		defer cancel()
		list, err := e.API.Commands(ctx, sid)
		if err != nil {
			return nil, coreErr(err)
		}
		out := make([]dialogs.SearchEntry, len(list))
		for i, c := range list {
			out[i] = dialogs.SearchEntry{ID: c.Name, Title: "/" + c.Name, Detail: c.Description}
		}
		return out, nil
	}
	if sid != "" {
		src.Files = func(q string) ([]dialogs.SearchEntry, error) {
			ctx, cancel := context.WithTimeout(context.Background(), FileSearchTimeout)
			defer cancel()
			paths, err := e.API.FindFiles(ctx, sid, q, dialogs.MaxPerGroup)
			if err != nil {
				return nil, coreErr(err)
			}
			paths = composer.RankPaths(paths) // frecency order (Requirement 22.74)
			out := make([]dialogs.SearchEntry, len(paths))
			for i, p := range paths {
				out[i] = dialogs.SearchEntry{ID: p, Title: p}
			}
			return out, nil
		}
	}
	return &DialogEntry{
		Dialog: dialogs.NewSearch(src),
		Done: func(env Env, r dialogs.Result) Outcome {
			c, ok := r.Value.(dialogs.SearchChoice)
			if !r.Accepted || !ok {
				return Outcome{}
			}
			return e.open(env, c)
		},
	}
}

// open acts on a chosen search result.
func (e *DialogEffects) open(env Env, c dialogs.SearchChoice) Outcome {
	nav := func(r store.Route) Outcome { return Outcome{Msgs: []any{store.Navigate{Route: r}}} }
	switch c.Group {
	case dialogs.GroupSessions:
		return nav(store.Route{Kind: store.RouteSession, SessionID: c.ID})
	case dialogs.GroupDestinations:
		switch c.ID {
		case "home":
			return nav(store.Route{Kind: store.RouteHome})
		case "session":
			if env.State.Route.Kind == store.RouteSession {
				return Outcome{}
			}
			if l := env.State.SessionList; len(l) > 0 {
				return nav(store.Route{Kind: store.RouteSession, SessionID: l[0].ID})
			}
			return Outcome{Msgs: []any{e.toast(store.ToastInfo, "There is no session to open.")}}
		}
		return nav(store.Route{Kind: store.RoutePage, Page: c.ID})
	case dialogs.GroupFiles:
		composer.RecordPath(c.ID) // Requirement 22.73
		if env.Composer != nil {
			env.Composer.Insert("@" + c.ID + " ")
		}
	case dialogs.GroupCommands:
		if env.Composer != nil {
			env.Composer.Insert("/" + c.ID + " ")
		}
	}
	return Outcome{}
}
