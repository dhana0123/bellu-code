// Command catalogsnap refreshes the bundled Model_Catalog snapshot,
// catalog/models.json, from endpoints.catalog.
//
// Usage: go run ./tools/catalogsnap [-url URL] [-providers ids] [-o catalog/models.json]
//
// The source is either a Bellu catalog or the models.dev layout (api.json).
// Only the providers Bellu Code has an adapter for are kept (see -providers),
// so Settings lists no provider that cannot serve a request.
//
// The URL defaults to the BELLU_CATALOG_URL environment variable. The content
// is fetched within catalog.FetchTimeout and validated with catalog.Parse; a
// failure leaves the output file untouched. Providers and models are sorted by
// id, fields have a fixed order and the file ends with a newline, so the same
// catalog always gives the same bytes.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/dhana0123/bellu-code/internal/core/catalog"
	"github.com/dhana0123/bellu-code/internal/core/config"
)

// defaultProviders are the providers with an adapter in this build: the native
// ones, the key providers and OpenRouter. Local servers report their own list.
const defaultProviders = "anthropic,openai,google,amazon-bedrock,github-copilot,openrouter,xai,azure"

func main() {
	os.Exit(run(context.Background(), os.Args[1:], os.Getenv, os.Stderr))
}

func run(ctx context.Context, args []string, getenv func(string) string, stderr io.Writer) int {
	_, env, _ := config.EndpointSetting(config.EndpointCatalog)
	fs := flag.NewFlagSet("catalogsnap", flag.ContinueOnError)
	fs.SetOutput(stderr)
	src := fs.String("url", getenv(env), "catalog source URL (default $"+env+")")
	only := fs.String("providers", defaultProviders, "comma-separated provider ids to keep; empty keeps all")
	out := fs.String("o", filepath.Join("catalog", "models.json"), "output file")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	n, err := snapshot(ctx, http.DefaultClient, *src, *out, splitIDs(*only))
	if err != nil {
		fmt.Fprintln(stderr, "catalogsnap:", err)
		return 1
	}
	fmt.Fprintf(stderr, "catalogsnap: wrote %d models to %s\n", n, *out)
	return 0
}

// snapshot fetches and validates the catalog at src and writes it to out. It
// returns the number of models written.
func snapshot(ctx context.Context, client *http.Client, src, out string, only []string) (int, error) {
	if !config.ValidEndpointURL(src) {
		return 0, errors.New("no catalog source: pass -url or set an absolute http or https URL")
	}
	snap, err := catalog.Fetch(ctx, client, src)
	if err != nil {
		return 0, err
	}
	if len(only) > 0 {
		for pid := range snap {
			if !slices.Contains(only, pid) {
				delete(snap, pid)
			}
		}
		if len(snap) == 0 {
			return 0, fmt.Errorf("the catalog has none of the providers %s", strings.Join(only, ","))
		}
	}
	data := Encode(snap)
	if _, err := catalog.Parse(data); err != nil {
		return 0, fmt.Errorf("encoded catalog does not parse: %w", err)
	}
	if err := writeFile(out, data); err != nil {
		return 0, err
	}
	n := 0
	for _, p := range snap {
		n += len(p.Models)
	}
	return n, nil
}

// splitIDs splits a comma-separated list, dropping blanks.
func splitIDs(s string) []string {
	var ids []string
	for _, id := range strings.Split(s, ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

// writeFile replaces path through a temporary file in the same directory so a
// failed write never leaves a partial snapshot.
func writeFile(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".catalogsnap-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o644); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Encode writes snap in the bundled file layout: two-space indentation, one
// line per model field, ids sorted, and a trailing newline.
func Encode(snap catalog.Snapshot) []byte {
	var b bytes.Buffer
	b.WriteString("{\n  \"version\": 1,\n  \"providers\": {")
	pids := sortedKeys(snap)
	for i, pid := range pids {
		p := snap[pid]
		b.WriteString(sep(i) + "\n    " + str(pid) + ": {\n")
		if p.Name != "" {
			b.WriteString("      \"name\": " + str(p.Name) + ",\n")
		}
		b.WriteString("      \"models\": {")
		for j, mid := range sortedKeys(p.Models) {
			b.WriteString(sep(j) + "\n        " + str(mid) + ": {\n")
			writeModel(&b, p.Models[mid])
			b.WriteString("        }")
		}
		b.WriteString("\n      }\n    }")
	}
	if len(pids) > 0 {
		b.WriteString("\n  ")
	}
	b.WriteString("}\n}\n")
	return b.Bytes()
}

func writeModel(b *bytes.Buffer, m catalog.Model) {
	const ind = "          "
	lines := []string{"\"name\": " + str(m.Name)}
	if m.ReleaseDate != "" {
		lines = append(lines, "\"release_date\": "+str(m.ReleaseDate))
	}
	limit := []string{field("context", num(m.Limit.Context))}
	if m.Limit.Input != 0 {
		limit = append(limit, field("input", num(m.Limit.Input)))
	}
	limit = append(limit, field("output", num(m.Limit.Output)))
	cost := []string{field("input", num(m.Cost.Input)), field("output", num(m.Cost.Output))}
	if m.Cost.CacheRead != 0 {
		cost = append(cost, field("cache_read", num(m.Cost.CacheRead)))
	}
	if m.Cost.CacheWrite != 0 {
		cost = append(cost, field("cache_write", num(m.Cost.CacheWrite)))
	}
	c := m.Capabilities
	caps := []string{
		field("tools", num(c.Tools)), field("reasoning", num(c.Reasoning)),
		field("attachment", num(c.Attachment)), field("temperature", num(c.Temperature)),
	}
	if len(c.Input) > 0 {
		caps = append(caps, field("input", list(c.Input)))
	}
	if len(c.Output) > 0 {
		caps = append(caps, field("output", list(c.Output)))
	}
	lines = append(lines,
		"\"limit\": "+object(limit), "\"cost\": "+object(cost), "\"capabilities\": "+object(caps))
	b.WriteString(ind + strings.Join(lines, ",\n"+ind) + "\n")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

func sep(i int) string {
	if i == 0 {
		return ""
	}
	return ","
}

func object(fields []string) string { return "{ " + strings.Join(fields, ", ") + " }" }

func field(k, v string) string { return str(k) + ": " + v }

func list(items []string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = str(s)
	}
	return "[" + strings.Join(parts, ", ") + "]"
}

// str and num encode JSON scalars; marshalling a string, bool or finite
// number cannot fail.
func str(s string) string { return num(s) }

func num(v any) string {
	out, _ := json.Marshal(v)
	return string(out)
}
