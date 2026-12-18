// Package websearch runs web searches for the websearch tool. It asks the
// user once which search backend may be used, stores the answer, and in
// rotate mode spreads searches over every usable backend, switching to
// another one when a backend fails.
package websearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/question"
)

// MaxResults is the number of results asked from every backend.
const MaxResults = 8

// Timeout bounds one backend call.
const Timeout = 25 * time.Second

// ConsentTimeout is how long the consent question waits for the user.
const ConsentTimeout = time.Minute

// DefaultCooldown is how long a failed backend rests in rotate mode when it
// sent no usable Retry-After header.
const DefaultCooldown = 60 * time.Second

// SettingKey is the app_setting key of the stored selection.
const SettingKey = "websearch.selection"

// maxBody bounds a backend response body.
const maxBody = 256 * 1024

// Selection is what the user chose: a backend id, SelectionRotate or
// SelectionOff. The empty Selection means no choice was made yet.
type Selection string

const (
	SelectionRotate Selection = "rotate"
	SelectionOff    Selection = "off"
)

var (
	// ErrDisabled means web search is turned off in the config or by the
	// user's stored choice.
	ErrDisabled = errors.New("Web search is disabled")
	// ErrCancelled means the consent question was dismissed, not answered
	// within ConsentTimeout, or answered with something that is not a choice.
	ErrCancelled = errors.New("Web search cancelled")
)

// Result is one search hit.
type Result struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Snippet string `json:"snippet"`
	// Published is the publication time in Unix milliseconds, when known.
	Published int64 `json:"published,omitempty"`
}

// Backend is one search service.
type Backend interface {
	ID() string
	Name() string
	Search(ctx context.Context, query string) ([]Result, error)
}

// Readier is implemented by a backend that cannot search in every setup,
// for example one that needs an API key. Rotate mode skips a backend whose
// Ready returns false.
type Readier interface {
	Ready() bool
}

// SettingStore keeps app settings as JSON values; *session.Store
// implements it.
type SettingStore interface {
	GetSetting(ctx context.Context, key string) (string, bool, error)
	SetSetting(ctx context.Context, key, value string) error
}

// Asker puts a question to the user; *question.Manager implements it.
type Asker interface {
	Ask(ctx context.Context, r question.Request) (question.Reply, error)
}

// StatusError is a backend answer with an HTTP error status. Its text holds
// the backend name and the status only, never a credential.
type StatusError struct {
	Backend string
	Status  int
	// RetryAfter is the wait the backend asked for; zero when it sent none.
	RetryAfter time.Duration
}

func (e *StatusError) Error() string {
	switch e.Status {
	case http.StatusTooManyRequests:
		return fmt.Sprintf("%s rate limited the search (HTTP %d)", e.Backend, e.Status)
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Sprintf("%s refused the API key (HTTP %d)", e.Backend, e.Status)
	}
	return fmt.Sprintf("%s search failed (HTTP %d)", e.Backend, e.Status)
}

// Service picks a backend for each search.
type Service struct {
	Backends []Backend
	// Settings stores the user's choice. Nil keeps no choice, so every
	// search asks again.
	Settings SettingStore
	// Questions asks for consent. Nil means consent cannot be given and a
	// search without a configured or stored choice is cancelled.
	Questions Asker
	// Configured returns the choice the config makes; it wins over the
	// stored one. Nil or "" means the config makes none.
	Configured func() Selection

	// ConsentWait is how long the consent question waits; zero means
	// ConsentTimeout.
	ConsentWait time.Duration
	// CallTimeout bounds one backend call; zero means Timeout.
	CallTimeout time.Duration

	// Now and Pick are seams for tests. Pick returns an index below n.
	Now  func() time.Time
	Pick func(n int) int

	consent  sync.Mutex // one consent question at a time
	mu       sync.Mutex
	cooldown map[string]time.Time // backend id -> end of rest
	affinity map[string]string    // session id -> backend id, rotate mode
}

// Search runs query for a session and returns the id of the backend that
// answered and its results, at most MaxResults.
func (s *Service) Search(ctx context.Context, sessionID, query string) (string, []Result, error) {
	sel, err := s.selection(ctx, sessionID)
	if err != nil {
		return "", nil, err
	}
	switch sel {
	case SelectionOff:
		return "", nil, ErrDisabled
	case SelectionRotate:
		return s.rotate(ctx, sessionID, query)
	}
	b := s.backend(string(sel))
	if b == nil {
		return "", nil, fmt.Errorf("unknown web search backend %q", sel)
	}
	res, err := s.call(ctx, b, query)
	return b.ID(), res, err
}

// Selection returns the configured choice, else the stored one, else "".
func (s *Service) Selection(ctx context.Context) (Selection, error) {
	if s.Configured != nil {
		if c := s.Configured(); c != "" {
			return c, nil
		}
	}
	if s.Settings == nil {
		return "", nil
	}
	raw, ok, err := s.Settings.GetSetting(ctx, SettingKey)
	if err != nil || !ok {
		return "", err
	}
	var v string
	if json.Unmarshal([]byte(raw), &v) != nil {
		return "", nil // an unreadable value counts as no choice
	}
	if sel := Selection(v); sel == SelectionOff || sel == SelectionRotate || s.backend(v) != nil {
		return sel, nil
	}
	return "", nil
}

// Select stores a choice.
func (s *Service) Select(ctx context.Context, sel Selection) error {
	if s.Settings == nil {
		return nil
	}
	raw, _ := json.Marshal(string(sel))
	return s.Settings.SetSetting(ctx, SettingKey, string(raw))
}

func (s *Service) selection(ctx context.Context, sessionID string) (Selection, error) {
	if sel, err := s.Selection(ctx); err != nil || sel != "" {
		return sel, err
	}
	s.consent.Lock()
	defer s.consent.Unlock()
	// Another call may have asked while this one waited.
	if sel, err := s.Selection(ctx); err != nil || sel != "" {
		return sel, err
	}
	sel, err := s.ask(ctx, sessionID)
	if err != nil {
		return "", err
	}
	if err := s.Select(ctx, sel); err != nil {
		return "", err
	}
	return sel, nil
}

// Consent answers, matched against the option labels.
const (
	optAllow   = "Allow all backends"
	optChoose  = "Choose one backend"
	optDisable = "Turn off web search"
)

// ask puts the consent question, and when the user wants to pick one
// backend, a second question listing them.
func (s *Service) ask(ctx context.Context, sessionID string) (Selection, error) {
	if s.Questions == nil || len(s.Backends) == 0 {
		return "", ErrCancelled
	}
	wait := s.ConsentWait
	if wait <= 0 {
		wait = ConsentTimeout
	}
	qctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	names := make([]string, len(s.Backends))
	for i, b := range s.Backends {
		names[i] = b.Name()
	}
	answer, err := s.askOne(qctx, ctx, sessionID, question.Item{
		Header: "Web search",
		Text: "The agent wants to search the web for current information. " +
			"Search queries are sent to an outside search service. How should Bellu Code search?",
		Options: []question.Option{
			{Label: optAllow, Description: "Use " + strings.Join(names, " and ") + ", switching to another when one fails"},
			{Label: optChoose, Description: "Pick the one search service to use"},
			{Label: optDisable, Description: "Never search the web; the agent is told search is off"},
		},
	})
	if err != nil {
		return "", err
	}
	switch {
	case strings.EqualFold(answer, optAllow):
		return SelectionRotate, nil
	case strings.EqualFold(answer, optDisable):
		if err := s.Select(ctx, SelectionOff); err != nil {
			return "", err
		}
		return "", ErrDisabled
	case strings.EqualFold(answer, optChoose):
	default:
		// A typed backend name or id picks it directly.
		if b := s.match(answer); b != nil {
			return Selection(b.ID()), nil
		}
		return "", ErrCancelled
	}
	opts := make([]question.Option, len(s.Backends))
	for i, b := range s.Backends {
		d := "Works without an API key"
		if r, ok := b.(Readier); ok && !r.Ready() {
			d = "Needs an API key, which is not set yet"
		} else if ok {
			d = "Uses your API key"
		}
		opts[i] = question.Option{Label: b.Name(), Description: d}
	}
	answer, err = s.askOne(qctx, ctx, sessionID, question.Item{
		Header: "Web search backend", Text: "Which search service should Bellu Code use?", Options: opts,
	})
	if err != nil {
		return "", err
	}
	if b := s.match(answer); b != nil {
		return Selection(b.ID()), nil
	}
	return "", ErrCancelled
}

// askOne asks one item and returns the first answer. A dismissal or the
// consent timeout is ErrCancelled; the end of the caller's ctx is its error.
func (s *Service) askOne(qctx, ctx context.Context, sessionID string, it question.Item) (string, error) {
	reply, err := s.Questions.Ask(qctx, question.Request{SessionID: sessionID, Kind: question.KindWebsearch, Items: []question.Item{it}})
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		var dm *question.DismissedWithMessage
		if errors.Is(err, question.ErrDismissed) || errors.As(err, &dm) {
			return "", ErrCancelled
		}
		return "", err
	}
	if len(reply.Answers) == 0 || len(reply.Answers[0]) == 0 {
		return "", ErrCancelled
	}
	return strings.TrimSpace(reply.Answers[0][0]), nil
}

func (s *Service) match(answer string) Backend {
	for _, b := range s.Backends {
		if strings.EqualFold(answer, b.ID()) || strings.EqualFold(answer, b.Name()) {
			return b
		}
	}
	return nil
}

func (s *Service) backend(id string) Backend {
	for _, b := range s.Backends {
		if b.ID() == id {
			return b
		}
	}
	return nil
}

// call runs one backend search under Timeout.
func (s *Service) call(ctx context.Context, b Backend, query string) ([]Result, error) {
	limit := s.CallTimeout
	if limit <= 0 {
		limit = Timeout
	}
	cctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	res, err := b.Search(cctx, query)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if errors.Is(cctx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%s search timed out after %s", b.Name(), limit)
		}
		return nil, err
	}
	if len(res) > MaxResults {
		res = res[:MaxResults]
	}
	return res, nil
}

// rotate keeps one backend per session and moves to another usable one
// when it fails; the failed one rests for its Retry-After or
// DefaultCooldown.
func (s *Service) rotate(ctx context.Context, sessionID, query string) (string, []Result, error) {
	tried := map[string]bool{}
	var last error
	for {
		b, wait := s.pickBackend(sessionID, tried)
		if b == nil {
			if last != nil {
				return "", nil, last
			}
			if wait > 0 {
				return "", nil, fmt.Errorf("every web search backend is resting after errors; try again in %s", wait.Round(time.Second))
			}
			return "", nil, errors.New("no web search backend is ready; store an API key or allow a backend that needs none")
		}
		tried[b.ID()] = true
		res, err := s.call(ctx, b, query)
		if err == nil {
			return b.ID(), res, nil
		}
		if ctx.Err() != nil {
			return "", nil, ctx.Err()
		}
		s.rest(b.ID(), err)
		last = err
	}
}

// pickBackend returns the session's backend when it can serve, else a
// random usable one, which becomes the session's backend. With none it
// returns the shortest remaining rest, if any backend is resting.
func (s *Service) pickBackend(sessionID string, tried map[string]bool) (Backend, time.Duration) {
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, until := range s.cooldown {
		if !now.Before(until) {
			delete(s.cooldown, id)
		}
	}
	var wait time.Duration
	usable := func(b Backend) bool {
		if tried[b.ID()] {
			return false
		}
		if r, ok := b.(Readier); ok && !r.Ready() {
			return false
		}
		if until, ok := s.cooldown[b.ID()]; ok {
			if d := until.Sub(now); wait == 0 || d < wait {
				wait = d
			}
			return false
		}
		return true
	}
	if cur := s.backend(s.affinity[sessionID]); cur != nil && usable(cur) {
		return cur, 0
	}
	var free []Backend
	for _, b := range s.Backends {
		if usable(b) {
			free = append(free, b)
		}
	}
	if len(free) == 0 {
		return nil, wait
	}
	b := free[s.pick(len(free))]
	if s.affinity == nil {
		s.affinity = map[string]string{}
	}
	s.affinity[sessionID] = b.ID()
	return b, 0
}

func (s *Service) rest(id string, err error) {
	d := DefaultCooldown
	var se *StatusError
	if errors.As(err, &se) && se.RetryAfter > 0 {
		d = se.RetryAfter
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cooldown == nil {
		s.cooldown = map[string]time.Time{}
	}
	s.cooldown[id] = s.now().Add(d)
}

// Forget drops the backend a session was using, for a deleted session.
func (s *Service) Forget(sessionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.affinity, sessionID)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) pick(n int) int {
	if s.Pick != nil {
		return s.Pick(n)
	}
	return rand.IntN(n)
}

// RetryAfter reads a Retry-After header in seconds or as an HTTP date. It
// returns zero for an empty, negative or unreadable value.
func RetryAfter(v string, now time.Time) time.Duration {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n < 0 {
			return 0
		}
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil && t.After(now) {
		return t.Sub(now)
	}
	return 0
}

// statusError builds the StatusError of a failed response.
func statusError(name string, resp *http.Response) *StatusError {
	return &StatusError{Backend: name, Status: resp.StatusCode, RetryAfter: RetryAfter(resp.Header.Get("Retry-After"), time.Now())}
}

// requestError describes a request that got no response. It keeps the
// cause but drops the URL, which may carry a key, and removes key from the
// text as well.
func requestError(name string, err error, key string) error {
	msg := err.Error()
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		msg = ue.Err.Error()
	}
	if key != "" {
		msg = strings.ReplaceAll(msg, key, "[redacted]")
	}
	return fmt.Errorf("%s search request failed: %s", name, msg)
}
