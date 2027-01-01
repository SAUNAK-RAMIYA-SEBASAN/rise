package preview

import (
	"strings"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// This file draws math blocks over several rows: fractions, roots, limits,
// matrices and the brackets around them. It uses the parser in math.go, with
// tall set. While formulas are strings there, a drawing is one character of a
// private range that stands for an entry of mathParser.boxes.

// box is a drawing. Every row is w cells wide. base is the row that lines up
// with the text around it.
type box struct {
	rows []string
	w    int
	base int
}

const (
	firstBox = '\U000F0000'
	maxBoxes = 2000
	maxBoxW  = 400
	maxBoxH  = 200
)

func isBox(r rune) bool { return r >= firstBox && r < firstBox+maxBoxes }

func hasBox(s string) bool { return strings.ContainsFunc(s, isBox) }

// mathRows draws a formula without its dollar signs.
func mathRows(src string) (box, bool) {
	if len(src) > 4096 || strings.ContainsFunc(src, func(r rune) bool {
		return isBox(r) || term.SafeRune(r) != r && !strings.ContainsRune("\t\r\n", r) || r == '\ufffd'
	}) {
		return box{}, false
	}
	// What these ask for happens anyway.
	src = strings.NewReplacer(`\\`, `\\`, "\t", " ", "\r", " ", "\n", " ", `\limits`, " ", `\displaystyle`, " ").Replace(src)
	p := &mathParser{s: src, tall: true}
	b, ok := p.grid("")
	return b, ok && !p.tooLarge(b)
}

func (p *mathParser) tooLarge(b box) bool { return b.w > maxBoxW || len(b.rows) > maxBoxH }

// put makes an atom that stands for b.
func (p *mathParser) put(b box) atom {
	if len(p.boxes) >= maxBoxes || p.tooLarge(b) {
		p.pos = len(p.s) + 1 // see grid
		return atom{s: "?"}
	}
	p.boxes = append(p.boxes, b)
	return atom{s: string(rune(firstBox + len(p.boxes) - 1)), group: true}
}

func textWidth(s string) int {
	w := 0
	for _, c := range term.Clusters(s, 0) {
		w += c.Width
	}
	return w
}

func textBox(s string) box { return box{rows: []string{s}, w: textWidth(s)} }

// draw replaces the characters that stand for drawings.
func (p *mathParser) draw(s string) box {
	var parts []box
	for s != "" {
		i := strings.IndexFunc(s, isBox)
		if i < 0 {
			parts = append(parts, textBox(s))
			break
		}
		if i > 0 {
			parts = append(parts, textBox(s[:i]))
		}
		n := len(string(rune(firstBox)))
		r := []rune(s[i : i+n])[0]
		parts = append(parts, p.boxes[r-firstBox])
		s = s[i+n:]
	}
	return beside(parts...)
}

func pad(s string, n int) string { return s + strings.Repeat(" ", max(n, 0)) }

// beside puts boxes next to each other, on one baseline.
func beside(parts ...box) box {
	up, down := 0, 0
	for _, b := range parts {
		up, down = max(up, b.base), max(down, len(b.rows)-b.base-1)
	}
	out := box{rows: make([]string, up+1+down), base: up}
	for y := range out.rows {
		var sb strings.Builder
		for _, b := range parts {
			if i := y - up + b.base; i >= 0 && i < len(b.rows) {
				sb.WriteString(b.rows[i])
			} else {
				sb.WriteString(strings.Repeat(" ", b.w))
			}
		}
		out.rows[y] = sb.String()
	}
	for _, b := range parts {
		out.w += b.w
	}
	return out
}

// stack puts boxes below each other, centered. The baseline is that of the
// box with number at.
func stack(at int, parts ...box) box {
	var out box
	for _, b := range parts {
		out.w = max(out.w, b.w)
	}
	for i, b := range parts {
		if i == at {
			out.base = len(out.rows) + b.base
		}
		left := (out.w - b.w) / 2
		for _, r := range b.rows {
			out.rows = append(out.rows, pad(strings.Repeat(" ", left)+r, out.w-left-b.w))
		}
	}
	return out
}

func fraction(num, den box) box {
	bar := textBox(strings.Repeat("─", max(num.w, den.w)))
	gap := textBox(" ") // so that the bar cannot join a sign next to it
	return beside(gap, stack(1, num, bar, den), gap)
}

func radical(index, sign string, in box) box {
	lead := max(textWidth(index), textWidth(sign))
	out := box{w: lead + 2 + in.w, base: in.base + 1}
	for i := range len(in.rows) + 1 {
		front := ""
		switch i {
		case len(in.rows):
			front = sign
		case 0: // above the line that a factor in front of the root is on
			front = index
		}
		row := strings.Repeat(" ", lead-textWidth(front)) + front
		if i == 0 {
			row += "┌" + strings.Repeat("─", in.w+1)
		} else {
			row += "│ " + in.rows[i-1]
		}
		out.rows = append(out.rows, row)
	}
	return out
}

// tallFences has the top, middle and bottom of brackets that can grow, and the
// point of those that have one.
var tallFences = map[string][4]string{
	"(": {"⎛", "⎜", "⎝"}, ")": {"⎞", "⎟", "⎠"},
	"[": {"⎡", "⎢", "⎣"}, "]": {"⎤", "⎥", "⎦"},
	"{": {"⎧", "⎪", "⎩", "⎨"}, "}": {"⎫", "⎪", "⎭", "⎬"},
	"⌊": {"⎢", "⎢", "⎣"}, "⌋": {"⎥", "⎥", "⎦"},
	"⌈": {"⎡", "⎢", "⎢"}, "⌉": {"⎤", "⎥", "⎥"},
	"|": {"│", "│", "│"}, "‖": {"║", "║", "║"},
}

// fence puts brackets of the right height around b. Either may be empty.
func fence(left string, b box, right string) box {
	if len(b.rows) == 1 {
		return beside(textBox(left), b, textBox(right))
	}
	if len(b.rows) == 2 && (left == "{" || right == "}") {
		b = stack(0, b, textBox(""))
		b.base = 1
	}
	h := len(b.rows)
	side := func(s string) box {
		if s == "" {
			return box{rows: []string{""}}
		}
		f, ok := tallFences[s]
		if !ok {
			return textBox(s)
		}
		out := box{w: 1, base: b.base}
		point := min(max(b.base, 1), h-2)
		for y := range h {
			c := f[1]
			switch {
			case y == 0:
				c = f[0]
			case y == h-1:
				c = f[2]
			case y == point && f[3] != "":
				c = f[3]
			}
			out.rows = append(out.rows, c)
		}
		return out
	}
	return beside(side(left), b, side(right))
}

// tallScripts is scripts for a base that is a drawing or has limits.
func (p *mathParser) tallScripts(base *atom) bool {
	var up, down, upSmall, downSmall string
	for {
		p.skipSpace()
		if p.pos >= len(p.s) || p.s[p.pos] != '^' && p.s[p.pos] != '_' {
			break
		}
		sub := p.s[p.pos] == '_'
		if sub && down != "" || !sub && up != "" {
			return false
		}
		p.pos++
		plain, small, ok := p.script(sub)
		if !ok {
			return false
		}
		if sub {
			down, downSmall = plain, small
		} else {
			up, upSmall = plain, small
		}
	}
	kind, b := base.kind, p.draw(base.s)
	switch {
	case base.limits && base.s == "∫":
		w := max(textWidth(up), textWidth(down))
		row := func(sign, s string) string { return sign + pad(s, w-textWidth(s)) }
		b = box{rows: []string{row("⌠", up), row("│", ""), row("⌡", down)}, w: w + 1, base: 1}
	case base.limits:
		parts, at := []box{b}, 0
		if up != "" {
			parts, at = []box{textBox(up), b}, 1
		}
		if down != "" {
			parts = append(parts, textBox(down))
		}
		b = stack(at, parts...)
	default:
		if base.group {
			b = fence("(", b, ")")
		}
		w := max(textWidth(upSmall), textWidth(downSmall))
		side := box{w: w, base: b.base}
		for y := range b.rows {
			s := ""
			if y == 0 {
				s = upSmall
			}
			if y == len(b.rows)-1 {
				if y == 0 {
					s += downSmall
				} else {
					s = downSmall
				}
			}
			side.rows = append(side.rows, pad(s, w-textWidth(s)))
		}
		b = beside(b, side)
	}
	*base = p.put(b)
	base.kind = kind
	return true
}

// ending returns the command here that ends a cell or a \left, if there is one.
func (p *mathParser) ending() string {
	rest := p.s[p.pos:]
	if rest[0] == '&' {
		return "&"
	}
	if strings.HasPrefix(rest, `\\`) {
		return `\\`
	}
	for _, name := range []string{`\end`, `\right`} {
		if after, ok := strings.CutPrefix(rest, name); ok &&
			(after == "" || (after[0]|0x20) < 'a' || (after[0]|0x20) > 'z') {
			return name
		}
	}
	return ""
}

// tallCommand handles the commands that are drawn differently in a block.
func (p *mathParser) tallCommand(name string) (a atom, ok, known bool) {
	switch name {
	case "frac", "dfrac", "tfrac", "binom":
		num, ok1 := p.arg()
		den, ok2 := p.arg()
		n, d := strings.TrimSpace(joinAtoms(num)), strings.TrimSpace(joinAtoms(den))
		if !ok1 || !ok2 || n == "" || d == "" {
			return atom{}, false, true
		}
		if name == "binom" {
			a = p.put(fence("(", stack(1, p.draw(n), textBox(""), p.draw(d)), ")"))
			a.group = false
			return a, true, true
		}
		return p.put(fraction(p.draw(n), p.draw(d))), true, true
	case "left":
		l, ok := p.delimiter()
		if !ok {
			return atom{}, false, true
		}
		in, ok := p.list('R')
		if !ok || p.pos >= len(p.s) {
			return atom{}, false, true
		}
		p.pos += len(`\right`)
		r, ok := p.delimiter()
		if !ok {
			return atom{}, false, true
		}
		s := strings.TrimSpace(joinAtoms(in))
		if !hasBox(s) {
			return atom{s: l + s + r, group: r == ""}, true, true
		}
		a = p.put(fence(l, p.draw(s), r))
		a.group = r == "" // a right bracket shows what a script belongs to
		return a, true, true
	case "begin":
		env, ok := p.word()
		if !ok {
			return atom{}, false, true
		}
		b, ok := p.grid(env)
		a = p.put(b)
		_, right, _ := environment(env)
		a.group = right == ""
		return a, ok, true
	}
	return atom{}, false, false
}

// delimiter parses what follows \left or \right. A dot stands for nothing.
func (p *mathParser) delimiter() (string, bool) {
	p.skipSpace()
	if p.pos >= len(p.s) {
		return "", false
	}
	if p.s[p.pos] == '.' {
		p.pos++
		return "", true
	}
	a, ok := p.atom(true)
	if _, tall := tallFences[a.s]; !tall && a.s != "⟨" && a.s != "⟩" && a.s != "/" {
		return "", false
	}
	return a.s, ok
}

// environment returns the brackets of a matrix, and whether it has any.
func environment(name string) (left, right string, fenced bool) {
	switch name {
	case "pmatrix":
		return "(", ")", true
	case "bmatrix":
		return "[", "]", true
	case "Bmatrix":
		return "{", "}", true
	case "vmatrix":
		return "|", "|", true
	case "Vmatrix":
		return "‖", "‖", true
	case "cases":
		return "{", "", true
	}
	return "", "", false
}

// grid parses the rows and cells of an environment up to its \end. An empty
// name stands for the whole formula, which has rows but no cells.
func (p *mathParser) grid(name string) (box, bool) {
	const maxRows, maxCols = 60, 30
	align := "" // of each column, the last one repeating; "" means centered
	pairs := false
	switch name {
	case "", "gathered", "gather", "gather*", "equation", "equation*", "matrix", "pmatrix", "bmatrix", "Bmatrix", "vmatrix", "Vmatrix":
	case "cases":
		align = "l"
	case "aligned", "align", "align*", "split":
		pairs = true
	case "array":
		p.skipSpace()
		cols, ok := p.word()
		align = strings.ReplaceAll(cols, " ", "")
		if !ok || align == "" || strings.Trim(align, "lcr") != "" {
			return box{}, false
		}
	default:
		return box{}, false
	}
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxMathDepth {
		return box{}, false
	}

	var rows [][]box
	var cells []box
	blank := true
	for done := false; !done; {
		in, ok := p.list('C')
		if !ok || p.pos > len(p.s) { // past the end: put ran into a limit
			return box{}, false
		}
		if pairs && len(cells)%2 == 1 && len(in) > 0 {
			// This goes on after the cell before, so + and - are no signs.
			first := in[0].kind == operator
			s := strings.TrimSpace(joinAtoms(append([]atom{{}}, in...)))
			if first {
				s = " " + s
			}
			cells = append(cells, p.draw(s))
		} else {
			cells = append(cells, p.draw(strings.TrimSpace(joinAtoms(in))))
		}
		blank = blank && len(in) == 0
		end := ""
		if p.pos < len(p.s) {
			end = p.ending()
		}
		p.pos += len(end)
		switch end {
		case "&":
			if name == "" || strings.HasPrefix(name, "gather") || strings.HasPrefix(name, "equation") || len(cells) >= maxCols {
				return box{}, false
			}
			continue
		case `\\`:
			if !p.skipLength() {
				return box{}, false
			}
		case `\end`:
			if got, ok := p.word(); !ok || got != name {
				return box{}, false
			}
			done = true
		default:
			if name != "" {
				return box{}, false
			}
			done = true
		}
		if !done || !blank { // a last \\ starts no row
			rows = append(rows, cells)
		}
		cells, blank = nil, true
		if len(rows) > maxRows {
			return box{}, false
		}
	}
	if len(rows) == 0 {
		return box{}, false
	}
	b := lay(rows, align, pairs, name == "cases")
	left, right, fenced := environment(name)
	if name == "cases" {
		b = beside(textBox(" "), b)
	}
	if fenced {
		b = fence(left, b, right)
	}
	return b, true
}

// skipLength skips what may follow \\, as in \\*[2pt]. It fails if brackets
// hold anything but a length.
func (p *mathParser) skipLength() bool {
	if p.pos < len(p.s) && p.s[p.pos] == '*' {
		p.pos++
	}
	if p.pos >= len(p.s) || p.s[p.pos] != '[' {
		return true
	}
	rest := p.s[p.pos+1:]
	n := strings.IndexByte(rest, ']')
	if n < 0 {
		return false
	}
	length := strings.TrimSpace(rest[:n])
	unit := strings.TrimLeft(length, "+-0123456789. ")
	switch unit {
	case "pt", "em", "ex", "mm", "cm", "in", "pc", "bp", "mu", "sp", "dd", "cc":
		p.pos += n + 2
		return unit != length
	}
	return false
}

// lay puts cells into columns.
func lay(rows [][]box, align string, pairs, loose bool) box {
	var widths []int
	tall := false
	for _, r := range rows {
		for i, c := range r {
			if i == len(widths) {
				widths = append(widths, 0)
			}
			widths[i] = max(widths[i], c.w)
			tall = tall || len(c.rows) > 1
		}
	}
	var out box
	for y, r := range rows {
		var parts []box
		for i, w := range widths {
			c := box{rows: []string{""}}
			if i < len(r) {
				c = r[i]
			}
			at := byte('c')
			if pairs {
				at = "rl"[i%2]
			} else if align != "" {
				at = align[min(i, len(align)-1)]
			}
			left := 0
			switch at {
			case 'r':
				left = w - c.w
			case 'c':
				left = (w - c.w) / 2
			}
			if i > 0 && !(pairs && i%2 == 1) {
				left += 2
				w += 2
			}
			parts = append(parts, textBox(strings.Repeat(" ", left)), c, textBox(strings.Repeat(" ", w-left-c.w)))
		}
		line := beside(parts...)
		if y > 0 && (tall || loose) {
			out.rows = append(out.rows, strings.Repeat(" ", line.w))
		}
		if y == 0 {
			out.base = line.base
		}
		out.w = line.w
		out.rows = append(out.rows, line.rows...)
	}
	if len(rows) > 1 {
		out.base = (len(out.rows) - 1) / 2
	}
	return out
}
