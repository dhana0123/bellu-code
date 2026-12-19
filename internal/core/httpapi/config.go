package httpapi

import (
	"bytes"
	"errors"
	"net/http"
	"os"
	"regexp"
	"sync"
	"time"

	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/httpapi/contract"
)

// ConfigPatch is the body of PATCH /api/config: a JSON merge patch (RFC 7386)
// over the config file of the project. A null value removes a key.
type ConfigPatch map[string]any

const redacted = "[redacted]"

var secretKey = regexp.MustCompile(`(?i)(key|token|secret|password|authorization)`)

func init() {
	declare(
		contract.Op{ID: "config.get", Method: "GET", Path: "/api/config",
			Response: map[int]any{200: config.Config{}}},
		contract.Op{ID: "config.update", Method: "PATCH", Path: "/api/config", Request: ConfigPatch{},
			Response: map[int]any{200: config.Config{}}, Errors: []int{400}},
	)
}

// redactConfig returns c without secret values: the server password and the
// values of headers, environments and secret-looking options. c is not
// changed.
func redactConfig(c config.Config) config.Config {
	if c.Server != nil && c.Server.Password != "" {
		s := *c.Server
		s.Password = redacted
		c.Server = &s
	}
	maskMap := func(m map[string]string) map[string]string {
		if m == nil {
			return nil
		}
		out := make(map[string]string, len(m))
		for k := range m {
			out[k] = redacted
		}
		return out
	}
	if c.Providers != nil {
		ps := make(map[string]config.Provider, len(c.Providers))
		for id, p := range c.Providers {
			p.Headers = maskMap(p.Headers)
			if p.Options != nil {
				opts := make(map[string]any, len(p.Options))
				for k, v := range p.Options {
					if secretKey.MatchString(k) {
						v = redacted
					}
					opts[k] = v
				}
				p.Options = opts
			}
			if p.Models != nil {
				ms := make(map[string]config.ModelOverride, len(p.Models))
				for k, m := range p.Models {
					m.Headers = maskMap(m.Headers)
					ms[k] = m
				}
				p.Models = ms
			}
			ps[id] = p
		}
		c.Providers = ps
	}
	if c.MCP != nil {
		ms := make(map[string]config.MCPServer, len(c.MCP))
		for name, m := range c.MCP {
			m.Env, m.Headers = maskMap(m.Env), maskMap(m.Headers)
			ms[name] = m
		}
		c.MCP = ms
	}
	return c
}

func (c *Core) configGet(w http.ResponseWriter, r *http.Request) error {
	return ok(w, http.StatusOK, redactConfig(c.cfg()))
}

// configUpdate applies the merge patch to the project config file. The edited
// file must parse; otherwise nothing is written and the answer is a 400 that
// names each fault. It answers with the config after the reload.
func (c *Core) configUpdate(w http.ResponseWriter, r *http.Request) error {
	patch, err := DecodeBody[ConfigPatch](r)
	if err != nil {
		return err
	}
	if err := c.patchConfig(patch); err != nil {
		return err
	}
	return ok(w, http.StatusOK, redactConfig(c.cfg()))
}

// configWrite serializes read-modify-write cycles of the config file.
var configWrite sync.Mutex

// patchConfig applies the merge patch to the config file and waits for the
// reload, so config.Watcher drives the subscribers. The edited file must parse;
// otherwise nothing is written.
func (c *Core) patchConfig(patch ConfigPatch) error {
	configWrite.Lock()
	defer configWrite.Unlock()
	path := c.configFile()
	src, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	out, err := config.ApplyPatch(src, patch)
	if err != nil {
		return invalid("body", err.Error())
	}
	if _, err := config.Parse(path, out); err != nil {
		return configFaults(err)
	}
	if bytes.Equal(out, src) {
		return nil
	}
	var before *config.Resolved
	if c.d.Config != nil {
		before = c.d.Config.Current()
	}
	if err := writeFileAtomic(path, out); err != nil {
		return err
	}
	c.awaitReload(before)
	return nil
}

// awaitReload waits for the config watcher to load the written file and
// reloads by itself when it does not.
func (c *Core) awaitReload(before *config.Resolved) {
	if c.d.Config == nil {
		return
	}
	deadline := time.Now().Add(ConfigReloadWait)
	for time.Now().Before(deadline) {
		if c.d.Config.Current() != before {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if c.d.Reload != nil {
		_ = c.d.Reload()
	}
}

// configFaults turns config parse errors into a validation error that lists
// every fault.
func configFaults(err error) error {
	var fields []FieldError
	msg := err.Error()
	for _, pe := range config.ParseErrors(err) {
		p := "body"
		if pe.Path != "" {
			p = pe.Path
		}
		fields = append(fields, FieldError{Path: p, Reason: pe.Reason})
	}
	if len(fields) == 0 {
		fields = []FieldError{{Path: "body", Reason: msg}}
	}
	return &ValidationError{Message: msg, Fields: fields}
}
