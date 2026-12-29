package prefs

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Kind is the value type of an extension key.
type Kind int

// Extension key kinds.
const (
	KindBool Kind = iota
	KindInt
	KindFloat
	KindString
)

// Key describes one `tui.*` preference added with RegisterExt. It follows the
// rules of the built-in keys (Requirement 15): the environment overrides the
// configuration file, which overrides Default; an invalid value is ignored with
// a Warning and the next lower level is used; Marshal then Parse returns the
// same values.
type Key struct {
	// Name is the key inside the `tui` section, for example "scroll_acceleration".
	Name string
	// Env is the environment variable that overrides the file; empty for none.
	Env  string
	Kind Kind
	// Default has the Go type of Kind: bool, int, float64 or string.
	Default any
	// Min and Max bound an Int or Float key; they apply only when Min < Max.
	Min, Max float64
	// Enum lists the allowed values of a String key; empty allows any text.
	Enum []string
	// Aliases maps an old value of a String key to the value now used, so a
	// saved file with the old value still loads.
	Aliases map[string]string
	// Doc is a one-line description for settings pages.
	Doc string
}

var ext = struct {
	mu   sync.RWMutex
	keys map[string]Key
}{keys: map[string]Key{}}

// RegisterExt adds a preference key. It panics when the name or the
// environment variable is empty, already used by a built-in or an earlier
// extension, or when Default does not fit Kind and the bounds. Call it from an
// init function so the key exists before the first Load.
func RegisterExt(k Key) {
	if strings.TrimSpace(k.Name) == "" {
		panic("prefs: RegisterExt: empty key name")
	}
	for _, d := range keyDefs {
		if d.key == k.Name {
			panic("prefs: RegisterExt: " + k.Name + " is a built-in key")
		}
		if k.Env != "" && d.env == k.Env {
			panic("prefs: RegisterExt: environment variable " + k.Env + " is a built-in key's")
		}
	}
	norm, err := k.apply(k.Default, false)
	if err != nil {
		panic("prefs: RegisterExt: default of " + k.Name + ": " + err.Error())
	}
	k.Default = norm
	ext.mu.Lock()
	defer ext.mu.Unlock()
	for _, o := range ext.keys {
		if o.Name == k.Name {
			panic("prefs: RegisterExt: duplicate key " + k.Name)
		}
		if k.Env != "" && o.Env == k.Env {
			panic("prefs: RegisterExt: duplicate environment variable " + k.Env)
		}
	}
	ext.keys[k.Name] = k
}

// ExtKeys returns the registered extension keys ordered by name.
func ExtKeys() []Key {
	ext.mu.RLock()
	defer ext.mu.RUnlock()
	out := make([]Key, 0, len(ext.keys))
	for _, k := range ext.keys {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func extKey(name string) (Key, bool) {
	ext.mu.RLock()
	defer ext.mu.RUnlock()
	k, ok := ext.keys[name]
	return k, ok
}

// apply validates v for k and returns it with the Go type of the kind.
// fromEnv allows text conversion; v is then an envValue.
func (k Key) apply(v any, fromEnv bool) (any, error) {
	if fromEnv {
		if s, ok := v.(string); ok {
			v = envValue(s)
		}
	}
	switch k.Kind {
	case KindBool:
		return asBool(v)
	case KindInt:
		lo, hi := math.MinInt32, math.MaxInt32
		if k.Min < k.Max {
			lo, hi = int(k.Min), int(k.Max)
		}
		return asIntRange(v, lo, hi)
	case KindFloat:
		f, err := asFloat(v)
		if err != nil {
			return nil, err
		}
		if k.Min < k.Max && (f < k.Min || f > k.Max) {
			return nil, fmt.Errorf("%v is outside %v..%v", f, k.Min, k.Max)
		}
		return f, nil
	case KindString:
		if len(k.Aliases) > 0 {
			switch t := v.(type) {
			case string:
				if a, ok := k.Aliases[t]; ok {
					v = a
				}
			case envValue:
				if a, ok := k.Aliases[string(t)]; ok {
					v = a
				}
			}
		}
		if len(k.Enum) > 0 {
			return asEnum(v, k.Enum...)
		}
		return asString(v)
	}
	return nil, fmt.Errorf("unknown kind %d", k.Kind)
}

func asFloat(v any) (float64, error) {
	var f float64
	switch t := v.(type) {
	case float64:
		f = t
	case int:
		f = float64(t)
	case int64:
		f = float64(t)
	case envValue:
		g, err := strconv.ParseFloat(strings.TrimSpace(string(t)), 64)
		if err != nil {
			return 0, fmt.Errorf("%q is not a number", t)
		}
		f = g
	default:
		return 0, fmt.Errorf("expected a number, got %T", v)
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("expected a finite number")
	}
	return f, nil
}

// extDefaults returns the default value of every extension key, or nil when
// none is registered so that Default stays equal to the built-in set.
func extDefaults() map[string]any {
	ks := ExtKeys()
	if len(ks) == 0 {
		return nil
	}
	m := make(map[string]any, len(ks))
	for _, k := range ks {
		m[k.Name] = k.Default
	}
	return m
}

// loadExt applies the extension keys with the same precedence as the built-in
// ones and marks their names in known so they are not reported as unknown.
func loadExt(p *Prefs, section map[string]any, getenv func(string) string, known map[string]bool) []Warning {
	var warns []Warning
	for _, k := range ExtKeys() {
		known[k.Name] = true
		if i := strings.IndexByte(k.Name, '.'); i > 0 {
			known[k.Name[:i]] = true // the table of a dotted name, for example `attention`
		}
		if p.Ext == nil {
			p.Ext = map[string]any{}
		}
		if _, ok := p.Ext[k.Name]; !ok {
			p.Ext[k.Name] = k.Default
		}
		if k.Env != "" && getenv != nil {
			if raw := getenv(k.Env); raw != "" {
				if v, err := k.apply(raw, true); err == nil {
					p.Ext[k.Name] = v
					continue
				} else {
					warns = append(warns, Warning{k.Env, "ignored: " + err.Error()})
				}
			}
		}
		if raw, ok := sectionValue(section, k.Name); ok {
			if v, err := k.apply(raw, false); err != nil {
				warns = append(warns, Warning{k.Name, "ignored: " + err.Error()})
			} else {
				p.Ext[k.Name] = v
			}
		}
	}
	return warns
}

// marshalExt adds the extension values to the `tui` section.
func marshalExt(p Prefs, out map[string]any) {
	for _, k := range ExtKeys() {
		if v, ok := p.Ext[k.Name]; ok {
			out[k.Name] = v
		} else {
			out[k.Name] = k.Default
		}
	}
}

func (p Prefs) ext(name string, kind Kind) any {
	k, ok := extKey(name)
	if !ok || k.Kind != kind {
		return nil
	}
	if v, ok := p.Ext[name]; ok {
		return v
	}
	return k.Default
}

// Bool returns the value of the bool extension key name; false when the key is
// not registered or not a bool key.
func (p Prefs) Bool(name string) bool { b, _ := p.ext(name, KindBool).(bool); return b }

// Int returns the value of the int extension key name; 0 when the key is not
// registered or not an int key.
func (p Prefs) Int(name string) int { n, _ := p.ext(name, KindInt).(int); return n }

// Float returns the value of the float extension key name; 0 when the key is
// not registered or not a float key.
func (p Prefs) Float(name string) float64 { f, _ := p.ext(name, KindFloat).(float64); return f }

// String returns the value of the string extension key name; "" when the key
// is not registered or not a string key.
func (p Prefs) String(name string) string { s, _ := p.ext(name, KindString).(string); return s }

// sectionValue reads name from the section. A dotted name is found as that
// flat key or as nested tables: "attention.sound" is {"attention": {"sound": v}}.
func sectionValue(section map[string]any, name string) (any, bool) {
	if v, ok := section[name]; ok {
		return v, true
	}
	cur := section
	parts := strings.Split(name, ".")
	for i, part := range parts {
		v, ok := cur[part]
		if !ok {
			return nil, false
		}
		if i == len(parts)-1 {
			return v, true
		}
		next, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		cur = next
	}
	return nil, false
}
