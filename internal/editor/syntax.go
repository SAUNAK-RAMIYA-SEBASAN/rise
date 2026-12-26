package editor

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
)

const (
	maxInline   = 16 << 10 // longer lines get no marking inside the text
	maxFailed   = 64 << 10 // bytes one line may cost in searches that find nothing
	maxMathSpan = 1000     // bytes between two dollar signs
)

// ink says how a byte of text looks. The bits can be combined.
type ink uint16

const (
	inkStrong ink = 1 << iota
	inkEmphasis
	inkStrike
	inkMark
	inkHeading
	inkCode
	inkMath
	inkLink
	inkQuote
	inkMarker
	inkComment
	inkMuted
	// The last two hide all others.
	inkMatch
	inkSelected
)

// brush holds the escape codes around text of one look. Making them once is
// much faster than a call to Render for each piece of text.
type brush struct{ open, close string }

func (e *Editor) brush(k ink) brush {
	if k >= inkSelected {
		k = inkSelected
	} else if k >= inkMatch {
		k = inkMatch
	}
	if b, ok := e.brushes[k]; ok {
		return b
	}
	t := &e.theme
	style := lipgloss.NewStyle()
	if k == 0 {
		style = t.Text
	}
	// Where two styles set the same color, the first one wins.
	for _, s := range []struct {
		bit   ink
		style lipgloss.Style
	}{
		{inkSelected, t.Selection}, {inkMatch, t.Match},
		{inkCode, t.Code}, {inkMath, t.Math}, {inkLink, t.Link},
		{inkStrong, t.Strong}, {inkEmphasis, t.Emphasis}, {inkStrike, t.Strike}, {inkMark, t.Mark},
		{inkQuote, t.Quote}, {inkMarker, t.Accent}, {inkComment, t.Comment}, {inkMuted, t.Muted},
		{inkHeading, t.Heading},
	} {
		if k&s.bit != 0 {
			style = style.Inherit(s.style)
		}
	}
	var b brush
	b.open, b.close, _ = strings.Cut(style.Render("x"), "x")
	e.brushes[k] = b
	return b
}

// painter works out the ink of one line at a time and reuses its memory.
type painter struct {
	base   ink   // of bytes that inks does not cover
	inks   []ink // by byte offset in the line
	marks  []marker
	delims []delim
	open   []int // "[" without a "]" so far
	edges  [4][]int32
	failed int // bytes read by searches that found nothing
}

// at returns the ink of the byte at an offset of the line.
func (p *painter) at(off int) ink {
	if off < len(p.inks) {
		return p.inks[off]
	}
	return p.base
}

// reset prepares for a line without any ink.
func (p *painter) reset() { p.inks, p.marks, p.base = p.inks[:0], p.marks[:0], 0 }

// line prepares the ink of a line and returns the state of the next one.
func (p *painter) line(text string, s state, front bool) state {
	p.reset()
	if front {
		p.base = inkMuted
		return state{}
	}
	s, kind, body := s.next(text, &p.marks)
	switch kind {
	case lineHeading:
		p.base = inkHeading
	case lineCode:
		p.base = inkCode
	case lineMath:
		p.base = inkMath
	case lineHTML:
		p.base = inkComment
	case lineRule:
		p.base = inkMuted
	}
	covered := body
	inline := (kind == lineText || kind == lineHeading) && len(text) <= maxInline
	if inline {
		covered = len(text)
	}
	for range covered {
		p.inks = append(p.inks, p.base)
	}
	for _, m := range p.marks {
		k := inkMarker
		if m.quote {
			k = inkQuote
		}
		for i := m.start; i < min(m.end, covered); i++ {
			p.inks[i] = k
		}
	}
	if inline {
		if n := len(p.marks); n > 0 {
			body = max(body, p.marks[n-1].end) // after a task box
		}
		p.inline(text[body:], p.inks[body:])
	}
	return s
}

// delim is a run of characters such as "**" that can start or end emphasis.
type delim struct {
	char              byte
	start, end        int
	size              int // before any of it was used
	canOpen, canClose bool
}

const punctuation = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~"

// inline marks the text of a line. It looks at this line only, so emphasis that
// goes on in the next one is not seen.
func (p *painter) inline(s string, out []ink) {
	p.delims, p.open, p.failed = p.delims[:0], p.open[:0], 0
	fill := func(from, to int, k ink) {
		for i := from; i < to; i++ {
			out[i] |= k
		}
	}
	for i := 0; i < len(s); {
		switch c := s[i]; c {
		case '\\':
			i++
			if i < len(s) && strings.IndexByte(punctuation, s[i]) >= 0 {
				i++
			}
		case '`':
			n := run(s[i:])
			end := p.codeEnd(s, i+n, n)
			if end > 0 {
				fill(i, end, inkCode)
				i = end
			} else {
				i += n
			}
		case '$':
			if end := p.mathEnd(s, i); end > 0 {
				fill(i, end, inkMath)
				i = end
			} else {
				i += run(s[i:])
			}
		case '[':
			p.open = append(p.open, i)
			i++
		case ']':
			i++
			if len(p.open) == 0 {
				break
			}
			from := p.open[len(p.open)-1]
			p.open = p.open[:len(p.open)-1]
			end := p.linkEnd(s, from, i)
			if end == 0 {
				break
			}
			if from > 0 && s[from-1] == '!' {
				from--
			} else {
				p.open = p.open[:0] // a link cannot hold another one
			}
			fill(from, end, inkLink)
			i = end
		case '<':
			end := i + 1
			for end < len(s) && s[end] != '<' && s[end] != '>' {
				end++
			}
			if end == len(s) || s[end] != '>' || !startsTag(s[i+1:]) {
				i++
				break
			}
			if isAutolink(s[i+1 : end]) {
				fill(i, end+1, inkLink)
			}
			i = end + 1
		case 'h', 'H', 'w', 'W':
			end := bareLink(s, i)
			if end > i {
				fill(i, end, inkLink)
			}
			i = max(end, i+1)
		case '*', '_', '~', '=':
			n := run(s[i:])
			if n == 2 || c == '*' || c == '_' {
				p.delim(s, i, n)
			}
			i += n
		default:
			i++
		}
	}
	p.emphasis(out)
}

// codeEnd returns the offset after the next run of exactly n backticks, or 0.
func (p *painter) codeEnd(s string, from, n int) int {
	if p.failed > maxFailed {
		return 0
	}
	for i := from; i < len(s); {
		k := strings.IndexByte(s[i:], '`')
		if k < 0 {
			break
		}
		i += k
		k = run(s[i:])
		i += k
		if k == n {
			return i
		}
	}
	p.failed += len(s) - from
	return 0
}

// mathEnd returns the offset after the formula that starts at i, or 0. It has
// the same rules as Preview, which keep "$5 and $10" from being one.
func (p *painter) mathEnd(s string, i int) int {
	before, _ := utf8.DecodeLastRuneInString(s[:i])
	if p.failed > maxFailed || i > 0 && (before == '$' || unicode.IsLetter(before) || unicode.IsDigit(before)) {
		return 0
	}
	n := 1
	if i+1 < len(s) && s[i+1] == '$' {
		n = 2
	}
	end := min(len(s), i+maxMathSpan)
	if end < i+2*n+1 || s[i+n] == '$' || n == 1 && isBlankByte(s[i+1]) {
		return 0
	}
	for at := i + n; at < end; at++ {
		switch {
		case s[at] == '\\':
			at++
		case s[at] != '$':
		case n == 2:
			if at+1 < end && s[at+1] == '$' {
				return at + 2
			}
			return 0
		case !isBlankByte(s[at-1]):
			after, _ := utf8.DecodeRuneInString(s[at+1:])
			if at+1 == len(s) || after != '$' && !unicode.IsLetter(after) && !unicode.IsDigit(after) {
				return at + 1
			}
		}
	}
	p.failed += end - i
	return 0
}

// linkEnd returns where the link ends whose text is in the brackets from one
// offset to the other, or 0 if it is not a link.
func (p *painter) linkEnd(s string, from, to int) int {
	switch {
	case s[from+1] == '^' && to-from > 3:
		return to // a footnote
	case to == len(s):
		return 0
	case s[to] == ':' && from == 0 && to > 2:
		return len(s) // a link definition
	case s[to] == '[':
		if n := strings.IndexAny(s[to+1:], "[]"); n >= 0 && s[to+1+n] == ']' {
			return to + n + 2
		}
	case s[to] == '(' && p.failed <= maxFailed:
		if end := targetEnd(s, to+1); end > 0 {
			return end
		}
		// How far it looked is not known, so count the most it can be.
		p.failed += len(s) - to
	}
	return 0
}

// targetEnd returns the offset after the ")" of a link target and its optional
// title, or 0.
func targetEnd(s string, i int) int {
	spaces := func() bool {
		from := i
		for i < len(s) && isBlankByte(s[i]) {
			i++
		}
		return i > from
	}
	spaces()
	if i < len(s) && s[i] == '<' {
		n := strings.IndexAny(s[i+1:], "<>")
		if n < 0 || s[i+1+n] != '>' {
			return 0
		}
		i += n + 2
	} else {
		for depth := 0; i < len(s) && !isBlankByte(s[i]); i++ {
			if s[i] == '\\' && i+1 < len(s) && !isBlankByte(s[i+1]) {
				i++
			} else if s[i] == '(' {
				depth++
			} else if s[i] == ')' {
				if depth--; depth < 0 {
					break
				}
			}
		}
	}
	if spaces() && i < len(s) && strings.IndexByte("\"'(", s[i]) >= 0 {
		end := s[i]
		if end == '(' {
			end = ')'
		}
		for i++; i < len(s) && s[i] != end; i++ {
			if s[i] == '\\' {
				i++
			}
		}
		i++
		spaces()
	}
	if i < len(s) && s[i] == ')' {
		return i + 1
	}
	return 0
}

// startsTag reports whether the text after a "<" can be a tag or an address.
func startsTag(s string) bool {
	return s[0] == '/' || s[0] == '!' || s[0]|0x20 >= 'a' && s[0]|0x20 <= 'z'
}

func isAutolink(s string) bool {
	if strings.ContainsAny(s, " \t") {
		return false
	}
	scheme, _, ok := strings.Cut(s, ":")
	return ok && len(scheme) >= 2 && !strings.ContainsAny(scheme, "/@\"'=") || strings.Index(s, "@") > 0
}

// bareLink returns the end of the web address that starts at i, or 0.
func bareLink(s string, i int) int {
	if i > 0 && strings.IndexByte(" \t*_~(", s[i-1]) < 0 {
		return 0
	}
	n := 0
	for _, start := range []string{"http://", "https://", "www."} {
		if len(s)-i > len(start) && strings.EqualFold(s[i:i+len(start)], start) {
			n = len(start)
		}
	}
	if n == 0 {
		return 0
	}
	end, parens := i+n, 0
	for ; end < len(s) && !isBlankByte(s[end]) && s[end] != '<'; end++ {
		if s[end] == '(' {
			parens++
		} else if s[end] == ')' {
			parens--
		}
	}
	// Punctuation at the end belongs to the sentence.
	for end > i+n {
		if s[end-1] == ')' && parens < 0 {
			parens++
		} else if strings.IndexByte("?!.,:;*_~'\"", s[end-1]) < 0 {
			return end
		}
		end--
	}
	return 0
}

// delim records the run of n equal characters at i if it can mark emphasis.
func (p *painter) delim(s string, i, n int) {
	kind := func(r rune, size int) (space, punct bool) {
		return size == 0 || unicode.IsSpace(r), unicode.IsPunct(r) || unicode.IsSymbol(r)
	}
	spaceL, punctL := kind(utf8.DecodeLastRuneInString(s[:i]))
	spaceR, punctR := kind(utf8.DecodeRuneInString(s[i+n:]))
	left := !spaceR && (!punctR || spaceL || punctL)
	right := !spaceL && (!punctL || spaceR || punctR)
	d := delim{char: s[i], start: i, end: i + n, size: n, canOpen: left, canClose: right}
	if s[i] == '_' {
		d.canOpen = left && (!right || punctL)
		d.canClose = right && (!left || punctR)
	}
	if d.canOpen || d.canClose {
		p.delims = append(p.delims, d)
	}
}

// emphasis pairs up the recorded runs by the rules of CommonMark.
func (p *painter) emphasis(out []ink) {
	if len(p.delims) < 2 {
		return
	}
	kinds := [4]ink{inkStrong, inkEmphasis, inkStrike, inkMark}
	for k := range p.edges {
		p.edges[k] = append(p.edges[k][:0], make([]int32, len(out)+1)...)
	}
	// Openers left of these places cannot match a closer of that sort, so no
	// closer looks at them again.
	var floor [4][3][2]int
	stack := p.delims[:0] // never overtakes the loop
	for _, d := range p.delims {
		size := &floor[strings.IndexByte("*_~=", d.char)][d.size%3][0]
		if d.canOpen {
			size = &floor[strings.IndexByte("*_~=", d.char)][d.size%3][1]
		}
		for d.canClose && d.end > d.start {
			k := len(stack) - 1
			for k >= *size && !pairs(stack[k], d) {
				k--
			}
			if k < *size {
				*size = len(stack)
				break
			}
			o := &stack[k]
			n, kind := 1, 1
			if o.end-o.start >= 2 && d.end-d.start >= 2 {
				n, kind = 2, 0
			}
			if d.char == '~' {
				kind = 2
			} else if d.char == '=' {
				kind = 3
			}
			o.end -= n
			p.edges[kind][o.end]++
			d.start += n
			p.edges[kind][d.start]--
			if o.end == o.start {
				k--
			}
			stack = stack[:k+1]
			for a := range floor {
				for b := range floor[a] {
					for c := range floor[a][b] {
						floor[a][b][c] = min(floor[a][b][c], len(stack))
					}
				}
			}
		}
		if d.canOpen && d.end > d.start {
			stack = append(stack, d)
		}
	}
	for k, edges := range p.edges {
		depth := int32(0)
		for i := range out {
			if depth += edges[i]; depth > 0 {
				out[i] |= kinds[k]
			}
		}
	}
}

func pairs(open, end delim) bool {
	if open.char != end.char {
		return false
	}
	// The "rule of three", which keeps "**a*" from being paired oddly.
	return !(open.canClose || end.canOpen) || (open.size+end.size)%3 != 0 || open.size%3 == 0
}

// lineText returns the part of a line that decides how it looks.
func (m *model) lineText(line int) (text string, start int) {
	start, end := m.buf.lineBounds(line)
	return m.buf.slice(start, min(end, start+maxLook)), start
}

// SetHighlight turns the highlighting of Markdown source on or off.
func (e *Editor) SetHighlight(on bool) { e.highlight = on }
