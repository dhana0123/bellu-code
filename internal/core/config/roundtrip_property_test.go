package config

import (
	"bytes"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

// Feature: bellu-code-clean-rebuild, Property 1: Config round trip
//
// **Validates: Requirements 6.2, 6.5, 6.6, 3.5**

// The generators below produce only values the schema accepts and that Print
// does not drop: strings are non-empty, maps and slices are nil or non-empty,
// pointers are nil or set.

func rtText() *rapid.Generator[string] { return rapid.StringN(1, 12, -1) }
func rtKey() *rapid.Generator[string]  { return rapid.StringMatching(`[a-z][a-z0-9_-]{0,8}`) }
func rtModel() *rapid.Generator[string] {
	return rapid.StringMatching(`[a-z]{1,6}/[a-z0-9.-]{1,8}(#[a-z0-9]{1,5})?`)
}
func rtURL() *rapid.Generator[string] {
	return rapid.StringMatching(`https?://[a-z]{1,8}\.example/[a-z]{0,6}`)
}
func rtDur() *rapid.Generator[string] {
	return rapid.StringMatching(`[1-9][0-9]{0,2}(ms|s|m|h)`)
}

func rtOpt[T any](t *rapid.T, label string, g *rapid.Generator[T]) *T {
	if !rapid.Bool().Draw(t, label+"?") {
		return nil
	}
	v := g.Draw(t, label)
	return &v
}

func rtStr(t *rapid.T, label string, g *rapid.Generator[string]) string {
	if !rapid.Bool().Draw(t, label+"?") {
		return ""
	}
	return g.Draw(t, label)
}

func rtInt(t *rapid.T, label string, lo, hi int) int {
	if !rapid.Bool().Draw(t, label+"?") {
		return 0
	}
	return rapid.IntRange(lo, hi).Draw(t, label)
}

func rtList(t *rapid.T, label string, g *rapid.Generator[string]) []string {
	if !rapid.Bool().Draw(t, label+"?") {
		return nil
	}
	return rapid.SliceOfN(g, 1, 3).Draw(t, label)
}

func rtStrMap(t *rapid.T, label string) map[string]string {
	if !rapid.Bool().Draw(t, label+"?") {
		return nil
	}
	return rapid.MapOfN(rtKey(), rtText(), 1, 3).Draw(t, label)
}

func rtAnyMap(t *rapid.T, label string) map[string]any {
	if !rapid.Bool().Draw(t, label+"?") {
		return nil
	}
	val := rapid.OneOf(
		rapid.Map(rtText(), func(s string) any { return s }),
		rapid.Map(rapid.Bool(), func(b bool) any { return b }),
		rapid.Map(rapid.IntRange(-1000, 1000), func(n int) any { return float64(n) }),
		rapid.Map(rapid.IntRange(-40, 40), func(n int) any { return float64(n) / 4 }),
	)
	return rapid.MapOfN(rtKey(), val, 1, 3).Draw(t, label)
}

func rtPermissions(t *rapid.T, label string) Permissions {
	if !rapid.Bool().Draw(t, label+"?") {
		return nil
	}
	action := rapid.SampledFrom([]string{ActionAllow, ActionAsk, ActionDeny})
	rule := rapid.Custom(func(t *rapid.T) PermissionRule {
		if rapid.Bool().Draw(t, "whole") {
			return PermissionRule{Action: action.Draw(t, "action")}
		}
		pats := rapid.SliceOfNDistinct(rapid.StringMatching(`[a-z*./]{1,10}`), 0, 3, func(s string) string { return s }).Draw(t, "patterns")
		r := PermissionRule{Patterns: []PatternRule{}}
		for _, p := range pats {
			r.Patterns = append(r.Patterns, PatternRule{Pattern: p, Action: action.Draw(t, "pa")})
		}
		return r
	})
	return rapid.MapOfN(rapid.OneOf(rtKey(), rapid.Just("*")), rule, 1, 3).Draw(t, label)
}

func rtAgent() *rapid.Generator[Agent] {
	return rapid.Custom(func(t *rapid.T) Agent {
		var tools map[string]bool
		if rapid.Bool().Draw(t, "tools?") {
			tools = rapid.MapOfN(rtKey(), rapid.Bool(), 1, 3).Draw(t, "tools")
		}
		return Agent{
			Model:       rtStr(t, "model", rtModel()),
			Prompt:      rtStr(t, "prompt", rtText()),
			Description: rtStr(t, "desc", rtText()),
			Mode:        rtStr(t, "mode", rapid.SampledFrom([]string{"subagent", "primary", "all"})),
			Hidden:      rtOpt(t, "hidden", rapid.Bool()),
			Color:       rtStr(t, "color", rapid.StringMatching(`#[0-9a-fA-F]{6}`)),
			Steps:       rtInt(t, "steps", 1, 500),
			Disabled:    rtOpt(t, "disabled", rapid.Bool()),
			Tools:       tools,
			Permissions: rtPermissions(t, "perms"),
		}
	})
}

func rtMCP() *rapid.Generator[MCPServer] {
	return rapid.Custom(func(t *rapid.T) MCPServer {
		s := MCPServer{
			Enabled: rtOpt(t, "enabled", rapid.Bool()),
			Timeout: rtInt(t, "timeout", 1, 3600),
			Headers: rtStrMap(t, "headers"),
		}
		if rapid.Bool().Draw(t, "local") {
			s.Type = "local"
			s.Command = rapid.SliceOfN(rtText(), 1, 3).Draw(t, "command")
			s.Cwd = rtStr(t, "cwd", rtText())
			s.Env = rtStrMap(t, "env")
		} else {
			s.Type = "remote"
			s.URL = rtURL().Draw(t, "url")
		}
		return s
	})
}

func rtProvider() *rapid.Generator[Provider] {
	return rapid.Custom(func(t *rapid.T) Provider {
		p := Provider{
			Name:     rtStr(t, "name", rtText()),
			Endpoint: rtStr(t, "endpoint", rtURL()),
			Env:      rtList(t, "env", rtText()),
			Options:  rtAnyMap(t, "options"),
			Headers:  rtStrMap(t, "headers"),
		}
		if rapid.Bool().Draw(t, "models?") {
			ov := rapid.Custom(func(t *rapid.T) ModelOverride {
				m := ModelOverride{
					Name:     rtStr(t, "name", rtText()),
					Disabled: rtOpt(t, "disabled", rapid.Bool()),
					Options:  rtAnyMap(t, "options"),
					Headers:  rtStrMap(t, "headers"),
				}
				if rapid.Bool().Draw(t, "limit?") {
					m.Limit = &ModelLimit{
						Context: rtInt(t, "ctx", 1, 2_000_000),
						Input:   rtInt(t, "in", 1, 2_000_000),
						Output:  rtInt(t, "out", 1, 2_000_000),
					}
				}
				if rapid.Bool().Draw(t, "cost?") {
					price := rapid.Map(rapid.IntRange(0, 4000), func(n int) float64 { return float64(n) / 4 })
					m.Cost = &ModelCost{
						Input:      rtOpt(t, "ci", price),
						Output:     rtOpt(t, "co", price),
						CacheRead:  rtOpt(t, "cr", price),
						CacheWrite: rtOpt(t, "cw", price),
					}
				}
				if rapid.Bool().Draw(t, "caps?") {
					mod := rapid.SampledFrom([]string{"text", "image", "audio", "pdf"})
					m.Capabilities = &ModelCapabilities{
						Tools:       rtOpt(t, "tools", rapid.Bool()),
						Reasoning:   rtOpt(t, "reasoning", rapid.Bool()),
						Temperature: rtOpt(t, "temp", rapid.Bool()),
						Input:       rtList(t, "mi", mod),
						Output:      rtList(t, "mo", mod),
					}
				}
				return m
			})
			p.Models = rapid.MapOfN(rtKey(), ov, 1, 2).Draw(t, "models")
		}
		return p
	})
}

func rtConfig() *rapid.Generator[Config] {
	return rapid.Custom(func(t *rapid.T) Config {
		c := Config{
			Model:          rtStr(t, "model", rtModel()),
			SmallModel:     rtStr(t, "small", rtModel()),
			DefaultAgent:   rtStr(t, "defagent", rtKey()),
			Permissions:    rtPermissions(t, "perms"),
			Skills:         rtList(t, "skills", rtText()),
			Instructions:   rtList(t, "instr", rtText()),
			DisabledSkills: rtList(t, "disabled", rtText()),
			Shell:          rtStr(t, "shell", rtText()),
			Username:       rtStr(t, "user", rtText()),
			Update:         rtStr(t, "update", rapid.SampledFrom([]string{"disable", "notify", "auto"})),
		}
		if rapid.Bool().Draw(t, "agents?") {
			c.Agents = rapid.MapOfN(rtKey(), rtAgent(), 1, 3).Draw(t, "agents")
		}
		if rapid.Bool().Draw(t, "providers?") {
			c.Providers = rapid.MapOfN(rtKey(), rtProvider(), 1, 3).Draw(t, "providers")
		}
		if rapid.Bool().Draw(t, "mcp?") {
			c.MCP = rapid.MapOfN(rtKey(), rtMCP(), 1, 3).Draw(t, "mcp")
		}
		if rapid.Bool().Draw(t, "commands?") {
			cmd := rapid.Custom(func(t *rapid.T) Command {
				return Command{
					Template:    rtText().Draw(t, "template"),
					Description: rtStr(t, "desc", rtText()),
					Agent:       rtStr(t, "agent", rtKey()),
					Model:       rtStr(t, "model", rtModel()),
					Subagent:    rtOpt(t, "sub", rapid.Bool()),
				}
			})
			c.Commands = rapid.MapOfN(rtKey(), cmd, 1, 3).Draw(t, "commands")
		}
		if rapid.Bool().Draw(t, "compaction?") {
			c.Compaction = &Compaction{
				Auto: rtOpt(t, "auto", rapid.Bool()),
				ReserveTokens: rtOpt(t, "reserve", rapid.OneOf(
					rapid.Map(rapid.IntRange(0, 1_000_000), func(n int) ReserveTokens { return ReserveTokens(strconv.Itoa(n)) }),
					rapid.Map(rapid.StringMatching(`[0-9]{1,2}(\.[0-9]{1,2})?%`), func(s string) ReserveTokens { return ReserveTokens(s) }),
				)),
				KeepTokens: rtOpt(t, "keep", rapid.IntRange(0, 100_000)),
				Precompute: rtOpt(t, "precompute", rapid.Bool()),
			}
		}
		if rapid.Bool().Draw(t, "server?") {
			c.Server = &Server{
				Hostname: rtStr(t, "host", rtKey()),
				Port:     rtInt(t, "port", 1, 65535),
				Password: rtStr(t, "pw", rtText()),
				CORS:     rtStr(t, "cors", rtURL()),
			}
		}
		if rapid.Bool().Draw(t, "endpoints?") {
			c.Endpoints = &Endpoints{
				Inference: rtStr(t, "inference", rtURL()),
				Catalog:   rtStr(t, "catalog", rtURL()),
				Update:    rtStr(t, "update", rtURL()),
				Install:   rtStr(t, "install", rtURL()),
				Release:   rtStr(t, "release", rtURL()),
				Console:   rtStr(t, "console", rtURL()),
				Account:   rtStr(t, "account", rtURL()),
			}
		}
		if rapid.Bool().Draw(t, "runtime?") {
			c.Runtime = &Runtime{
				StreamIdleTimeoutS: rtInt(t, "idle", 10, 600),
				MaxRetries:         rtOpt(t, "retries", rapid.IntRange(0, 10)),
				SubagentDepth:      rtOpt(t, "depth", rapid.IntRange(0, 5)),
			}
		}
		if rapid.Bool().Draw(t, "paths?") {
			c.Paths = &Paths{Allowed: rtList(t, "allowed", rtText())}
		}
		if rapid.Bool().Draw(t, "scanner?") {
			c.Scanner = &Scanner{
				BelluScanPath: rtStr(t, "path", rtText()),
				JobTimeout:    rtStr(t, "timeout", rtDur()),
			}
		}
		if rapid.Bool().Draw(t, "bskg?") {
			c.BSKG = &BSKG{
				URL:               rtStr(t, "url", rtURL()),
				APIKey:            rtStr(t, "key", rtText()),
				TTLHours:          rtInt(t, "ttl", 1, 720),
				BatchSize:         rtInt(t, "batch", 1, 1000),
				RequestsPerMinute: rtInt(t, "rpm", 1, 600),
				BackoffInitial:    rtStr(t, "bi", rtDur()),
				BackoffMax:        rtStr(t, "bm", rtDur()),
			}
		}
		return c
	})
}

// decorate inserts line comments, block comments and trailing commas into
// printed JSON. Printed JSON has one token group per line and strings never
// span lines, so edits at line starts and ends are always outside strings.
func decorate(t *rapid.T, printed []byte) []byte {
	lines := strings.Split(strings.TrimRight(string(printed), "\n"), "\n")
	var out strings.Builder
	comment := rapid.SampledFrom([]string{"note", "a, b", "x */ y", "// nested", "\"quoted\"", ""})
	for i, line := range lines {
		switch rapid.IntRange(0, 3).Draw(t, "before") {
		case 1:
			out.WriteString("// " + strings.ReplaceAll(comment.Draw(t, "lc"), "\n", " ") + "\n")
		case 2:
			out.WriteString("/* " + strings.ReplaceAll(comment.Draw(t, "bc"), "*/", "") + " */\n")
		}
		trimmed := strings.TrimSpace(line)
		if i+1 < len(lines) && rapid.Bool().Draw(t, "trailing comma") {
			next := strings.TrimSpace(lines[i+1])
			last := trimmed[len(trimmed)-1]
			if (strings.HasPrefix(next, "}") || strings.HasPrefix(next, "]")) && last != '{' && last != '[' && last != ',' {
				line += ","
			}
		}
		out.WriteString(line)
		switch rapid.IntRange(0, 3).Draw(t, "after") {
		case 1:
			out.WriteString(" // " + strings.ReplaceAll(comment.Draw(t, "ec"), "\n", " "))
		case 2:
			out.WriteString(" /* " + strings.ReplaceAll(comment.Draw(t, "ebc"), "*/", "") + " */")
		}
		out.WriteByte('\n')
	}
	return []byte(out.String())
}

func TestPropertyConfigRoundTrip(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		c := rtConfig().Draw(t, "config")
		printed := Print(c)

		// Every printed $schema is the Bellu URL, written first.
		if !bytes.HasPrefix(printed, []byte("{\n  \"$schema\": \""+SchemaURL+"\"")) {
			t.Fatalf("printed document does not start with the Bellu $schema:\n%s", printed)
		}

		want := c
		want.Schema = SchemaURL

		for name, input := range map[string][]byte{
			"plain":     printed,
			"decorated": decorate(t, printed),
		} {
			layer, err := Parse("test.jsonc", input)
			if err != nil {
				t.Fatalf("%s: parse failed: %v\n%s", name, err, input)
			}
			if !reflect.DeepEqual(layer.Config, want) {
				t.Fatalf("%s: value changed\nwant %#v\ngot  %#v\n%s", name, want, layer.Config, input)
			}
			if again := Print(layer.Config); !bytes.Equal(again, printed) {
				t.Fatalf("%s: Print(Parse(Print(c))) differs\nfirst:\n%s\nsecond:\n%s", name, printed, again)
			}
		}
	})
}
