package editor

import (
	"slices"
	"sort"
	"unicode/utf8"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// row is one screen row of a wrapped line.
type row struct {
	off int // where it starts, in bytes from the start of the line
	col int // clusters of the line before it
}

// layout says how one line wraps at one width. A caret at a wrap point belongs
// to the start of the following row.
type layout struct {
	rows   []row
	prefix int // bytes of list and quote markers at the start of the line
	hang   int // indent of every row but the first, in cells
	total  int // clusters in the line
}

// indent returns the cell where row r starts.
func (l *layout) indent(r int) int {
	if r == 0 {
		return 0
	}
	return l.hang
}

// rowOf returns the row holding the byte offset rel.
func (l *layout) rowOf(rel int) int {
	return sort.Search(len(l.rows), func(i int) bool { return l.rows[i].off > rel }) - 1
}

// newLayout wraps the line whose content is b[start:end].
func newLayout(b *buffer, start, end, width int) *layout {
	l := &layout{rows: make([]row, 1, 1+(end-start)/width)}
	l.prefix, l.hang = hanging(b, start, end, width)
	l.fill(b, start, end, width, nil)
	return l
}

// fill adds rows after the last one until the line ends, or until stop, called
// with each new row, returns true.
func (l *layout) fill(b *buffer, start, end, width int, stop func(row) bool) {
	ahead := lookahead{b: b, end: end, size: 1024}
	for {
		i := len(l.rows) - 1
		pos := start + l.rows[i].off
		room := width - l.indent(i)
		n := asciiRow(ahead.at(pos, room+3), room, start+l.prefix-pos)
		next := pos + n
		if n == 0 {
			var cs []term.Cluster
			cs, next = l.row(b, start, end, width, i)
			n = len(cs)
		}
		l.total = l.rows[i].col + n
		if next >= end {
			return
		}
		r := row{next - start, l.total}
		if stop != nil && stop(r) {
			return
		}
		l.rows = append(l.rows, r)
	}
}

// lookahead reads forward through a line in growing pieces, because finding a
// place in the buffer for every row would be slow in a very long line.
type lookahead struct {
	b    *buffer
	end  int // of the line
	size int // of the next piece
	pos  int // where text starts
	text string
}

// at returns up to n bytes from pos, fewer only at the end of the line.
func (a *lookahead) at(pos, n int) string {
	n = min(n, a.end-pos)
	if pos < a.pos || pos+n > a.pos+len(a.text) {
		a.pos = pos
		a.text = a.b.slice(pos, min(a.end, pos+max(n, a.size)))
		a.size = min(2*a.size, 1<<16)
	}
	return a.text[pos-a.pos:][:n]
}

// asciiRow does the work of fillRow for a row of ASCII without tabs, where every
// byte is one cell, control characters too, without building clusters. s is the text from the start of
// the row, at least room+3 bytes unless the line ends sooner. It returns the
// length of the row, or 0 when fillRow has to decide.
func asciiRow(s string, room, minBreak int) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '\t' || s[i] > 0x7f {
			return 0
		}
	}
	switch {
	case room < 1:
		return 0
	case len(s) <= room:
		return len(s)
	case s[room] == ' ': // hangs after the full row
		return room + 1
	}
	for i := room; i > 0 && i > minBreak; i-- {
		if s[i-1] == ' ' {
			return i
		}
	}
	return room
}

// row returns the clusters of row i, with byte ranges counted from the start of
// that row, and the offset in b where the next row starts.
func (l *layout) row(b *buffer, start, end, width, i int) ([]term.Cluster, int) {
	pos := start + l.rows[i].off
	return fillRow(b, pos, end, width, l.indent(i), start+l.prefix)
}

// update returns the layout after del bytes at offset at of the line were
// replaced by ins bytes, neither containing a newline. It wraps again only the
// rows around the edit, which keeps typing in a very long line fast.
func (l *layout) update(b *buffer, start, end, width, at, del, ins int) *layout {
	prefix, hang := hanging(b, start, end, width)
	if prefix != l.prefix || hang != l.hang {
		return newLayout(b, start, end, width)
	}
	// Where a row ends depends on the word after it, and that word can reach
	// over the next row into a third one.
	keep := max(l.rowOf(at)-3, 0) + 1
	old := l.rows
	n := &layout{prefix: prefix, hang: hang}
	n.rows = append(make([]row, 0, len(old)+4), old[:keep]...)
	j := keep
	n.fill(b, start, end, width, func(r row) bool {
		if r.off < at+ins {
			return false
		}
		was := r.off - ins + del
		for j < len(old) && old[j].off < was {
			j++
		}
		if j == len(old) || old[j].off != was {
			return false
		}
		// From here on everything wraps as it did before.
		shift := r.col - old[j].col
		for _, o := range old[j:] {
			n.rows = append(n.rows, row{o.off - del + ins, o.col + shift})
		}
		n.total = l.total + shift
		return true
	})
	return n
}

// fillRow returns the clusters that fit in one row starting at pos, and where
// the next row starts. No line break is made at or before minBreak, since the
// text after a list marker gains no room by moving down. It always takes at
// least one cluster, so wrapping makes progress at any width.
func fillRow(b *buffer, pos, end, width, indent, minBreak int) ([]term.Cluster, int) {
	if pos >= end {
		return nil, end
	}
	first := 2*width + 16
	if b.byteAt(pos) == '\t' {
		first = width/term.TabStop + 16 // likely more of them
	}
	for window := first; ; window *= 2 {
		// Look at just enough text to fill the row.
		hi := min(end, pos+window)
		for k := 0; k < utf8.UTFMax-1 && hi < end && hi > pos+1 && !utf8.RuneStart(b.byteAt(hi)); k++ {
			hi--
		}
		s := b.slice(pos, hi)
		cs := term.Clusters(s, indent)
		if hi < end {
			cs = cs[:len(cs)-1] // may continue after the window
		}
		x, brk, hung := indent, 0, false
		for i := range cs {
			c := &cs[i]
			if i > 0 && canBreak(s, cs[i-1], *c) && pos+c.Start > minBreak {
				brk = i
			}
			space := isSpace(s, *c)
			switch {
			case i == 0 && c.Width > width-indent:
				// Wider than the whole row.
				c.Width = width - indent
				if !space {
					c.Width = 1
					c.Text = "\ufffd"
				}
			case hung || x+c.Width > width && !space:
				if brk == 0 {
					brk = i
				}
				return cs[:brk], pos + cs[brk].Start
			case space && x >= width:
				// One space after a full row stays there without taking a
				// cell, instead of indenting the next row.
				hung = true
				c.Width = 0
			case space:
				c.Width = min(c.Width, width-x)
			}
			if space {
				c.Text = c.Text[:c.Width]
			}
			x += c.Width
		}
		if hi == end {
			return cs, end
		}
	}
}

func isSpace(s string, c term.Cluster) bool {
	return c.End == c.Start+1 && (s[c.Start] == ' ' || s[c.Start] == '\t')
}

// canBreak reports whether a row may end between two neighboring clusters:
// after a space, and next to wide characters, since CJK text has no spaces.
func canBreak(s string, a, b term.Cluster) bool {
	return isSpace(s, a) || (a.Width > 1 || b.Width > 1) && !isSpace(s, b)
}

// hanging measures the quote and list markers a line starts with. The indent is
// 0 when there are none, or when it would use more than half of the width.
func hanging(b *buffer, start, end, width int) (prefix, indent int) {
	s := b.slice(start, min(end, start+256))
	prefix = markers(s)
	for _, c := range term.Clusters(s[:prefix], 0) {
		indent += c.Width
	}
	if indent > width/2 || width-indent < 2 {
		indent = 0
	}
	return prefix, indent
}

// markers returns the length of the quote and list markers s starts with, with
// the spaces around them, or 0 if there are none.
func markers(s string) int {
	spaces := func(i int) int {
		for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		return i
	}
	found := 0
	for {
		i := spaces(found)
		if i == len(s) {
			return found
		}
		mark := i
		switch c := s[i]; {
		case c == '>':
			found = spaces(i + 1)
			continue
		case c == '-' || c == '*' || c == '+':
			i++
		case c >= '0' && c <= '9':
			for i < len(s) && i-mark < 9 && s[i] >= '0' && s[i] <= '9' {
				i++
			}
			if i == len(s) || s[i] != '.' && s[i] != ')' {
				return found
			}
			i++
		default:
			return found
		}
		after := spaces(i)
		if after == i {
			return found // "-5" or "**bold**", not a list
		}
		found = after
		if len(s) >= after+4 && slices.Contains([]string{"[ ] ", "[x] ", "[X] "}, s[after:after+4]) {
			return after + 4
		}
	}
}
