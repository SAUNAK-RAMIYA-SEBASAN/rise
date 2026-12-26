package preview

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// This file turns a small subset of LaTeX math into one line of Unicode.
// Anything it is not sure about fails, and the caller shows the source: a
// formula must never look right and mean something else.

type atomKind uint8

const (
	ordinary atomKind = iota // a letter, a number, a closed group
	operator                 // spaces on both sides
	comma                    // a space after
	opening
	closing
	function // sin, ∑: a space before a following operand
	spacing
)

type atom struct {
	s    string
	kind atomKind
	// alone is set when s is only clear without direct neighbors, such as
	// a/b or √x. wrapped is the form to use otherwise.
	wrapped string
	after   bool // only a following neighbor matters (√x)
	// group is set when a script on s would seem to belong to only its last
	// part, as in {2^3}^2 or {ab}^2.
	group bool
	// limits is set when scripts belong above and below s, as with a sum.
	limits bool
}

const maxMathDepth = 20

type mathParser struct {
	s     string
	pos   int
	depth int

	tall  bool // draw over several rows; see mathblock.go
	boxes []box
}

// mathText converts a formula without its dollar signs.
func mathText(src string) (string, bool) {
	if len(src) > 4096 || !utf8.ValidString(src) {
		return "", false
	}
	p := &mathParser{s: src}
	atoms, ok := p.list(0)
	if !ok {
		return "", false
	}
	return strings.TrimSpace(joinAtoms(atoms)), true
}

func (p *mathParser) skipSpace() {
	for p.pos < len(p.s) && strings.IndexByte(" \t\r\n", p.s[p.pos]) >= 0 {
		p.pos++
	}
}

// list parses up to the closing brace end, or to the end of input when it is 0.
func (p *mathParser) list(end byte) ([]atom, bool) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxMathDepth {
		return nil, false
	}
	var out []atom
	for {
		p.skipSpace()
		if p.pos >= len(p.s) {
			return out, end == 0 || end == 'C'
		}
		c := p.s[p.pos]
		if p.tall {
			if t := p.ending(); t != "" {
				return out, end == 'R' && t == `\right` || end == 'C' && t != `\right`
			}
		}
		if c == '}' {
			p.pos++
			return out, end == '}'
		}
		if c == '^' || c == '_' {
			if len(out) == 0 || !p.scripts(&out[len(out)-1]) {
				return nil, false
			}
			continue
		}
		a, ok := p.atom(false)
		if !ok {
			return nil, false
		}
		out = append(out, a)
	}
}

// scripts parses the ^ and _ that follow base. Each may appear once.
func (p *mathParser) scripts(base *atom) bool {
	if k := base.kind; k == operator || k == comma || k == opening || k == spacing {
		return false
	}
	if p.tall && (base.limits || hasBox(base.s)) {
		return p.tallScripts(base)
	}
	if base.wrapped != "" {
		base.s, base.wrapped = "("+base.s+")", ""
	} else if base.group {
		base.s = "(" + base.s + ")"
	}
	base.group = true // for a script outside the braces around this one
	var up, down bool
	for {
		p.skipSpace()
		if p.pos >= len(p.s) || p.s[p.pos] != '^' && p.s[p.pos] != '_' {
			return true
		}
		sub := p.s[p.pos] == '_'
		if sub && down || !sub && up {
			return false
		}
		up, down = up || !sub, down || sub
		p.pos++
		_, small, ok := p.script(sub)
		if !ok {
			return false
		}
		base.s += small
	}
}

// script parses what follows a ^ or _. It returns it as it is, and raised or
// lowered. A script always stays on one row.
func (p *mathParser) script(sub bool) (plain, small string, ok bool) {
	tall := p.tall
	p.tall = false
	arg, ok := p.arg()
	p.tall = tall
	if !ok {
		return "", "", false
	}
	s := strings.TrimSpace(joinAtoms(arg))
	switch {
	case s == "":
		return "", "", false
	case !sub && s == "∘":
		return s, "°", true
	case !sub && s == "′":
		return s, s, true
	}
	small = s
	for _, a := range arg {
		if a.kind == function || a.kind == spacing || a.kind == ordinary && strings.Contains(a.s, " ") {
			small = "" // here a space separates words, so it must stay
		}
	}
	if small != "" {
		small = script(strings.ReplaceAll(s, " ", ""), sub)
	}
	if small == "" || strings.HasSuffix(small, ")") {
		small = map[bool]string{false: "^(", true: "_("}[sub] + s + ")"
	}
	return s, small, true
}

// arg parses a braced group or a single token.
func (p *mathParser) arg() ([]atom, bool) {
	p.skipSpace()
	if p.pos >= len(p.s) {
		return nil, false
	}
	if p.s[p.pos] == '{' {
		p.pos++
		return p.list('}')
	}
	a, ok := p.atom(true)
	return []atom{a}, ok
}

// atom parses one unit. As an argument, "12" is only the "1".
func (p *mathParser) atom(isArg bool) (atom, bool) {
	c := p.s[p.pos]
	switch {
	case c == '\\':
		return p.command()
	case c == '{':
		p.depth++
		defer func() { p.depth-- }()
		p.pos++
		in, ok := p.list('}')
		if !ok {
			return atom{}, false
		}
		if len(in) == 1 {
			return in[0], true
		}
		for i := range in { // the neighbors outside the braces are unknown here
			if in[i].wrapped != "" {
				in[i].s, in[i].wrapped = in[i].wrapped, ""
			}
		}
		return atom{s: strings.TrimSpace(joinAtoms(in)), group: len(in) > 1}, true
	case c >= '0' && c <= '9':
		start := p.pos
		p.pos++
		for !isArg && p.pos < len(p.s) && (p.s[p.pos] >= '0' && p.s[p.pos] <= '9' ||
			p.s[p.pos] == '.' && p.pos+1 < len(p.s) && p.s[p.pos+1] >= '0' && p.s[p.pos+1] <= '9') {
			p.pos++
		}
		return atom{s: p.s[start:p.pos]}, true
	case strings.IndexByte("&%#$~\"^_}`@", c) >= 0:
		return atom{}, false
	}
	r, n := utf8.DecodeRuneInString(p.s[p.pos:])
	p.pos += n
	s := string(r)
	switch r {
	case '+', '-', '=', '<', '>', '*', ':', '/':
		return atom{s: s, kind: operator}, true
	case ',', ';':
		return atom{s: s, kind: comma}, true
	case '(', '[':
		return atom{s: s, kind: opening}, true
	case ')', ']':
		return atom{s: s, kind: closing}, true
	case '\'':
		return atom{s: "′"}, true
	case '|', '!', '.', '?':
		return atom{s: s}, true
	}
	if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Sm, r) {
		return atom{s: s}, true
	}
	return atom{}, false
}

func (p *mathParser) command() (atom, bool) {
	p.pos++
	if p.pos >= len(p.s) {
		return atom{}, false
	}
	start := p.pos
	for p.pos < len(p.s) && (p.s[p.pos]|0x20) >= 'a' && (p.s[p.pos]|0x20) <= 'z' {
		p.pos++
	}
	name := p.s[start:p.pos]
	if name == "" {
		c := p.s[p.pos]
		p.pos++
		switch c {
		case ',', ':', ';', ' ':
			return atom{s: " ", kind: spacing}, true
		case '!':
			return atom{kind: spacing}, true
		case '{':
			return atom{s: "{", kind: opening}, true
		case '}':
			return atom{s: "}", kind: closing}, true
		case '|':
			return atom{s: "‖"}, true
		case '%', '$', '#', '&', '_':
			return atom{s: string(c)}, true
		}
		return atom{}, false
	}
	if s, ok := mathSymbols[name]; ok {
		return atom{s: s}, true
	}
	if s, ok := mathOperators[name]; ok {
		return atom{s: s, kind: operator}, true
	}
	if s, ok := mathBig[name]; ok {
		return atom{s: s, kind: function, limits: true}, true
	}
	if strings.Contains(mathFunctions, " "+name+" ") {
		return atom{s: name, kind: function, limits: strings.Contains(mathLimits, " "+name+" ")}, true
	}
	if mark, ok := mathAccents[name]; ok {
		arg, ok := p.arg()
		s := joinAtoms(arg)
		if !ok || utf8.RuneCountInString(s) != 1 || hasBox(s) {
			return atom{}, false
		}
		return atom{s: s + mark}, true
	}
	if p.tall {
		if a, ok, known := p.tallCommand(name); known {
			return a, ok
		}
	}
	switch name {
	case "quad", "qquad":
		return atom{s: "  ", kind: spacing}, true
	case "left", "right":
		p.skipSpace()
		if p.pos >= len(p.s) || p.s[p.pos] == '.' {
			return atom{}, false
		}
		a, ok := p.atom(true)
		if name == "left" {
			a.kind = opening
		} else {
			a.kind = closing
		}
		return a, ok && a.wrapped == ""
	case "langle", "lfloor", "lceil":
		return atom{s: map[string]string{"langle": "⟨", "lfloor": "⌊", "lceil": "⌈"}[name], kind: opening}, true
	case "rangle", "rfloor", "rceil":
		return atom{s: map[string]string{"rangle": "⟩", "rfloor": "⌋", "rceil": "⌉"}[name], kind: closing}, true
	case "text", "mathrm", "operatorname":
		s, ok := p.word()
		kind := ordinary
		if name == "operatorname" {
			kind = function
		}
		return atom{s: s, kind: kind}, ok
	case "mathbb":
		s, ok := p.word()
		sym, known := map[string]string{"R": "ℝ", "N": "ℕ", "Z": "ℤ", "Q": "ℚ", "C": "ℂ", "P": "ℙ"}[s]
		return atom{s: sym}, ok && known
	case "frac", "dfrac", "tfrac":
		num, ok1 := p.arg()
		den, ok2 := p.arg()
		if !ok1 || !ok2 {
			return atom{}, false
		}
		n, d := groupTerm(num, true), groupTerm(den, false)
		if n == "" || d == "" {
			return atom{}, false
		}
		s := n + "/" + d
		return atom{s: s, wrapped: "(" + s + ")"}, true
	case "sqrt":
		return p.root()
	}
	return atom{}, false
}

// word reads {text} with nothing but plain characters in it.
func (p *mathParser) word() (string, bool) {
	if p.pos >= len(p.s) || p.s[p.pos] != '{' {
		return "", false
	}
	n := strings.IndexByte(p.s[p.pos:], '}')
	if n < 2 {
		return "", false
	}
	s := p.s[p.pos+1 : p.pos+n]
	p.pos += n + 1
	return s, !strings.ContainsAny(s, "\\{$")
}

func (p *mathParser) root() (atom, bool) {
	sign, small := "√", ""
	p.skipSpace()
	if p.pos < len(p.s) && p.s[p.pos] == '[' {
		n := strings.IndexByte(p.s[p.pos:], ']')
		if n < 0 {
			return atom{}, false
		}
		switch index := strings.TrimSpace(p.s[p.pos+1 : p.pos+n]); index {
		case "2":
		case "3":
			sign = "∛"
		case "4":
			sign = "∜"
		default:
			small = script(index, false)
			if !p.tall || index == "" || strings.HasSuffix(small, ")") {
				return atom{}, false
			}
		}
		p.pos += n + 1
	}
	arg, ok := p.arg()
	s := strings.TrimSpace(joinAtoms(arg))
	if !ok || s == "" {
		return atom{}, false
	}
	if hasBox(s) || small != "" { // next to 2, a small 5 would read as a power
		return p.put(radical(small, sign, p.draw(s))), true
	}
	long := sign + "(" + s + ")"
	if len(arg) == 1 && arg[0].kind == ordinary && isSimple(s) {
		return atom{s: sign + s, wrapped: long, after: true}, true
	}
	return atom{s: long}, true
}

// isSimple reports whether s is one letter or one number.
func isSimple(s string) bool {
	if utf8.RuneCountInString(s) == 1 {
		return true
	}
	return strings.Trim(s, "0123456789.") == ""
}

// groupTerm writes one side of a fraction, in parentheses unless it is clear
// without them. A product is clear above the line but not below it.
func groupTerm(in []atom, above bool) string {
	s := strings.TrimSpace(joinAtoms(in))
	if s == "" || len(in) == 1 && in[0].kind == ordinary && in[0].wrapped == "" && !strings.ContainsAny(s, " /") {
		return s
	}
	simple := above
	for _, a := range in {
		simple = simple && a.kind == ordinary && a.wrapped == "" && !strings.ContainsAny(a.s, " /")
	}
	if simple {
		return s
	}
	return "(" + s + ")"
}

func joinAtoms(in []atom) string {
	var b strings.Builder
	operand := func(i int) bool {
		if i < 0 || i >= len(in) {
			return false
		}
		k := in[i].kind
		return k == ordinary || k == function || k == spacing
	}
	for i, a := range in {
		s := a.s
		next := operand(i+1) || i+1 < len(in) && in[i+1].kind == opening
		prev := operand(i-1) || i > 0 && in[i-1].kind == closing
		divided := i > 0 && (in[i-1].s == "/" || in[i-1].s == "÷") // c/(a/b)
		if a.wrapped != "" && (next || (prev || divided) && !a.after) {
			s = a.wrapped
		}
		gap := func() {
			if n := b.Len(); n > 0 && b.String()[n-1] != ' ' {
				b.WriteByte(' ')
			}
		}
		switch a.kind {
		case operator:
			// A sign with nothing before it, as in -x, stays attached.
			if !prev && strings.Contains("+-±∓", s) {
				b.WriteString(s)
				continue
			}
			gap()
			b.WriteString(s)
			b.WriteByte(' ')
		case comma:
			b.WriteString(s)
			b.WriteByte(' ')
		case function:
			if prev {
				gap()
			}
			b.WriteString(s)
			if operand(i + 1) {
				b.WriteByte(' ')
			}
		default:
			b.WriteString(s)
		}
	}
	return b.String()
}

const (
	superFrom = "0123456789+-=()abcdefghijklmnoprstuvwxyzABDEGHIJKLMNOPRTUVWβγδθφχ"
	superTo   = "⁰¹²³⁴⁵⁶⁷⁸⁹⁺⁻⁼⁽⁾ᵃᵇᶜᵈᵉᶠᵍʰⁱʲᵏˡᵐⁿᵒᵖʳˢᵗᵘᵛʷˣʸᶻᴬᴮᴰᴱᴳᴴᴵᴶᴷᴸᴹᴺᴼᴾᴿᵀᵁⱽᵂᵝᵞᵟᶿᵠᵡ"
	subFrom   = "0123456789+-=()aehijklmnoprstuvxβγρφχ"
	subTo     = "₀₁₂₃₄₅₆₇₈₉₊₋₌₍₎ₐₑₕᵢⱼₖₗₘₙₒₚᵣₛₜᵤᵥₓᵦᵧᵨᵩᵪ"
)

var superscripts, subscripts = runeMap(superFrom, superTo), runeMap(subFrom, subTo)

func runeMap(from, to string) map[rune]rune {
	m, t := map[rune]rune{}, []rune(to)
	for i, r := range []rune(from) {
		m[r] = t[i]
	}
	return m
}

// script raises or lowers s, falling back to ^(s) or _(s) when Unicode lacks
// one of its characters.
func script(s string, sub bool) string {
	m, mark := superscripts, "^("
	if sub {
		m, mark = subscripts, "_("
	}
	var b strings.Builder
	for _, r := range s {
		c, ok := m[r]
		if !ok {
			return mark + s + ")"
		}
		b.WriteRune(c)
	}
	return b.String()
}

const mathFunctions = " sin cos tan cot sec csc arcsin arccos arctan sinh cosh tanh " +
	"log ln lg exp lim max min sup inf det dim ker deg gcd arg Pr "

// mathLimits have their scripts above and below in a block.
const mathLimits = " lim max min sup inf "

var mathAccents = map[string]string{
	"hat": "\u0302", "bar": "\u0304", "vec": "\u20d7", "dot": "\u0307", "ddot": "\u0308", "tilde": "\u0303",
}

var mathBig = map[string]string{
	"sum": "∑", "prod": "∏", "int": "∫", "iint": "∬", "iiint": "∭", "oint": "∮",
	"bigcup": "⋃", "bigcap": "⋂",
}

var mathSymbols = map[string]string{
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ϵ", "varepsilon": "ε",
	"zeta": "ζ", "eta": "η", "theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ",
	"lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ", "pi": "π", "varpi": "ϖ", "rho": "ρ",
	"varrho": "ϱ", "sigma": "σ", "varsigma": "ς", "tau": "τ", "upsilon": "υ", "phi": "ϕ",
	"varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	"Gamma": "Γ", "Delta": "Δ", "Theta": "Θ", "Lambda": "Λ", "Xi": "Ξ", "Pi": "Π",
	"Sigma": "Σ", "Upsilon": "Υ", "Phi": "Φ", "Psi": "Ψ", "Omega": "Ω",
	"infty": "∞", "partial": "∂", "nabla": "∇", "forall": "∀", "exists": "∃", "nexists": "∄",
	"emptyset": "∅", "varnothing": "∅", "hbar": "ℏ", "ell": "ℓ", "Re": "ℜ", "Im": "ℑ",
	"aleph": "ℵ", "angle": "∠", "degree": "°", "prime": "′", "neg": "¬", "lnot": "¬",
	"ldots": "…", "dots": "…", "cdots": "⋯", "vdots": "⋮", "ddots": "⋱", "top": "⊤", "bot": "⊥", "triangle": "△",
}

var mathOperators = map[string]string{
	"le": "≤", "leq": "≤", "ge": "≥", "geq": "≥", "ne": "≠", "neq": "≠", "approx": "≈",
	"equiv": "≡", "sim": "∼", "simeq": "≃", "cong": "≅", "propto": "∝", "ll": "≪", "gg": "≫",
	"pm": "±", "mp": "∓", "times": "×", "div": "÷", "cdot": "·", "circ": "∘", "ast": "∗", "star": "⋆",
	"oplus": "⊕", "otimes": "⊗", "in": "∈", "notin": "∉", "ni": "∋",
	"subset": "⊂", "subseteq": "⊆", "supset": "⊃", "supseteq": "⊇", "cup": "∪", "cap": "∩",
	"setminus": "∖", "land": "∧", "wedge": "∧", "lor": "∨", "vee": "∨",
	"to": "→", "rightarrow": "→", "leftarrow": "←", "gets": "←", "leftrightarrow": "↔",
	"Rightarrow": "⇒", "implies": "⇒", "Leftarrow": "⇐", "Leftrightarrow": "⇔", "iff": "⇔",
	"mapsto": "↦", "mid": "∣", "parallel": "∥", "perp": "⊥",
}
