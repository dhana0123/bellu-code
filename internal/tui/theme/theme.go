package theme

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

//go:generate sh -c "cp ../../../web/packages/ui/src/brand/themes/bellu.json bellu.json"

//go:embed bellu.json
var belluJSON []byte

// SurfaceBase is the token translucent colors are composited over.
const SurfaceBase = "surface-base"

// Mode is a palette mode.
type Mode string

const (
	Light Mode = "light"
	Dark  Mode = "dark"
)

// Token is a theme token name, identical to the Web_App's.
type Token string

// RGB is an opaque 24-bit color.
type RGB struct{ R, G, B uint8 }

// Hex returns the #rrggbb form.
func (c RGB) Hex() string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

// Mode holds the raw sections of one palette mode.
type rawMode struct {
	Palette     map[string]string `json:"palette"`
	Overrides   map[string]string `json:"overrides"`
	V2Overrides map[string]string `json:"v2Overrides"`
}

// File is a parsed theme file.
type File struct {
	Name  string  `json:"name"`
	ID    string  `json:"id"`
	Light rawMode `json:"light"`
	Dark  rawMode `json:"dark"`
}

// Theme is a fully resolved theme.
type Theme struct {
	Name   string
	ID     string
	Tokens map[Mode]map[Token]RGB
}

// Color returns the color for a token in a mode.
func (t *Theme) Color(m Mode, tok Token) (RGB, error) {
	c, ok := t.Tokens[m][tok]
	if !ok {
		return RGB{}, fmt.Errorf("theme: missing token %q in %s mode", tok, m)
	}
	return c, nil
}

// Parse decodes theme JSON.
func Parse(data []byte) (*File, error) {
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("theme: invalid JSON: %w", err)
	}
	return &f, nil
}

// Bellu returns the embedded Bellu theme, resolved.
func Bellu() (*Theme, error) {
	f, err := Parse(belluJSON)
	if err != nil {
		return nil, err
	}
	t, err := Resolve(f)
	if err != nil {
		return nil, err
	}
	// Dark mode draws primary text and lines with the Web_App text accent.
	t.Tokens[Dark]["primary"] = BrandTextOnDark
	return t, nil
}

// Brand colors of the Web_App: the tile and fill color is Bellu red (brand-600),
// and in dark mode text and lines use the lighter text accent (brand-500), as
// the Web_App does, so orange text does not read as red on a dark background.
var (
	BrandFill       = RGB{0xFF, 0x4A, 0x23} // #FF4A23
	BrandTextOnDark = RGB{0xFF, 0x7F, 0x5E} // #FF7F5E
)

// Resolve resolves both modes of a file.
func Resolve(f *File) (*Theme, error) {
	t := &Theme{Name: f.Name, ID: f.ID, Tokens: map[Mode]map[Token]RGB{}}
	for m, raw := range map[Mode]rawMode{Light: f.Light, Dark: f.Dark} {
		r, err := ResolveMode(raw.Palette, raw.Overrides, raw.V2Overrides)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", m, err)
		}
		t.Tokens[m] = r
	}
	return t, nil
}

// errNotColor marks a value that is not a color (a shadow, a font family, a
// relative color, or a reference to a token the file does not define).
var errNotColor = errors.New("not a color")

type rgba struct {
	r, g, b, a uint8
}

// ResolveMode merges v2Overrides, then palette, then overrides (later wins),
// follows var(--x) chains with cycle detection, and composites alpha over surface-base.
func ResolveMode(palette, overrides, v2 map[string]string) (map[Token]RGB, error) {
	merged := map[string]string{}
	for _, src := range []map[string]string{v2, palette, overrides} {
		for k, v := range src {
			merged[k] = v
		}
	}
	cache := map[string]rgba{}
	var resolve func(name string, stack []string) (rgba, error)
	resolve = func(name string, stack []string) (rgba, error) {
		if c, ok := cache[name]; ok {
			return c, nil
		}
		for _, s := range stack {
			if s == name {
				return rgba{}, fmt.Errorf("theme: reference cycle %s", strings.Join(append(stack, name), " -> "))
			}
		}
		raw, ok := merged[name]
		if !ok {
			return rgba{}, fmt.Errorf("theme: missing token %q: %w", name, errNotColor)
		}
		var c rgba
		if ref, isVar := parseVar(raw); isVar {
			var err error
			if c, err = resolve(ref, append(stack, name)); err != nil {
				return rgba{}, err
			}
		} else {
			var err error
			if c, err = parseColor(raw); err != nil {
				return rgba{}, fmt.Errorf("token %q: %w", name, err)
			}
		}
		cache[name] = c
		return c, nil
	}

	names := make([]string, 0, len(merged))
	for k := range merged {
		names = append(names, k)
	}
	sort.Strings(names)
	all := map[string]rgba{}
	for _, n := range names {
		c, err := resolve(n, nil)
		if err != nil {
			// v2Overrides carries CSS values that are not colors; skip those
			// unless the token is also defined by palette or overrides.
			_, strict := palette[n]
			_, strictO := overrides[n]
			if errors.Is(err, errNotColor) && !strict && !strictO {
				continue
			}
			return nil, err
		}
		all[n] = c
	}
	bg := rgba{a: 255}
	if s, ok := all[SurfaceBase]; ok {
		bg = composite(s, rgba{a: 255})
	}
	out := make(map[Token]RGB, len(all))
	for n, c := range all {
		o := composite(c, bg)
		out[Token(n)] = RGB{o.r, o.g, o.b}
	}
	return out, nil
}

func composite(fg, bg rgba) rgba {
	if fg.a == 255 {
		return fg
	}
	mix := func(f, b uint8) uint8 {
		return uint8((uint32(f)*uint32(fg.a) + uint32(b)*uint32(255-fg.a) + 127) / 255)
	}
	return rgba{mix(fg.r, bg.r), mix(fg.g, bg.g), mix(fg.b, bg.b), 255}
}

func parseVar(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "var(--") && strings.HasSuffix(s, ")") {
		return strings.TrimSpace(s[6 : len(s)-1]), true
	}
	return "", false
}

func parseColor(s string) (rgba, error) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "#") {
		return ParseHex(s)
	}
	if strings.HasPrefix(s, "rgba(") && strings.HasSuffix(s, ")") {
		p := strings.Split(s[5:len(s)-1], ",")
		if len(p) == 4 {
			var v [3]uint8
			for i := 0; i < 3; i++ {
				n, err := strconv.ParseUint(strings.TrimSpace(p[i]), 10, 8)
				if err != nil {
					return rgba{}, fmt.Errorf("theme: invalid color %q", s)
				}
				v[i] = uint8(n)
			}
			a, err := strconv.ParseFloat(strings.TrimSpace(p[3]), 64)
			if err != nil || a < 0 || a > 1 {
				return rgba{}, fmt.Errorf("theme: invalid color %q", s)
			}
			return rgba{v[0], v[1], v[2], uint8(a*255 + 0.5)}, nil
		}
	}
	return rgba{}, fmt.Errorf("theme: %q: %w", s, errNotColor)
}

// ParseHex parses #rgb, #rrggbb and #rrggbbaa.
func ParseHex(s string) (rgba, error) {
	bad := fmt.Errorf("theme: invalid hex color %q", s)
	if !strings.HasPrefix(s, "#") {
		return rgba{}, bad
	}
	h := s[1:]
	if len(h) == 3 {
		h = string([]byte{h[0], h[0], h[1], h[1], h[2], h[2]})
	}
	if len(h) != 6 && len(h) != 8 {
		return rgba{}, bad
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil || strings.ContainsAny(h, "+-_ ") {
		return rgba{}, bad
	}
	if len(h) == 6 {
		v = v<<8 | 0xff
	}
	return rgba{uint8(v >> 24), uint8(v >> 16), uint8(v >> 8), uint8(v)}, nil
}
