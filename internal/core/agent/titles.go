package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/session"
)

const (
	// TitleTimeout bounds one title generation, both attempts included.
	TitleTimeout = 20 * time.Second
	// titleMaxOut is the output budget of a title request.
	titleMaxOut = 64
	// titleMaxLen is the longest generated title in characters.
	titleMaxLen = 100
)

// errNoTitle is an attempt that produced no usable title.
var errNoTitle = errors.New("title: empty answer")

// Titler names top-level sessions after their first input. A Runner with
// Deps.Titles calls Maybe when a turn delivers its first prompt.
type Titler struct {
	Store    *session.Store
	Provider provider.Provider
	// Small returns the model for titles of a session whose model is
	// primary ("provider/model"); "" uses primary. Nil always uses primary.
	Small func(primary string) string
	// Timeout bounds one generation; 0 uses TitleTimeout.
	Timeout time.Duration
	// Logf receives failures (debug level); nil drops them.
	Logf func(format string, args ...any)

	wg sync.WaitGroup
}

// Maybe titles the session in the background when its title is still
// automatic, it has no parent and messageID is its first user message.
// primary returns the session model ("provider/model"). Failures keep the
// title and never reach the turn.
func (t *Titler) Maybe(sessionID, messageID, text string, primary func() (string, error)) {
	if t == nil || t.Store == nil || t.Provider == nil || strings.TrimSpace(text) == "" {
		return
	}
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		if _, err := t.Generate(context.Background(), sessionID, messageID, text, primary); err != nil && t.Logf != nil {
			t.Logf("session %s: title not generated: %v", sessionID, err)
		}
	}()
}

// Wait blocks until every background generation has ended.
func (t *Titler) Wait() {
	if t != nil {
		t.wg.Wait()
	}
}

// Generate runs one title generation synchronously and reports whether the
// title changed. A session that does not qualify yields false and no error.
func (t *Titler) Generate(ctx context.Context, sessionID, messageID, text string, primary func() (string, error)) (bool, error) {
	sess, err := t.Store.GetSession(ctx, sessionID)
	if err != nil {
		return false, err
	}
	if !sess.TitleAuto || sess.ParentID != "" {
		return false, nil
	}
	if first, err := t.firstUser(ctx, sessionID); err != nil || first != messageID {
		return false, err
	}
	if primary == nil {
		return false, errors.New("title: no session model")
	}
	main, err := primary()
	if err != nil {
		return false, err
	}
	model := main
	if t.Small != nil {
		if s := t.Small(main); s != "" {
			model = s
		}
	}
	timeout := t.Timeout
	if timeout <= 0 {
		timeout = TitleTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	title, err := t.ask(ctx, model, text)
	if err != nil && model != main && ctx.Err() == nil {
		title, err = t.ask(ctx, main, text)
	}
	if err != nil {
		return false, err
	}
	// The store write is not bound to the timeout: the answer is in.
	_, changed, err := t.Store.SetAutoTitle(context.Background(), sessionID, sess.Title, title)
	return changed, err
}

// firstUser returns the id of the session's first user message.
func (t *Titler) firstUser(ctx context.Context, sessionID string) (string, error) {
	msgs, err := t.Store.Messages(ctx, sessionID)
	if err != nil {
		return "", err
	}
	for _, m := range msgs {
		if m.Message.Role == session.RoleUser {
			return m.Message.ID, nil
		}
	}
	return "", nil
}

// ask sends one title request without tools and returns the cleaned title.
func (t *Titler) ask(ctx context.Context, model, text string) (string, error) {
	req := provider.Request{
		Model:    model,
		System:   []string{prompt("title")},
		Messages: []provider.Message{{Role: provider.RoleUser, Text: text}},
		MaxOut:   titleMaxOut,
	}
	var b strings.Builder
	for p, err := range t.Provider.Stream(ctx, req) {
		if err != nil {
			return "", err
		}
		switch p := p.(type) {
		case provider.TextDelta:
			b.WriteString(p.Text)
		case provider.Finish:
			if p.Reason == provider.FinishError || p.Reason == provider.FinishUnknown {
				return "", errors.New("title: response failed")
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	title := CleanTitle(b.String())
	if title == "" {
		return "", errNoTitle
	}
	return title, nil
}

// CleanTitle returns the first non-empty line of answer, trimmed and cut to
// at most 100 characters (97 plus "..."); "" when there is none.
func CleanTitle(answer string) string {
	for line := range strings.SplitSeq(answer, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if utf8.RuneCountInString(line) > titleMaxLen {
			r := []rune(line)
			line = strings.TrimSpace(string(r[:titleMaxLen-3])) + "..."
		}
		return line
	}
	return ""
}

// modelRef returns the model of the prompt ("provider/model"): the
// resolved model when Resolve is set, else Model.
func (in PromptInput) modelRef() (string, error) {
	if in.Resolve != nil {
		rm, err := in.Resolve()
		if err != nil {
			return "", err
		}
		return rm.Model, nil
	}
	if in.Model == "" {
		return "", errors.New("title: no session model")
	}
	return in.Model, nil
}
