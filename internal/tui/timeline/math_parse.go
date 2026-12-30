package timeline

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Limits of the math and diagram renderers (Requirement 22.36). Input longer
// than MaxMathChars source characters or nested deeper than MaxMathDepth is
// drawn as its source.
const (
	MaxMathChars = 100000
	MaxMathDepth = 256
)

// LinearizeMath converts a TeX formula to one row of Unicode text: Greek
// letters, super and subscripts, \frac as a/b, \sqrt as √, operators, arrows,
// sets and matrices as (a, b; c, d). Top-level line breaks (\\) become "; ".
// It returns ok=false for text it cannot convert: an unknown command, an
// unbalanced brace, an unknown environment, a control character, more than
// MaxMathChars characters or more than MaxMathDepth levels of nesting. It is a
// pure function and never panics.
func LinearizeMath(src string) (string, bool) {
	lines, ok := linearizeMathLines(src)
	if !ok {
		return "", false
	}
	return strings.Join(lines, "; "), true
}

// linearizeMathLines is LinearizeMath that keeps the top-level line breaks as
// separate lines. The result holds at least one non-empty line.
func linearizeMathLines(src string) (lines []string, ok bool) {
	defer func() {
		if recover() != nil {
			lines, ok = nil, false
		}
	}()
	if utf8.RuneCountInString(src) > MaxMathChars {
		return nil, false
	}
	p := &mathParser{rs: []rune(src)}
	out := p.seq(0, false)
	if p.bad || p.pos < len(p.rs) {
		return nil, false
	}
	for _, l := range strings.Split(out, "\n") {
		if l = strings.Join(strings.Fields(l), " "); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return nil, false
	}
	return lines, true
}

type mathParser struct {
	rs  []rune
	pos int
	bad bool
}

func (p *mathParser) fail() string { p.bad = true; return "" }

func (p *mathParser) peek() rune {
	if p.pos < len(p.rs) {
		return p.rs[p.pos]
	}
	return 0
}

func (p *mathParser) skipSpace() {
	for p.pos < len(p.rs) && unicode.IsSpace(p.rs[p.pos]) {
		p.pos++
	}
}

// seq reads atoms until the end of the text, a closing brace or, in an
// environment, a cell or row separator or \end. It does not consume the stop.
func (p *mathParser) seq(depth int, inEnv bool) string {
	if depth > MaxMathDepth {
		return p.fail()
	}
	var b strings.Builder
	for p.pos < len(p.rs) && !p.bad {
		c := p.rs[p.pos]
		switch {
		case c == '}':
			if depth == 0 {
				return p.fail()
			}
			return b.String()
		case c == '{':
			p.pos++
			s := p.seq(depth+1, false)
			if p.bad {
				return ""
			}
			if p.peek() != '}' {
				return p.fail()
			}
			p.pos++
			b.WriteString(s)
		case c == '^' || c == '_':
			p.pos++
			arg := p.arg(depth + 1)
			if p.bad {
				return ""
			}
			b.WriteString(script(c == '^', arg))
		case c == '&':
			if inEnv {
				return b.String()
			}
			p.pos++
			b.WriteByte(' ')
		case c == '\\':
			if inEnv && (p.hasPrefix(`\\`) || p.hasPrefix(`\end`)) {
				return b.String()
			}
			p.pos++
			b.WriteString(p.command(depth))
		case c == '\n' || c == '\r' || c == '\t' || unicode.IsSpace(c):
			p.pos++
			b.WriteByte(' ')
		case c == '\'':
			p.pos++
			b.WriteString("′")
		case c == '~':
			p.pos++
			b.WriteByte(' ')
		case c == '%':
			for p.pos < len(p.rs) && p.rs[p.pos] != '\n' {
				p.pos++
			}
		case c == '$' || c == '#' || unicode.IsControl(c) || c == utf8.RuneError:
			return p.fail()
		default:
			p.pos++
			b.WriteRune(c)
		}
	}
	return b.String()
}

func (p *mathParser) hasPrefix(s string) bool {
	rs := []rune(s)
	if p.pos+len(rs) > len(p.rs) {
		return false
	}
	for i, r := range rs {
		if p.rs[p.pos+i] != r {
			return false
		}
	}
	if len(rs) > 1 && unicode.IsLetter(rs[len(rs)-1]) && p.pos+len(rs) < len(p.rs) && unicode.IsLetter(p.rs[p.pos+len(rs)]) {
		return false // \endx is another command
	}
	return true
}

// arg reads one argument: a braced group or one atom.
func (p *mathParser) arg(depth int) string {
	if depth > MaxMathDepth {
		return p.fail()
	}
	p.skipSpace()
	if p.pos >= len(p.rs) {
		return p.fail()
	}
	switch c := p.rs[p.pos]; c {
	case '{':
		p.pos++
		s := p.seq(depth+1, false)
		if p.bad {
			return ""
		}
		if p.peek() != '}' {
			return p.fail()
		}
		p.pos++
		return strings.Join(strings.Fields(s), " ")
	case '}', '^', '_', '&', '$', '#':
		return p.fail()
	case '\\':
		p.pos++
		return p.command(depth)
	default:
		if unicode.IsControl(c) {
			return p.fail()
		}
		p.pos++
		return string(c)
	}
}

// rawGroup reads a braced group as text, counting nested braces.
func (p *mathParser) rawGroup() string {
	p.skipSpace()
	if p.peek() != '{' {
		return p.fail()
	}
	p.pos++
	var b strings.Builder
	level := 1
	for p.pos < len(p.rs) {
		c := p.rs[p.pos]
		p.pos++
		switch {
		case c == '{':
			level++
			if level > MaxMathDepth {
				return p.fail()
			}
		case c == '}':
			level--
			if level == 0 {
				return b.String()
			}
		case c == '\\' && p.pos < len(p.rs) && strings.ContainsRune(`{}$%&_#\`, p.rs[p.pos]):
			c = p.rs[p.pos]
			p.pos++
		case unicode.IsControl(c) && c != '\n' && c != '\t':
			return p.fail()
		case c == '\n' || c == '\t':
			c = ' '
		}
		b.WriteRune(c)
	}
	return p.fail()
}

func (p *mathParser) cmdName() string {
	if p.pos >= len(p.rs) {
		return ""
	}
	if !unicode.IsLetter(p.rs[p.pos]) {
		p.pos++
		return string(p.rs[p.pos-1])
	}
	start := p.pos
	for p.pos < len(p.rs) && unicode.IsLetter(p.rs[p.pos]) && p.rs[p.pos] < 0x80 {
		p.pos++
	}
	return string(p.rs[start:p.pos])
}

// command handles the text after a backslash.
func (p *mathParser) command(depth int) string {
	name := p.cmdName()
	if name == "" {
		return p.fail()
	}
	switch name {
	case `\`:
		return "\n"
	case ",", ":", ";", " ", "quad", "qquad", "enspace", "thinspace":
		return " "
	case "!", "displaystyle", "textstyle", "scriptstyle", "scriptscriptstyle", "limits", "nolimits", "-":
		return ""
	case "frac", "dfrac", "tfrac", "cfrac":
		a := p.arg(depth + 1)
		b := p.arg(depth + 1)
		if p.bad {
			return ""
		}
		return paren(a) + "/" + paren(b)
	case "binom", "dbinom", "tbinom":
		a := p.arg(depth + 1)
		b := p.arg(depth + 1)
		return "C(" + a + ", " + b + ")"
	case "sqrt":
		return p.sqrt(depth)
	case "text", "mbox", "textrm", "textbf", "textit", "textsf", "texttt", "hbox":
		return p.rawGroup()
	case "mathrm", "mathbf", "mathit", "mathsf", "mathtt", "boldsymbol", "bm", "mathfrak", "mathcal", "mathscr", "operatorname", "mathop", "mathrel", "mathbin", "mathord":
		return p.arg(depth + 1)
	case "mathbb":
		return mapRunes(p.arg(depth+1), doubleStruck)
	case "hat", "widehat", "bar", "vec", "dot", "ddot", "tilde", "widetilde", "overline", "underline", "check", "breve", "acute", "grave":
		return accent(name, p.arg(depth+1))
	case "not":
		a := p.arg(depth + 1)
		switch a {
		case "=":
			return "≠"
		case "∈":
			return "∉"
		case "⊂":
			return "⊄"
		case "⊆":
			return "⊈"
		case "<":
			return "≮"
		case ">":
			return "≯"
		}
		return a + "\u0338"
	case "left", "right", "big", "Big", "bigg", "Bigg", "bigl", "bigr", "Bigl", "Bigr", "biggl", "biggr", "Biggl", "Biggr", "middle":
		return p.delimiter()
	case "pmod":
		return " (mod " + p.arg(depth+1) + ")"
	case "bmod", "mod":
		return " mod "
	case "begin":
		return p.environment(depth)
	case "end":
		return p.fail()
	case "overset", "underset", "stackrel":
		a := p.arg(depth + 1)
		b := p.arg(depth + 1)
		if name == "underset" {
			return b + "_(" + a + ")"
		}
		return b + "^(" + a + ")"
	case "substack":
		return p.arg(depth + 1)
	}
	if s, ok := mathSymbols[name]; ok {
		return s
	}
	if _, ok := mathFuncs[name]; ok {
		out := name
		if r := p.peek(); unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\\' {
			out += " "
		}
		return out
	}
	return p.fail()
}

func (p *mathParser) sqrt(depth int) string {
	root := ""
	p.skipSpace()
	if p.peek() == '[' {
		p.pos++
		start := p.pos
		for p.pos < len(p.rs) && p.rs[p.pos] != ']' {
			p.pos++
		}
		if p.pos >= len(p.rs) {
			return p.fail()
		}
		root = strings.TrimSpace(string(p.rs[start:p.pos]))
		p.pos++
	}
	x := p.arg(depth + 1)
	if p.bad {
		return ""
	}
	sign := "√"
	switch root {
	case "":
	case "2":
	case "3":
		sign = "∛"
	case "4":
		sign = "∜"
	default:
		sign = "[" + root + "]√"
		if s, ok := scriptRunes(true, root); ok {
			sign = s + "√"
		}
	}
	return sign + paren(x)
}

// delimiter reads the delimiter after \left, \right and \big.
func (p *mathParser) delimiter() string {
	if p.pos >= len(p.rs) {
		return p.fail()
	}
	c := p.rs[p.pos]
	p.pos++
	if c != '\\' {
		if c == '.' {
			return ""
		}
		if strings.ContainsRune("()[]|/<>", c) {
			return string(c)
		}
		return p.fail()
	}
	n := p.cmdName()
	switch n {
	case "{", "}", "|", "langle", "rangle", "lfloor", "rfloor", "lceil", "rceil", "vert", "Vert", "lvert", "rvert", "lVert", "rVert", "backslash", "slash":
		if n == "{" || n == "}" {
			return n
		}
		if s, ok := mathSymbols[n]; ok {
			return s
		}
	}
	return p.fail()
}

var matrixDelims = map[string][2]string{
	"matrix": {"(", ")"}, "pmatrix": {"(", ")"}, "smallmatrix": {"(", ")"}, "array": {"(", ")"},
	"bmatrix": {"[", "]"}, "Bmatrix": {"{", "}"}, "vmatrix": {"|", "|"}, "Vmatrix": {"‖", "‖"},
	"cases": {"{", "}"},
}

var lineEnvs = map[string]bool{
	"aligned": true, "align": true, "align*": true, "gather": true, "gather*": true, "gathered": true,
	"equation": true, "equation*": true, "split": true, "eqnarray": true, "multline": true,
}

func (p *mathParser) environment(depth int) string {
	if depth+1 > MaxMathDepth {
		return p.fail()
	}
	env := strings.TrimSpace(p.rawGroup())
	if p.bad {
		return ""
	}
	d, isMatrix := matrixDelims[env]
	if !isMatrix && !lineEnvs[env] {
		return p.fail()
	}
	if env == "array" {
		p.rawGroup() // the column spec
		if p.bad {
			return ""
		}
	}
	var rows [][]string
	var cells []string
	for {
		cell := p.seq(depth+1, true)
		if p.bad {
			return ""
		}
		cells = append(cells, strings.Join(strings.Fields(cell), " "))
		switch {
		case p.hasPrefix(`&`):
			p.pos++
		case p.hasPrefix(`\\`):
			p.pos += 2
			rows = append(rows, cells)
			cells = nil
			p.skipSpace()
			if p.hasPrefix(`\end`) {
				cells = []string{""}
			}
		case p.hasPrefix(`\end`):
			p.pos += 4
			if strings.TrimSpace(p.rawGroup()) != env || p.bad {
				return p.fail()
			}
			if !(len(cells) == 1 && cells[0] == "" && len(rows) > 0) {
				rows = append(rows, cells)
			}
			return formatEnv(env, d, isMatrix, rows)
		default:
			return p.fail() // end of text inside the environment, or a stray character
		}
	}
}

func formatEnv(env string, d [2]string, isMatrix bool, rows [][]string) string {
	var lines []string
	for _, r := range rows {
		sep := ", "
		if !isMatrix {
			sep = " "
		}
		lines = append(lines, strings.Join(r, sep))
	}
	if !isMatrix {
		return strings.Join(lines, "\n")
	}
	return d[0] + strings.Join(lines, "; ") + d[1]
}

// paren wraps s in parentheses unless it is one word.
func paren(s string) string {
	if s == "" {
		return s
	}
	for _, r := range s {
		if !(unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || r == '.') {
			return "(" + s + ")"
		}
	}
	return s
}

func accent(name, s string) string {
	mark := map[string]string{
		"hat": "\u0302", "widehat": "\u0302", "bar": "\u0304", "vec": "\u20d7", "dot": "\u0307", "ddot": "\u0308",
		"tilde": "\u0303", "widetilde": "\u0303", "overline": "\u0305", "underline": "\u0332", "check": "\u030c",
		"breve": "\u0306", "acute": "\u0301", "grave": "\u0300",
	}[name]
	var b strings.Builder
	for _, r := range s {
		b.WriteRune(r)
		if !unicode.IsSpace(r) {
			b.WriteString(mark)
		}
	}
	return b.String()
}

func mapRunes(s string, m map[rune]rune) string {
	var b strings.Builder
	for _, r := range s {
		if x, ok := m[r]; ok {
			r = x
		}
		b.WriteRune(r)
	}
	return b.String()
}

// script renders ^arg or _arg: Unicode super or subscripts when every
// character has one, else ^x for one character and ^(text) for more.
func script(sup bool, arg string) string {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return ""
	}
	if s, ok := scriptRunes(sup, arg); ok {
		return s
	}
	mark := "_"
	if sup {
		mark = "^"
	}
	if utf8.RuneCountInString(arg) == 1 {
		return mark + arg
	}
	return mark + "(" + arg + ")"
}

func scriptRunes(sup bool, s string) (string, bool) {
	tbl := subRunes
	if sup {
		tbl = supRunes
	}
	var b strings.Builder
	for _, r := range s {
		x, ok := tbl[r]
		if !ok {
			return s, false
		}
		b.WriteRune(x)
	}
	return b.String(), true
}

func runeMap(from, to string) map[rune]rune {
	f, t := []rune(from), []rune(to)
	m := make(map[rune]rune, len(f))
	for i := range f {
		m[f[i]] = t[i]
	}
	return m
}

var supRunes = runeMap(
	"0123456789+-=()niabcdefghjklmoprstuvwxyzABDEGHIJKLMNOPRTUVW",
	"⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁼⁽⁾ⁿⁱᵃᵇᶜᵈᵉᶠᵍʰʲᵏˡᵐᵒᵖʳˢᵗᵘᵛʷˣʸᶻᴬᴰᴮᴱᴳᴴᴵᴶᴷᴸᴹᴺᴼᴾᴿᵀᵁⱽᵂ",
)

var subRunes = runeMap(
	"0123456789+-=()aehijklmnoprstuvx",
	"₀₁₂₃₄₅₆₇₈₉₊₋₌₍₎ₐₑₕᵢⱼₖₗₘₙₒₚᵣₛₜᵤᵥₓ",
)

var doubleStruck = func() map[rune]rune {
	m := map[rune]rune{'C': 'ℂ', 'H': 'ℍ', 'N': 'ℕ', 'P': 'ℙ', 'Q': 'ℚ', 'R': 'ℝ', 'Z': 'ℤ'}
	for r := 'A'; r <= 'Z'; r++ {
		if _, ok := m[r]; !ok {
			m[r] = 0x1D538 + (r - 'A')
		}
	}
	for r := 'a'; r <= 'z'; r++ {
		m[r] = 0x1D552 + (r - 'a')
	}
	for r := '0'; r <= '9'; r++ {
		m[r] = 0x1D7D8 + (r - '0')
	}
	return m
}()

var mathFuncs = map[string]struct{}{}

func init() {
	for _, f := range strings.Fields("sin cos tan cot sec csc arcsin arccos arctan sinh cosh tanh coth log ln lg exp lim limsup liminf max min sup inf det gcd lcm arg deg dim ker hom Pr") {
		mathFuncs[f] = struct{}{}
	}
}

var mathSymbols = func() map[string]string {
	m := map[string]string{}
	add := func(pairs string) {
		f := strings.Fields(pairs)
		for i := 0; i+1 < len(f); i += 2 {
			m[f[i]] = f[i+1]
		}
	}
	add(`alpha α beta β gamma γ delta δ epsilon ϵ varepsilon ε zeta ζ eta η theta θ vartheta ϑ iota ι kappa κ lambda λ mu μ nu ν xi ξ pi π varpi ϖ rho ρ varrho ϱ sigma σ varsigma ς tau τ upsilon υ phi ϕ varphi φ chi χ psi ψ omega ω
		Gamma Γ Delta Δ Theta Θ Lambda Λ Xi Ξ Pi Π Sigma Σ Upsilon Υ Phi Φ Psi Ψ Omega Ω`)
	add(`le ≤ leq ≤ ge ≥ geq ≥ ne ≠ neq ≠ ll ≪ gg ≫ approx ≈ equiv ≡ sim ∼ simeq ≃ cong ≅ propto ∝ doteq ≐ prec ≺ succ ≻ preceq ⪯ succeq ⪰
		times × cdot · div ÷ pm ± mp ∓ ast ∗ star ⋆ circ ∘ bullet • oplus ⊕ ominus ⊖ otimes ⊗ odot ⊙ setminus ∖ ltimes ⋉ rtimes ⋊
		sum ∑ prod ∏ coprod ∐ int ∫ iint ∬ iiint ∭ oint ∮ bigcup ⋃ bigcap ⋂ bigoplus ⨁ bigotimes ⨂ bigvee ⋁ bigwedge ⋀
		infty ∞ partial ∂ nabla ∇ emptyset ∅ varnothing ∅ forall ∀ exists ∃ nexists ∄ neg ¬ lnot ¬ land ∧ lor ∨ wedge ∧ vee ∨ top ⊤ bot ⊥ perp ⊥ vdash ⊢ models ⊨ therefore ∴ because ∵
		in ∈ notin ∉ ni ∋ subset ⊂ supset ⊃ subseteq ⊆ supseteq ⊇ subsetneq ⊊ supsetneq ⊋ cup ∪ cap ∩ sqcup ⊔ sqcap ⊓ uplus ⊎
		to → rightarrow → leftarrow ← gets ← leftrightarrow ↔ Rightarrow ⇒ Leftarrow ⇐ Leftrightarrow ⇔ implies ⟹ impliedby ⟸ iff ⟺ mapsto ↦ longmapsto ⟼
		longrightarrow ⟶ longleftarrow ⟵ longleftrightarrow ⟷ Longrightarrow ⟹ Longleftarrow ⟸ Longleftrightarrow ⟺ uparrow ↑ downarrow ↓ updownarrow ↕ Uparrow ⇑ Downarrow ⇓ nearrow ↗ searrow ↘ swarrow ↙ nwarrow ↖ hookrightarrow ↪ hookleftarrow ↩ rightharpoonup ⇀ leftharpoonup ↼ rightleftharpoons ⇌
		ldots … dots … cdots ⋯ vdots ⋮ ddots ⋱ angle ∠ measuredangle ∡ triangle △ square □ degree ° prime ′ dagger † ddagger ‡ hbar ℏ ell ℓ Re ℜ Im ℑ aleph ℵ wp ℘ imath ı jmath ȷ
		langle ⟨ rangle ⟩ lfloor ⌊ rfloor ⌋ lceil ⌈ rceil ⌉ vert | Vert ‖ lvert | rvert | lVert ‖ rVert ‖
		lbrace { rbrace } lbrack [ rbrack ] colon : mid ∣ parallel ∥ nmid ∤ nparallel ∦ smallsetminus ∖ checkmark ✓ copyright © pounds £ ldotp .`)
	for _, c := range []string{"%", "$", "&", "#", "_", "{", "}"} {
		m[c] = c
	}
	m["|"] = "‖"
	m["S"], m["P"] = "§", "¶"
	return m
}()
