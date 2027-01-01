package editor

import (
	"slices"
	"sort"
	"strings"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

const (
	maxDepth  = 16       // quotes and lists inside each other; deeper ones are text
	maxLook   = 64 << 10 // bytes of a line that decide what kind of line it is
	markEvery = 256      // lines between two remembered states
	maxGap    = 8 << 10  // lines between two of them after edits

	bom = "\ufeff" // the byte order mark
)

// lineKind says what a line of Markdown is, apart from its quote and list
// markers.
type lineKind uint8

const (
	lineText lineKind = iota
	lineBlank
	lineHeading
	lineCode // indented or fenced, fences included
	lineMath
	lineHTML // a comment, or an element that holds raw text
	lineRule
	lineFront
)

// blockKind is a block that goes on until it is closed.
type blockKind uint8

const (
	noBlock blockKind = iota
	fenceBlock
	mathBlock
	commentBlock
	rawBlock // <pre>, <script>, <style> or <textarea>
)

// state is everything about the lines above that decides what a line is. Equal
// states always lead to the same result, so unused fields must be zero.
type state struct {
	kind  blockKind
	char  byte  // of the fence
	para  bool  // the line above is a paragraph that this one can continue
	empty bool  // the line above is a list marker only; a blank line ends the item
	depth uint8 // boxes in use
	size  int32 // length of the fence
	// boxes are the quotes and list items around the line, outermost first: 0
	// for a quote, or the columns a line must be indented to be in the item.
	boxes [maxDepth]uint8
}

func (s *state) truncate(depth int) {
	clear(s.boxes[depth:])
	s.depth = uint8(depth)
}

func (s *state) push(box int) {
	s.boxes[s.depth] = uint8(box)
	s.depth++
}

// marker is a quote or list marker at the start of a line, with the spaces
// after it. A task box is part of its list marker.
type marker struct {
	start, end int
	quote      bool
	opens      bool // a quote that starts on this line
	box        int  // where the task box starts, or 0
}

// columns reads the start of a line. col can be inside a tab that is only
// partly used up; i then still points at that tab.
type columns struct {
	s      string
	i, col int
}

// indent returns the columns of white space ahead and the offset after it.
func (c *columns) indent() (cols, at int) {
	col := c.col
	for at = c.i; at < len(c.s); at++ {
		if c.s[at] == ' ' {
			col++
		} else if c.s[at] == '\t' {
			col += term.TabStop - col%term.TabStop
		} else {
			break
		}
	}
	return col - c.col, at
}

// skip moves over n columns of white space, or fewer if there are not as many.
func (c *columns) skip(n int) {
	for n > 0 && c.i < len(c.s) {
		w := 1
		if c.s[c.i] == '\t' {
			w = term.TabStop - c.col%term.TabStop
		} else if c.s[c.i] != ' ' {
			return
		}
		if w > n {
			c.col += n
			return
		}
		c.i++
		c.col += w
		n -= w
	}
}

func (c *columns) quote(cols, at int) {
	c.i, c.col = at+1, c.col+cols+1
	c.skip(1)
}

// next reads one line, without its ending. It returns the state for the line
// below, what this line is, and where the text after the markers starts. The
// markers are added to marks unless it is nil. It follows the block rules of
// CommonMark, except that a "$$" block is not checked for a closing line, and
// that of the HTML blocks only comments and raw text elements are known.
func (s state) next(text string, marks *[]marker) (state, lineKind, int) {
	c := columns{s: text}
	if s == (state{}) && strings.HasPrefix(text, bom) {
		c.i = len(bom)
	}
	add := func(m marker) {
		if marks != nil {
			*marks = append(*marks, m)
		}
	}
	matched := 0
	for ; matched < int(s.depth); matched++ {
		cols, at := c.indent()
		if box := int(s.boxes[matched]); box == 0 {
			if cols > 3 || at == len(text) || text[at] != '>' {
				break
			}
			c.quote(cols, at)
			add(marker{start: at, end: c.i, quote: true})
		} else if at < len(text) { // a blank line stays inside the item
			if cols < box {
				break
			}
			c.skip(box)
		}
	}
	inside := matched == int(s.depth)

	if s.kind != noBlock {
		if inside {
			return s.inBlock(c)
		}
		s = state{depth: s.depth, boxes: s.boxes}
	}

	old := s
	para := s.para && inside
	s.para, s.empty = false, false
	s.truncate(matched)
	lazy := old.para && !inside // text can still continue the paragraph
	for {
		cols, at := c.indent()
		if at == len(text) {
			if old.empty && inside && s.depth == old.depth && !s.empty {
				s.truncate(matched - 1)
			}
			return s, lineBlank, at
		}
		if cols > 3 {
			if para || lazy {
				break
			}
			return s, lineCode, c.i
		}
		rest := text[at:]
		room := int(s.depth) < maxDepth
		if rest[0] == '>' && room {
			c.quote(cols, at)
			add(marker{start: at, end: c.i, quote: true, opens: true})
			s.push(0)
			para, lazy = false, false
			continue
		}
		if para && isUnderline(rest) {
			return s, lineHeading, at
		}
		if isRule(rest) {
			return s, lineRule, at
		}
		if n := listMarker(rest); n > 0 && room && !(para && !interrupts(rest, n)) {
			c.i, c.col = at+n, c.col+cols+n
			box := cols + n + 1
			gap, after := c.indent()
			if after == len(text) {
				c.i = after
				s.empty = true
			} else if gap > 4 {
				c.skip(1)
			} else {
				c.skip(gap)
				box += gap - 1
			}
			m := marker{start: at, end: c.i}
			if isTaskBox(text[c.i:]) {
				m.box = c.i
				m.end = min(c.i+4, len(text))
			}
			add(m)
			s.push(box)
			para, lazy = false, false
			continue
		}
		if n := noteLabel(rest); n > 0 && room {
			c.i, c.col = at+n, c.col+cols+n
			s.push(4)
			para, lazy = false, false
			continue
		}
		if kind, ok := s.open(rest); ok {
			return s, kind, at
		}
		break
	}
	if lazy {
		s = old
	}
	s.para = true
	return s, lineText, c.i
}

// special holds the bytes that a line other than plain text can start with. The
// last one starts a byte order mark.
var special = func() (set [256]bool) {
	for _, c := range []byte(" \t>#`~$<-*_+=[0123456789\xef") {
		set[c] = true
	}
	return set
}()

// step moves s over one line. It does the same as next, but the most common
// lines are done without copying the state.
func (s *state) step(text string) {
	switch {
	case s.kind == noBlock && s.depth == 0 && text == "":
		s.para, s.empty = false, false
	case text == "" || special[text[0]]:
		*s, _, _ = s.next(text, nil)
	case s.kind == noBlock && (s.depth == 0 || s.para):
		s.para, s.empty = true, false // also continues a paragraph in a list
	case s.kind == noBlock:
		*s = state{para: true} // outside of the lists above
	case s.kind != fenceBlock || s.depth > 0:
		*s, _, _ = s.next(text, nil)
	}
}

// inBlock handles a line of the open block; c is after the markers.
func (s state) inBlock(c columns) (state, lineKind, int) {
	cols, at := c.indent()
	rest := strings.TrimRight(c.s[at:], " \t")
	kind, done := lineCode, false
	switch s.kind {
	case fenceBlock:
		done = cols < 4 && len(rest) >= int(s.size) && strings.Trim(rest, string(rune(s.char))) == ""
	case mathBlock:
		if kind = lineMath; rest == "" {
			kind = lineBlank
		}
		done = rest == "" || strings.HasSuffix(rest, "$$")
	case commentBlock:
		kind, done = lineHTML, strings.Contains(rest, "-->")
	case rawBlock:
		kind, done = lineHTML, closesRaw(rest)
	}
	if done {
		s = state{depth: s.depth, boxes: s.boxes}
	}
	return s, kind, c.i
}

// open handles the lines that start a block other than a quote, list or
// paragraph.
func (s *state) open(rest string) (lineKind, bool) {
	switch rest[0] {
	case '#':
		n := run(rest)
		return lineHeading, n < 7 && (n == len(rest) || isBlankByte(rest[n]))
	case '`', '~':
		n := run(rest)
		if n < 3 || rest[0] == '`' && strings.IndexByte(rest[n:], '`') >= 0 {
			return 0, false
		}
		s.kind, s.char, s.size = fenceBlock, rest[0], int32(n)
		return lineCode, true
	case '$':
		if !strings.HasPrefix(rest, "$$") {
			return 0, false
		}
		body := strings.TrimSpace(rest[2:])
		if i := strings.Index(body, "$$"); i < 0 {
			s.kind = mathBlock
		} else if i == 0 || i < len(body)-2 {
			return 0, false
		}
		return lineMath, true
	case '<':
		if strings.HasPrefix(rest, "<!--") {
			if !strings.Contains(rest, "-->") {
				s.kind = commentBlock
			}
			return lineHTML, true
		}
		for _, tag := range rawTags {
			if n := 1 + len(tag); len(rest) >= n && strings.EqualFold(rest[1:n], tag) &&
				(len(rest) == n || rest[n] == '>' || isBlankByte(rest[n])) {
				if !closesRaw(rest) {
					s.kind = rawBlock
				}
				return lineHTML, true
			}
		}
	}
	return 0, false
}

var rawTags = []string{"pre", "script", "style", "textarea"}

func closesRaw(s string) bool {
	for {
		i := strings.Index(s, "</")
		if i < 0 {
			return false
		}
		s = s[i+2:]
		for _, tag := range rawTags {
			if n := len(tag); len(s) > n && s[n] == '>' && strings.EqualFold(s[:n], tag) {
				return true
			}
		}
	}
}

func isBlankByte(c byte) bool { return c == ' ' || c == '\t' }

// run returns how often the first byte of s is repeated at its start.
func run(s string) int {
	n := 1
	for n < len(s) && s[n] == s[0] {
		n++
	}
	return n
}

// isUnderline reports whether s turns the paragraph above into a heading.
func isUnderline(s string) bool {
	return (s[0] == '=' || s[0] == '-') && strings.TrimRight(s[run(s):], " \t") == ""
}

func isRule(s string) bool {
	if s[0] != '*' && s[0] != '-' && s[0] != '_' {
		return false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == s[0] {
			n++
		} else if !isBlankByte(s[i]) {
			return false
		}
	}
	return n >= 3
}

// listMarker returns the length of the "-" or "12." that s starts with, or 0.
func listMarker(s string) int {
	n := 0
	if s[0] == '-' || s[0] == '*' || s[0] == '+' {
		n = 1
	} else {
		for n < len(s) && n < 9 && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		if n == 0 || n == len(s) || s[n] != '.' && s[n] != ')' {
			return 0
		}
		n++
	}
	if n < len(s) && !isBlankByte(s[n]) {
		return 0
	}
	return n
}

// interrupts reports whether a list may start right below a paragraph: it needs
// text, and a number must be 1.
func interrupts(s string, n int) bool {
	return strings.Trim(s[n:], " \t") != "" && (n == 1 || strings.TrimLeft(s[:n-1], "0") == "1")
}

func isTaskBox(s string) bool {
	return len(s) >= 3 && s[0] == '[' && (s[1] == ' ' || s[1] == 'x' || s[1] == 'X') && s[2] == ']' &&
		(len(s) == 3 || isBlankByte(s[3]))
}

// noteLabel returns the length of the "[^x]:" that s starts with, or 0.
func noteLabel(s string) int {
	if !strings.HasPrefix(s, "[^") {
		return 0
	}
	i := strings.IndexAny(s[2:min(len(s), 1000)], "[]") + 2
	if i < 3 || s[i] != ']' || i+1 == len(s) || s[i+1] != ':' {
		return 0
	}
	return i + 2
}

// mark is the state at the start of one line.
type mark struct {
	line  int
	state state
	stale bool // something between the mark before and this one was edited
}

// blockCache knows the state at the start of every line without reading the
// whole text again after an edit. It remembers it for one line in markEvery, up
// to the last line asked about. An edit makes only the next mark stale. If its
// state turns out to be the same as before, all later ones are right too.
type blockCache struct {
	known bool
	opens bool // the first line can start frontmatter
	front int  // line that closes the frontmatter, or -1
	marks []mark
	clean int // no mark before this one is stale
}

// at returns the state at the start of a line. In frontmatter it means nothing.
func (c *blockCache) at(b *buffer, line int) (s state, front bool) {
	if !c.known {
		c.opens, c.front = frontmatter(b)
		c.marks, c.clean, c.known = append(c.marks[:0], mark{line: c.front + 1}), 1, true
	}
	if line <= c.front {
		return state{}, true
	}
	for ; c.clean < len(c.marks) && c.marks[c.clean].line <= line; c.clean++ {
		m, before := &c.marks[c.clean], c.marks[c.clean-1]
		if !m.stale {
			continue
		}
		m.stale = false
		if s := advance(b, before.state, before.line, m.line); s != m.state {
			m.state = s
			if c.clean+1 < len(c.marks) {
				c.marks[c.clean+1].stale = true
			}
		}
	}
	last := c.marks[sort.Search(len(c.marks), func(i int) bool { return c.marks[i].line > line })-1]
	if last.line < c.marks[len(c.marks)-1].line {
		return advance(b, last.state, last.line, line), false
	}
	s = last.state
	at := last.line
	b.eachLine(at, func(text string) bool {
		if at-c.marks[len(c.marks)-1].line == markEvery {
			c.marks = append(c.marks, mark{line: at, state: s})
		}
		if at == line {
			return false
		}
		s.step(text)
		at++
		return true
	})
	c.clean = len(c.marks)
	return s, false
}

// advance returns the state at line to, given the state at line from.
func advance(b *buffer, s state, from, to int) state {
	if from >= to {
		return s
	}
	b.eachLine(from, func(text string) bool {
		s.step(text)
		from++
		return from < to
	})
	return s
}

// edit records that lines line to line+gone became lines line to line+added.
func (c *blockCache) edit(b *buffer, line, gone, added int) {
	if !c.known {
		return
	}
	want, front := c.front, c.front
	switch {
	case line <= c.front:
		want += added - gone
		if _, front = frontmatter(b); line+gone > c.front {
			c.known = false
		}
	case line == 0:
		c.opens, front = frontmatter(b)
	case c.front < 0 && c.opens:
		at := line
		b.eachLine(line, func(text string) bool {
			if closesFront(text) {
				front = at
			}
			at++
			return front < 0 && at <= line+added
		})
	}
	if front != want {
		c.known = false
	}
	if !c.known {
		return
	}
	c.front = front

	after := func(line int) int {
		return sort.Search(len(c.marks), func(i int) bool { return c.marks[i].line > line })
	}
	i := after(line)
	c.marks = slices.Delete(c.marks, i, after(line+gone))
	if gone != added {
		for k := range c.marks[i:] {
			c.marks[i+k].line += added - gone
		}
	}
	if i == 0 || i == len(c.marks) { // inside frontmatter, or after all marks
		c.clean = min(c.clean, len(c.marks))
		return
	}
	if c.marks[i].line-c.marks[i-1].line > maxGap {
		c.marks = c.marks[:i]
	} else {
		c.marks[i].stale = true
	}
	c.clean = min(c.clean, i)
}

// frontmatter reports whether the first line can open frontmatter, and which
// line closes it, or -1.
func frontmatter(b *buffer) (opens bool, end int) {
	end = -1
	line := 0
	b.eachLine(0, func(text string) bool {
		if line == 0 {
			opens = strings.TrimRight(strings.TrimPrefix(text, bom), " \t\r") == "---"
			line++
			return opens
		}
		if closesFront(text) {
			end = line
		}
		line++
		return end < 0
	})
	return opens, end
}

func closesFront(text string) bool {
	if len(text) < 3 || text[0] != '-' && text[0] != '.' {
		return false
	}
	text = strings.TrimRight(text, " \t\r")
	return text == "---" || text == "..."
}

// eachLine calls f with each line from the given one on, without its ending and
// cut off at maxLook bytes, until f returns false.
func (b *buffer) eachLine(line int, f func(text string) bool) {
	start := b.lineStart(line)
	i, from := b.find(start)
	at := start - from // in chunk i
	for {
		text := b.chunks[i].text[at:]
		n := strings.IndexByte(text, '\n')
		if n >= 0 {
			text, at = text[:n], at+n+1
		} else {
			// The line goes on in other chunks.
			var sb strings.Builder
			sb.WriteString(text)
			for n < 0 && i+1 < len(b.chunks) {
				i++
				text = b.chunks[i].text
				if n = strings.IndexByte(text, '\n'); n >= 0 {
					text, at = text[:n], n+1
				}
				if sb.Len() < maxLook {
					sb.WriteString(text)
				}
			}
			text = sb.String()
		}
		if n >= 0 {
			text = strings.TrimSuffix(text, "\r")
		}
		if !f(text[:min(len(text), maxLook)]) || n < 0 {
			return
		}
	}
}
