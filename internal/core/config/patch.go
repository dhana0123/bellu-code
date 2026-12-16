package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tailscale/hujson"
)

// ApplyPatch applies a JSON merge patch (RFC 7386) to the JSONC document src
// and returns the edited document. Comments, trailing commas and the
// formatting of untouched members are kept. A null value removes a key;
// objects merge key by key; scalars and arrays replace. An empty src is
// treated as `{}`. The result is not validated against the schema; callers
// run Parse on it before writing it to disk.
func ApplyPatch(src []byte, patch map[string]any) ([]byte, error) {
	if len(bytes.TrimSpace(src)) == 0 {
		src = []byte("{}\n")
	}
	root, err := hujson.Parse(src)
	if err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if _, ok := root.Value.(*hujson.Object); !ok {
		return nil, fmt.Errorf("parse config: root must be an object")
	}
	var ops []map[string]any
	diffMerge(&root, "", patch, &ops)
	if len(ops) == 0 {
		return append([]byte(nil), src...), nil
	}
	raw, err := json.Marshal(ops)
	if err != nil {
		return nil, fmt.Errorf("encode patch: %w", err)
	}
	if err := root.Patch(raw); err != nil {
		return nil, fmt.Errorf("apply patch: %w", err)
	}
	root.Format() // indents inserted members; comments are kept
	out := tabsToSpaces(root.Pack())
	if !bytes.HasSuffix(out, []byte("\n")) {
		out = append(out, '\n')
	}
	return out, nil
}

// diffMerge turns a merge patch for the object at ptr into JSON Patch ops.
func diffMerge(cur *hujson.Value, ptr string, patch map[string]any, ops *[]map[string]any) {
	obj := cur.Value.(*hujson.Object)
	members := map[string]*hujson.Value{}
	for i := range obj.Members {
		m := &obj.Members[i]
		if lit, ok := m.Name.Value.(hujson.Literal); ok {
			members[lit.String()] = &m.Value
		}
	}
	for _, k := range sortedKeys(patch) {
		v := patch[k]
		p := ptr + "/" + escapePointer(k)
		existing, exists := members[k]
		if v == nil {
			if exists {
				*ops = append(*ops, map[string]any{"op": "remove", "path": p})
			}
			continue
		}
		if sub, ok := v.(map[string]any); ok && exists {
			if _, isObj := existing.Value.(*hujson.Object); isObj {
				diffMerge(existing, p, stripNulls(sub, false), ops)
				continue
			}
		}
		if sub, ok := v.(map[string]any); ok {
			v = stripNulls(sub, true)
		}
		op := "add" // "add" replaces an existing member
		*ops = append(*ops, map[string]any{"op": op, "path": p, "value": v})
	}
}

// stripNulls drops null members from a patch object that is being inserted
// whole (RFC 7386: nulls inside a new object mean nothing to remove). When
// keep is false the object is returned unchanged.
func stripNulls(m map[string]any, strip bool) map[string]any {
	if !strip {
		return m
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if v == nil {
			continue
		}
		if sub, ok := v.(map[string]any); ok {
			v = stripNulls(sub, true)
		}
		out[k] = v
	}
	return out
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	// insertion sort keeps this file free of extra imports
	for i := 1; i < len(keys); i++ {
		for j := i; j > 0 && keys[j-1] > keys[j]; j-- {
			keys[j-1], keys[j] = keys[j], keys[j-1]
		}
	}
	return keys
}

func escapePointer(s string) string {
	return strings.NewReplacer("~", "~0", "/", "~1").Replace(s)
}

// tabsToSpaces rewrites the leading tabs of each line (hujson's Format
// indents with tabs) as two spaces per level.
func tabsToSpaces(b []byte) []byte {
	lines := bytes.Split(b, []byte("\n"))
	for i, l := range lines {
		n := 0
		for n < len(l) && l[n] == '\t' {
			n++
		}
		if n > 0 {
			lines[i] = append(bytes.Repeat([]byte("  "), n), l[n:]...)
		}
	}
	return bytes.Join(lines, []byte("\n"))
}
