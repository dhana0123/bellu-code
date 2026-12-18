package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/dhana0123/bellu-code/internal/core/codemode"
	"github.com/dhana0123/bellu-code/internal/core/config"
	"github.com/dhana0123/bellu-code/internal/core/provider"
	"github.com/dhana0123/bellu-code/internal/core/tool"
)

// Codemode runs codemode programs over a Toolbox. Every tool call of a
// program goes through Toolbox.Run with the context of the codemode call, so
// the permission check (under the called tool's own key), the hooks, the
// formatters and the output limits apply as for a direct call. It implements
// tool.CodemodeRunner.
type Codemode struct {
	Box *Toolbox
	// Limits returns the limits of one program; nil uses the defaults.
	Limits func() codemode.Limits
}

var _ tool.CodemodeRunner = (*Codemode)(nil)

// Wrapped lists the tools of Box.Wrapped.
func (c *Codemode) Wrapped() []tool.WrappedTool {
	if c == nil || c.Box == nil {
		return nil
	}
	ts := c.Box.wrapped()
	out := make([]tool.WrappedTool, 0, len(ts))
	for _, t := range ts {
		if t.Name() == tool.CodemodeName {
			continue // a program never starts another program
		}
		out = append(out, tool.WrappedTool{Name: t.Name(), Description: t.Description(), Schema: t.InputSchema()})
	}
	return out
}

// RunCodemode runs code. Each tool call gets the id <call id>.<n>.
func (c *Codemode) RunCodemode(ctx context.Context, call tool.Call, code string) (codemode.Result, error) {
	wrapped := c.Wrapped()
	names := make([]string, 0, len(wrapped))
	for _, w := range wrapped {
		names = append(names, w.Name)
	}
	n := 0
	caller := codemode.CallerFunc(func(cctx context.Context, name string, input json.RawMessage) (string, bool, error) {
		n++
		out, err := c.Box.Run(cctx, provider.ToolCall{ID: call.ID + "." + strconv.Itoa(n), Name: name, Arguments: input}, nil)
		switch {
		case errors.Is(err, ErrDenied):
			return "permission denied for " + name, true, nil
		case errors.Is(err, ErrRejected):
			// The user turned the call down: stop the whole program.
			return "", false, fmt.Errorf("the user declined the %s call", name)
		case err != nil:
			return err.Error(), true, nil
		}
		return out.Text, false, nil
	})
	var lim codemode.Limits
	if c.Limits != nil {
		lim = c.Limits()
	}
	res := codemode.Run(ctx, code, names, caller, lim)
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	return res, nil
}

// SplitCodemode divides the tools on offer into those offered to the model
// directly and those only codemode programs call. With codemode off every
// tool is direct. Otherwise MCP tools are wrapped when codemode.mcp is on,
// and built-in tools only when codemode.tools names them; the codemode tool
// itself always stays direct.
func SplitCodemode(cfg config.Config, builtin, mcp []tool.Tool) (direct, wrapped []tool.Tool) {
	if !cfg.CodemodeOn() {
		return append(append(direct, builtin...), mcp...), nil
	}
	named := map[string]bool{}
	for _, n := range cfg.CodemodeTools() {
		named[n] = true
	}
	for _, t := range builtin {
		if named[t.Name()] && t.Name() != tool.CodemodeName {
			wrapped = append(wrapped, t)
		} else {
			direct = append(direct, t)
		}
	}
	for _, t := range mcp {
		if cfg.CodemodeMCP() || named[t.Name()] {
			wrapped = append(wrapped, t)
		} else {
			direct = append(direct, t)
		}
	}
	return direct, wrapped
}
