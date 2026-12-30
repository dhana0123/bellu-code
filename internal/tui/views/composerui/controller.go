package composerui

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/dhana0123/bellu-code/internal/tui/api"
	"github.com/dhana0123/bellu-code/internal/tui/app"
	"github.com/dhana0123/bellu-code/internal/tui/composer"
	"github.com/dhana0123/bellu-code/internal/tui/store"
	"github.com/dhana0123/bellu-code/internal/tui/wire"
)

// MaxUploadBytes is the largest file a paste uploads.
const MaxUploadBytes = 32 << 20

// API is the part of *api.Client the Composer uses.
type API interface {
	Commands(ctx context.Context, sessionID string) ([]api.CommandInfo, error)
	FindFiles(ctx context.Context, sessionID, query string, limit int) ([]string, error)
	Agents(ctx context.Context) ([]wire.AgentEntry, error)
	Upload(ctx context.Context, sessionID, name, mime string, r io.Reader) (api.Attachment, error)
}

var _ API = (*api.Client)(nil)

type found struct {
	query string
	items []composer.Item
	err   error
}

// Controller runs the Composer effects: the command list, the debounced file
// and agent search for @ mentions, and uploads of pasted files.
type Controller struct {
	api      API
	searcher *composer.Searcher

	mu     sync.Mutex
	cur    chan found // receives the result of the latest search
	curQ   string
	sid    string
	agents []composer.Item
	haveAg bool
	clip   clipState
}

// NewController creates the controller. clock schedules the 50 ms search
// debounce; nil uses the wall clock.
func NewController(a API, clock composer.Clock) *Controller {
	if clock == nil {
		clock = composer.RealClock{}
	}
	c := &Controller{api: a}
	c.searcher = composer.NewSearcher(clock, finder{c}, c.deliver)
	return c
}

// Register installs the effect handlers on r.
func (c *Controller) Register(r *app.Runner) {
	if r.Custom == nil {
		r.Custom = map[store.EffectKind]func(context.Context, store.Effect) []any{}
	}
	r.Custom[EffSlashLoad] = c.slash
	r.Custom[EffMention] = c.mention
	r.Custom[EffAttach] = c.attach
	c.registerPaste(r)
}

func (c *Controller) slash(ctx context.Context, e store.Effect) []any {
	sid := e.Args["session_id"]
	cmds, err := c.api.Commands(ctx, sid)
	out := SlashLoaded{Owner: e.Args["owner"], SessionID: sid}
	if err != nil {
		out.Err = err.Error()
		return []any{out}
	}
	for _, cm := range cmds {
		kind := "command"
		if cm.Source == "skill" {
			kind = "skill"
		}
		out.Items = append(out.Items, composer.Item{Name: cm.Name, Detail: cm.Description, Kind: kind})
	}
	return []any{out}
}

// finder adapts the Core search to composer.Finder.
type finder struct{ c *Controller }

func (f finder) Find(ctx context.Context, query string) ([]composer.Item, error) {
	f.c.mu.Lock()
	sid := f.c.sid
	f.c.mu.Unlock()
	if sid == "" {
		return nil, nil // no session yet: only agents are offered
	}
	paths, err := f.c.api.FindFiles(ctx, sid, query, composer.PopupLimit)
	if err != nil {
		return nil, err
	}
	return RankItems(paths, query), nil // frecency order and directory rows (22.74, 22.75)
}

// deliver hands the result of the latest query to the waiting effect.
func (c *Controller) deliver(query string, items []composer.Item, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cur != nil && c.curQ == query {
		select {
		case c.cur <- found{query: query, items: items, err: err}:
		default:
		}
	}
}

func (c *Controller) agentItems(ctx context.Context) []composer.Item {
	c.mu.Lock()
	if c.haveAg {
		a := c.agents
		c.mu.Unlock()
		return a
	}
	c.mu.Unlock()
	list, err := c.api.Agents(ctx)
	if err != nil {
		return nil
	}
	var items []composer.Item
	for _, a := range list {
		if a.Hidden {
			continue
		}
		items = append(items, composer.Item{Name: a.Name, Detail: a.Description, Kind: "agent"})
	}
	c.mu.Lock()
	c.agents, c.haveAg = items, true
	c.mu.Unlock()
	return items
}

// mention runs one search. A newer query supersedes it: the Searcher drops the
// older search and this call returns without a result.
func (c *Controller) mention(ctx context.Context, e store.Effect) []any {
	q := e.Args["query"]
	ch := make(chan found, 1)
	c.mu.Lock()
	if c.cur != nil {
		close(c.cur) // releases the superseded search
	}
	c.cur, c.curQ, c.sid = ch, q, e.Args["session_id"]
	c.mu.Unlock()
	c.searcher.Query(q)
	select {
	case <-ctx.Done():
		return nil
	case f, ok := <-ch:
		if !ok {
			return nil
		}
		out := MentionFound{Owner: e.Args["owner"], Query: q}
		if f.err != nil {
			out.Err = f.err.Error()
		}
		out.Items = composer.MergeMentions(f.items, c.agentItems(ctx), q)
		return []any{out}
	}
}

// attach uploads the pasted file. A path that is not a readable file is
// returned as text to paste.
func (c *Controller) attach(ctx context.Context, e store.Effect) []any {
	a := e.Args
	res := Attached{Owner: a["owner"], SessionID: a["session_id"], Text: a["text"]}
	path := a["path"]
	if strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			path = filepath.Join(home, path[2:])
		}
	}
	fi, err := os.Stat(path)
	if err != nil || fi.IsDir() {
		res.Fallback = true
		return []any{res}
	}
	name := filepath.Base(path)
	if fi.Size() > MaxUploadBytes {
		res.Err = name + " is larger than 32 MiB"
		return []any{res}
	}
	f, err := os.Open(path)
	if err != nil {
		res.Err = err.Error()
		return []any{res}
	}
	defer f.Close()
	mime := MimeFor(path)
	up, err := c.api.Upload(ctx, res.SessionID, name, mime, f)
	if err != nil {
		res.Err = err.Error()
		return []any{res}
	}
	res.Att = composer.Attachment{Name: name, Ref: up.ID, Mime: mime}
	if up.Mime != "" {
		res.Att.Mime = up.Mime
	}
	if up.Name != "" {
		res.Att.Name = up.Name
	}
	return []any{res}
}
