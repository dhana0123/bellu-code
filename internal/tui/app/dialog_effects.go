package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/term"
	"github.com/dhana0123/bellu-code/internal/tui/views/dialogs"
	"github.com/dhana0123/bellu-code/internal/tui/views/panels"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// FavoriteModelsKey is the Core configuration key that holds the favorite
// models, a list of "provider/model" ids. The Core is the source of truth; a
// toggle shows only after the Core confirmed it (Requirement 6.12).
const FavoriteModelsKey = "favorite_models"

// CoreDialogAPI is the part of *api.Client the core dialogs use. *api.Client
// satisfies it; tests pass a fake.
type CoreDialogAPI interface {
	Info(ctx context.Context) (wire.Info, error)
	Providers(ctx context.Context) ([]wire.ProviderEntry, error)
	Models(ctx context.Context, providerID string) ([]wire.ModelEntry, error)
	Agents(ctx context.Context) ([]wire.AgentEntry, error)
	AllSessions(ctx context.Context) ([]wire.SessionInfo, error)
	Config(ctx context.Context) (api.Config, error)
	PatchConfig(ctx context.Context, patch map[string]any) (api.Config, error)
	MCP(ctx context.Context) ([]api.MCPStatus, error)
	Commands(ctx context.Context, sessionID string) ([]api.CommandInfo, error)
	Skills(ctx context.Context) ([]api.SkillInfo, error)
}

var _ CoreDialogAPI = (*api.Client)(nil)

// CoreDialogEffects runs the effects of the palette, model, agent, session list,
// theme, status and message dialogs.
type CoreDialogEffects struct {
	API CoreDialogAPI
	// Now returns the current time; nil uses time.Now.
	Now func() time.Time
	// Clipboard is used by the copy action; the zero value copies through the
	// platform commands only.
	Clipboard term.ClipboardEnv
	// ConfigPaths returns the configuration files that were loaded; nil means
	// none are reported.
	ConfigPaths func() []string
	// StatusTimeout bounds the status data; zero uses dialogs.StatusTimeout.
	StatusTimeout time.Duration
}

// RegisterCoreDialogEffects adds the handlers of e to r.Custom.
func RegisterCoreDialogEffects(r *Runner, e *CoreDialogEffects) {
	if r.Custom == nil {
		r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	r.Custom[dialogs.EffLoadModels] = e.loadModels
	r.Custom[dialogs.EffToggleFavorite] = e.toggleFavorite
	r.Custom[dialogs.EffLoadAgents] = e.loadAgents
	r.Custom[dialogs.EffLoadSessionList] = e.loadSessionList
	r.Custom[dialogs.EffLoadStatus] = e.loadStatus
	r.Custom[dialogs.EffCopyText] = e.copyText
}

func (e *CoreDialogEffects) now() int64 {
	if e.Now != nil {
		return e.Now().UnixMilli()
	}
	return time.Now().UnixMilli()
}

func (e *CoreDialogEffects) toast(level store.ToastLevel, text string) store.Msg {
	return store.ToastShown{Level: level, Text: store.ErrorToastText(text), At: e.now()}
}

// ---- favorites ----

// ParseFavorites reads the favorite list of a Core configuration. ok is false
// when the configuration has no such key.
func ParseFavorites(cfg api.Config) (refs []wire.ModelRef, ok bool) {
	raw, has := cfg[FavoriteModelsKey]
	if !has {
		return nil, false
	}
	var ids []string
	if json.Unmarshal(raw, &ids) != nil {
		return nil, false
	}
	refs = []wire.ModelRef{}
	for _, id := range ids {
		if p, m, found := strings.Cut(id, "/"); found && p != "" && m != "" {
			refs = append(refs, wire.ModelRef{ProviderID: p, ModelID: m})
		}
	}
	return refs, true
}

func favoriteIDs(refs []wire.ModelRef) []string {
	ids := make([]string, 0, len(refs))
	for _, r := range refs {
		ids = append(ids, r.ProviderID+"/"+r.ModelID)
	}
	return ids
}

func (e *CoreDialogEffects) loadModels(ctx context.Context, _ store.Effect) []any {
	cctx, cancel := context.WithTimeout(ctx, dialogs.CallTimeout)
	defer cancel()
	provs, err := e.API.Providers(cctx)
	if err != nil {
		return []any{dialogs.ModelsFailed{Err: dialogs.Redact(err.Error())}}
	}
	models, err := e.API.Models(cctx, "")
	if err != nil {
		return []any{dialogs.ModelsFailed{Err: dialogs.Redact(err.Error())}}
	}
	out := dialogs.ModelsLoaded{Providers: provs, Models: models}
	if cfg, err := e.API.Config(cctx); err == nil {
		out.Favorites, out.FavoritesKnown = ParseFavorites(cfg)
		if !out.FavoritesKnown {
			out.Favorites, out.FavoritesKnown = []wire.ModelRef{}, true // nothing saved yet
		}
	}
	return []any{store.CatalogLoaded{Providers: provs, Models: models}, out}
}

func (e *CoreDialogEffects) toggleFavorite(ctx context.Context, eff store.Effect) []any {
	ref := wire.ModelRef{ProviderID: eff.Args["provider_id"], ModelID: eff.Args["model_id"]}
	on := eff.Args["on"] == "true"
	fail := func(err error) []any {
		return []any{dialogs.FavoriteResult{Ref: ref, On: on, Err: dialogs.Redact(err.Error())}}
	}
	cctx, cancel := context.WithTimeout(ctx, dialogs.CallTimeout)
	defer cancel()
	cfg, err := e.API.Config(cctx)
	if err != nil {
		return fail(err)
	}
	cur, _ := ParseFavorites(cfg)
	next := make([]wire.ModelRef, 0, len(cur)+1)
	for _, r := range cur {
		if r != ref {
			next = append(next, r)
		}
	}
	if on {
		next = append(next, ref)
	}
	saved, err := e.API.PatchConfig(cctx, map[string]any{FavoriteModelsKey: favoriteIDs(next)})
	if err != nil {
		return fail(err)
	}
	if confirmed, ok := ParseFavorites(saved); ok {
		next = confirmed
	}
	return []any{dialogs.FavoriteResult{Ref: ref, On: on, Favorites: next}}
}

// ---- agents and sessions ----

func (e *CoreDialogEffects) loadAgents(ctx context.Context, _ store.Effect) []any {
	cctx, cancel := context.WithTimeout(ctx, dialogs.CallTimeout)
	defer cancel()
	list, err := e.API.Agents(cctx)
	if err != nil {
		return []any{dialogs.AgentsFailed{Err: dialogs.Redact(err.Error())}}
	}
	return []any{dialogs.AgentsLoaded{Agents: list}}
}

func (e *CoreDialogEffects) loadSessionList(ctx context.Context, _ store.Effect) []any {
	list, err := e.API.AllSessions(ctx)
	if err != nil {
		return nil // the list from the state stays
	}
	return []any{dialogs.SessionsListed{Sessions: list}}
}

// ---- status ----

func (e *CoreDialogEffects) loadStatus(ctx context.Context, _ store.Effect) []any {
	timeout := e.StatusTimeout
	if timeout <= 0 {
		timeout = dialogs.StatusTimeout
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	fetch := map[string]func(context.Context) ([]string, error){
		dialogs.SectionCore:      e.statusCore,
		dialogs.SectionProviders: e.statusProviders,
		dialogs.SectionMCP:       e.statusMCP,
		dialogs.SectionPlugins:   e.statusPlugins,
		dialogs.SectionConfig:    e.statusConfig,
	}
	names := dialogs.StatusSectionNames()
	type result struct {
		i   int
		sec dialogs.StatusSection
	}
	ch := make(chan result, len(names))
	for i, name := range names {
		go func(i int, name string) {
			lines, err := fetch[name](cctx)
			sec := dialogs.StatusSection{Name: name, Lines: lines}
			if err != nil {
				sec.Lines, sec.Err = nil, dialogs.Redact(err.Error())
			}
			ch <- result{i, sec}
		}(i, name)
	}
	secs := make([]dialogs.StatusSection, len(names))
	got := make([]bool, len(names))
wait:
	for n := 0; n < len(names); n++ {
		select {
		case r := <-ch:
			secs[r.i], got[r.i] = r.sec, true
		case <-cctx.Done():
			break wait
		}
	}
	for i, name := range names {
		if !got[i] {
			secs[i] = dialogs.StatusSection{Name: name, Err: "no answer within " + shortDuration(timeout)}
		}
	}
	return []any{dialogs.StatusLoaded{Sections: secs}}
}

func shortDuration(d time.Duration) string {
	if d >= time.Second && d%time.Second == 0 {
		return fmt.Sprintf("%d s", int(d/time.Second))
	}
	return d.String()
}

func (e *CoreDialogEffects) statusCore(ctx context.Context) ([]string, error) {
	info, err := e.API.Info(ctx)
	if err != nil {
		return nil, err
	}
	lines := []string{"Version " + info.Version}
	return append(lines, info.Notices...), nil
}

func (e *CoreDialogEffects) statusProviders(ctx context.Context) ([]string, error) {
	list, err := e.API.Providers(ctx)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, p := range list {
		if !p.HasCredentials && !p.Usable {
			continue
		}
		name := p.Name
		if name == "" {
			name = p.ID
		}
		state := "connected"
		if !p.Usable {
			state = "credentials stored, not usable"
		}
		lines = append(lines, name+"  "+state)
	}
	return lines, nil
}

func (e *CoreDialogEffects) statusMCP(ctx context.Context) ([]string, error) {
	list, err := e.API.MCP(ctx)
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, s := range list {
		line := fmt.Sprintf("%s  %s", s.Name, s.Status)
		if s.Tools > 0 {
			line += fmt.Sprintf(" (%d tools)", s.Tools)
		}
		if s.Error != "" {
			line += ": " + s.Error
		}
		lines = append(lines, line)
	}
	return lines, nil
}

// statusPlugins lists the plugins that contribute commands or skills.
func (e *CoreDialogEffects) statusPlugins(ctx context.Context) ([]string, error) {
	seen := map[string]bool{}
	cmds, cerr := e.API.Commands(ctx, "")
	for _, c := range cmds {
		if c.Plugin != "" {
			seen[c.Plugin] = true
		}
	}
	skills, serr := e.API.Skills(ctx)
	for _, s := range skills {
		if s.Plugin != "" {
			seen[s.Plugin] = true
		}
	}
	if cerr != nil && serr != nil {
		return nil, cerr
	}
	lines := make([]string, 0, len(seen))
	for n := range seen {
		lines = append(lines, n)
	}
	sort.Strings(lines)
	return lines, nil
}

func (e *CoreDialogEffects) statusConfig(context.Context) ([]string, error) {
	if e.ConfigPaths == nil {
		return nil, nil
	}
	return e.ConfigPaths(), nil
}

// ---- copy ----

func (e *CoreDialogEffects) copyText(_ context.Context, eff store.Effect) []any {
	env := e.Clipboard
	if env.Getenv == nil {
		env.Getenv = os.Getenv
	}
	if env.GOOS == "" {
		env.GOOS = runtime.GOOS
	}
	if _, err := term.Copy(env, eff.Args["text"]); err != nil {
		return []any{e.toast(store.ToastError, "Copy failed: "+err.Error())}
	}
	return []any{e.toast(store.ToastSuccess, "Copied to the clipboard")}
}

// ---- messages from the dialogs to the root ----

// ModelChosen reports the model picked in the model dialog.
type ModelChosen struct{ Choice dialogs.ModelChoice }

// AgentChosen reports the agent picked in the agent dialog.
type AgentChosen struct{ Name string }

// ThemeChosen reports the choice made in the theme dialog.
type ThemeChosen struct{ Pick dialogs.ThemePick }

// drainDialog moves what a dialog emitted into the queue.
func (m *Model) drainDialog(q *queue, d dialogs.Dialog) {
	e, ok := d.(dialogs.Emitter)
	if !ok {
		return
	}
	em := e.Drain()
	q.msgs = append(q.msgs, em.Msgs...)
	q.cmds = append(q.cmds, m.effects(em.Effects...)...)
}

// forwardToDialogs gives msg to every open dialog that takes results, top
// first, and closes the top dialog when its answer says so.
func (m *Model) forwardToDialogs(q *queue, msg any) {
	top := len(m.live) - 1
	var res dialogs.Result
	for i := top; i >= 0; i-- {
		d := m.live[i].Dialog
		if u, ok := d.(dialogs.Updater); ok {
			if r := u.Update(msg); i == top {
				res = r
			}
		}
		m.drainDialog(q, d)
	}
	if top >= 0 {
		m.dialogResult(q, res)
	}
}

func favoriteMap(refs []wire.ModelRef) map[wire.ModelRef]bool {
	out := make(map[wire.ModelRef]bool, len(refs))
	for _, r := range refs {
		out[r] = true
	}
	return out
}

// dialogMessage handles the messages the core dialogs and their effects send.
// It reports whether the message was consumed; a result that views also want
// (SessionOpResult) is forwarded and left for them.
func (m *Model) dialogMessage(q *queue, msg any) bool {
	switch v := msg.(type) {
	case dialogs.ToastReq:
		q.msgs = append(q.msgs, store.ToastShown{Level: v.Level, Text: v.Text, At: m.nowMS()})
		return true
	case dialogs.ModelsLoaded:
		if v.FavoritesKnown {
			m.st.Favorites = favoriteMap(v.Favorites)
		}
	case dialogs.FavoriteResult:
		if v.Err == "" {
			fav := favoriteMap(v.Favorites)
			if v.Favorites == nil {
				fav = favoriteMap(nil)
				for r := range m.st.Favorites {
					fav[r] = true
				}
				if v.On {
					fav[v.Ref] = true
				} else {
					delete(fav, v.Ref)
				}
			}
			m.st.Favorites = fav
		}
	case dialogs.AgentsLoaded:
		m.st.Agents = v.Agents
		if dir := m.cycleWant; dir != 0 {
			m.cycleWant = 0
			m.cycleAgent(q, dir)
		}
		if m.st.ActiveAgent == "" {
			for _, a := range v.Agents {
				if dialogs.Selectable(a) {
					m.st.ActiveAgent = a.Name
					break
				}
			}
		}
	case dialogs.ThemePreview:
		if v.Mode != "" {
			m.st.Theme.Mode = v.Mode
		}
		if v.Name != "" {
			m.st.Theme.Name = v.Name
			m.applyThemeColors(v.Name)
		}
		return true
	case ModelChosen:
		m.chooseModel(q, v.Choice)
		return true
	case AgentChosen:
		m.st.ActiveAgent = v.Name
		return true
	case ThemeChosen:
		m.chooseTheme(q, v.Pick)
		return true
	case SessionOpResult:
		if v.Op == OpRename || v.Op == OpDelete {
			m.forwardToDialogs(q, dialogs.SessionOp{Op: string(v.Op), SessionID: v.SessionID, Title: v.Info.Title, Err: v.Err})
		}
		return false
	}
	if _, ok := msg.(dialogs.DialogMsg); ok {
		m.forwardToDialogs(q, msg)
		switch msg.(type) {
		case panels.Loaded, panels.Failed:
			// The Stats Route_Screen loads through the panel effect too, so the
			// answer also goes to the routed views (Requirement 21.1).
			m.offer(q, msg)
		}
		return true
	}
	return false
}

// chooseModel makes the picked model and effort the ones for the next prompts
// and puts the model first in the recent list (at most store.MaxRecentModels).
func (m *Model) chooseModel(q *queue, c dialogs.ModelChoice) {
	m.st.Selection = store.ModelSelection{Model: c.Ref, Effort: c.Effort}
	recent := []wire.ModelRef{c.Ref}
	for _, r := range m.st.Recent {
		if r != c.Ref && len(recent) < store.MaxRecentModels {
			recent = append(recent, r)
		}
	}
	m.st.Recent = recent
	if c.Notice != "" {
		q.msgs = append(q.msgs, store.ToastShown{Level: store.ToastInfo, Text: c.Notice, At: m.nowMS()})
	}
}

// chooseTheme applies the theme choice at once and saves it to the Core
// configuration. When saving fails the choice stays for this run and the runner
// shows the "not saved" error (Requirements 2.5 and 2.6).
func (m *Model) chooseTheme(q *queue, p dialogs.ThemePick) {
	if p.Setting != "" {
		m.st.Prefs.ThemeMode = p.Setting
		m.st.Theme.Mode = dialogs.ResolveMode(p.Setting, m.st.Theme.Background)
		m.push(q, Outcome{Effects: []store.Effect{store.NewEffect(store.EffSavePrefs, "key", "theme_mode", "value", p.Setting)}})
		return
	}
	m.st.Prefs.Theme = p.Name
	m.st.Theme.Name = p.Name
	m.applyThemeColors(p.Name)
	b, _ := json.Marshal(p.Name)
	m.push(q, Outcome{Effects: []store.Effect{store.NewEffect(store.EffSavePrefs, "key", "theme", "value", string(b))}})
}
