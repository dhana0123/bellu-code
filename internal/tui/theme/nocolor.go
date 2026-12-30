package theme

import (
	"strconv"
	"strings"
)

// NoColor reports whether NO_COLOR is set to a non-empty value.
func NoColor(getenv func(string) string) bool { return getenv("NO_COLOR") != "" }

// Role is a UI state that has to stay distinguishable without color.
type Role int

const (
	RoleFocus Role = iota
	RoleSelection
	RoleDiffAdd
	RoleDiffDelete
	RoleError
)

// SGR attribute codes used when color is off.
const (
	AttrBold      = 1
	AttrUnderline = 4
	AttrReverse   = 7
)

type roleStyle struct {
	token  Token
	attrs  []int
	symbol string
}

var roleStyles = map[Role]roleStyle{
	RoleFocus:      {"primary", []int{AttrReverse}, "»"},
	RoleSelection:  {"primary", []int{AttrReverse}, ">"},
	RoleDiffAdd:    {"diffAdd", []int{AttrBold}, "+"},
	RoleDiffDelete: {"diffDelete", []int{AttrUnderline}, "-"},
	RoleError:      {"error", []int{AttrBold}, "!"},
}

// Attrs returns the SGR attributes and symbol a role uses under NO_COLOR.
func Attrs(r Role) (attrs []int, symbol string) {
	s := roleStyles[r]
	return append([]int(nil), s.attrs...), s.symbol
}

// Profile renders role-styled text for one terminal configuration.
type Profile struct {
	Theme   *Theme
	Mode    Mode
	Depth   Depth
	NoColor bool
}

// Paint wraps text for a role. With color it sets the foreground to the role's
// token (reduced to the profile depth). Under NO_COLOR it emits only SGR 1, 4
// or 7 and prefixes the role's symbol, so the output holds no color parameter.
func (p Profile) Paint(r Role, text string) string {
	s := roleStyles[r]
	if p.NoColor {
		codes := make([]string, len(s.attrs))
		for i, a := range s.attrs {
			codes[i] = strconv.Itoa(a)
		}
		return "\x1b[" + strings.Join(codes, ";") + "m" + s.symbol + text + "\x1b[0m"
	}
	c, err := p.Theme.Color(p.Mode, s.token)
	if err != nil {
		return text
	}
	return "\x1b[" + fgSGR(c, p.Depth) + "m" + text + "\x1b[0m"
}
