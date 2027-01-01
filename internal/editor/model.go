package editor

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// maxLayouts bounds the wrap cache. It only has to cover a few screens.
const maxLayouts = 1024

// tabLookBack is the most bytes the tab key measures.
const tabLookBack = 16 << 10

// place is a screen row: a line, and one of the rows it wraps into.
type place struct{ line, row int }

func (p place) before(q place) bool {
	return p.line < q.line || p.line == q.line && p.row < q.row
}

// editKind says which edits may share an undo step.
type editKind int

const (
	editOther editKind = iota
	editType
	editBackspace
	editDelete
)

// model is the editor without its input and drawing: the text, the caret, undo
// and scrolling. The caret is always between two clusters, never inside one or
// inside a "\r\n".
type model struct {
	buf    *buffer
	hist   history
	sel    selection
	goal   int // column up and down try to keep, or -1
	last   editKind
	space  bool // the last grouped edit was of a space
	width  int  // cells for text
	height int
	top    place

	layouts map[int]*layout // by line, for the current width
	blocks  blockCache
	search  search
}

func newModel(text string) model {
	return model{
		buf:     newBuffer(text),
		hist:    newHistory(),
		goal:    -1,
		width:   80,
		layouts: map[int]*layout{},
	}
}

// Geometry

func (m *model) layout(line int) *layout {
	if l := m.layouts[line]; l != nil {
		return l
	}
	if len(m.layouts) >= maxLayouts {
		clear(m.layouts)
	}
	start, end := m.buf.lineBounds(line)
	l := newLayout(m.buf, start, end, m.width)
	m.layouts[line] = l
	return l
}

// clusters returns the clusters of a row and the offset where the row starts.
func (m *model) clusters(p place) (cs []term.Cluster, pos int) {
	start, end := m.buf.lineBounds(p.line)
	l := m.layout(p.line)
	cs, _ = l.row(m.buf, start, end, m.width, p.row)
	return cs, start + l.rows[p.row].off
}

// locate finds the row and cell where a caret at off is drawn, and the number
// of clusters before it in its line. x can equal the width at the end of a
// full row.
func (m *model) locate(off int) (p place, x, col int) {
	p.line = m.buf.lineOf(off)
	l := m.layout(p.line)
	p.row = l.rowOf(off - m.buf.lineStart(p.line))
	cs, pos := m.clusters(p)
	x, col = l.indent(p.row), l.rows[p.row].col
	for _, c := range cs {
		if pos+c.End > off {
			break
		}
		x += c.Width
		col++
	}
	return p, x, col
}

// offsetAt returns the caret position in row p closest to cell x, without
// passing it.
func (m *model) offsetAt(p place, x int) int {
	cs, pos := m.clusters(p)
	l := m.layout(p.line)
	at := l.indent(p.row)
	for i, c := range cs {
		// The end of a row that continues below is drawn on the next row, so
		// the last place on this one is before its last cluster.
		if x < at+c.Width || i == len(cs)-1 && p.row < len(l.rows)-1 {
			return pos + c.Start
		}
		at += c.Width
	}
	if len(cs) == 0 {
		return pos
	}
	return pos + cs[len(cs)-1].End
}

// move returns the place n rows away from p, stopping at the ends of the text.
func (m *model) move(p place, n int) place {
	p.row += n
	for p.row < 0 {
		if p.line == 0 {
			return place{}
		}
		p.line--
		p.row += len(m.layout(p.line).rows)
	}
	for {
		rows := len(m.layout(p.line).rows)
		if p.row < rows {
			return p
		}
		if p.line == m.buf.lineCount()-1 {
			return place{p.line, rows - 1}
		}
		p.row -= rows
		p.line++
	}
}

// snap moves an offset out of a "\r\n" or a cluster.
func (m *model) snap(off int) int {
	line := m.buf.lineOf(off)
	start, end := m.buf.lineBounds(line)
	if off >= end {
		return end
	}
	cs, pos := m.clusters(place{line, m.layout(line).rowOf(off - start)})
	for _, c := range cs {
		if pos+c.Start >= off {
			return pos + c.Start
		}
	}
	return pos + cs[len(cs)-1].End
}

// next returns the caret position after off.
func (m *model) next(off int) int {
	line := m.buf.lineOf(off)
	start, end := m.buf.lineBounds(line)
	if off >= end {
		return m.buf.lineStart(line + 1)
	}
	cs, pos := m.clusters(place{line, m.layout(line).rowOf(off - start)})
	for _, c := range cs {
		if pos+c.End > off {
			return pos + c.End
		}
	}
	return end
}

// prev returns the caret position before off.
func (m *model) prev(off int) int {
	line := m.buf.lineOf(off)
	start := m.buf.lineStart(line)
	if off <= start {
		if line == 0 {
			return 0
		}
		_, end := m.buf.lineBounds(line - 1)
		return end
	}
	cs, pos := m.clusters(place{line, m.layout(line).rowOf(off - 1 - start)})
	for i := len(cs) - 1; i > 0; i-- {
		if pos+cs[i].Start < off {
			return pos + cs[i].Start
		}
	}
	return pos
}

// Words

type class int

const (
	classSpace class = iota
	classWord
	classOther
)

func classOf(s string) class {
	r, _ := utf8.DecodeRuneInString(s)
	return classOfRune(r)
}

func classOfRune(r rune) class {
	switch {
	case r >= 'a' && r <= 'z':
		return classWord
	case unicode.IsSpace(r):
		return classSpace
	case r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r):
		return classWord
	}
	return classOther
}

// clusterAt returns the bounds of the cluster of a line that holds off. The
// row it looked at stays in *cs and *pos for the next call.
func (m *model) clusterAt(line, off int, cs *[]term.Cluster, pos *int) (lo, hi int) {
	if n := len(*cs); n == 0 || off < *pos || off >= *pos+(*cs)[n-1].End {
		*cs, *pos = m.clusters(place{line, m.layout(line).rowOf(off - m.buf.lineStart(line))})
	}
	i := sort.Search(len(*cs), func(i int) bool { return *pos+(*cs)[i].End > off })
	return *pos + (*cs)[i].Start, *pos + (*cs)[i].End
}

// skip moves from off, forward or back, over all clusters of class run in the
// line. The class of a cluster is that of its first rune, so clusters matter
// only where a rune of another class turns up. Building them for every row
// would be slow in a very long word, such as an embedded image.
func (m *model) skip(off int, forward bool, run class) int {
	line := m.buf.lineOf(off)
	start, end := m.buf.lineBounds(line)
	var cs []term.Cluster // the last row looked at, and where it starts
	var pos int
	size := 256
	for forward && off < end || !forward && off > start {
		lo, hi := off, min(off+size, end)
		if !forward {
			lo, hi = max(off-size, start), off
		}
		size = min(2*size, 1<<16)
		text := m.buf.slice(lo, hi)
		for {
			// A rune cut by the edge of text is read again with the next piece.
			var r rune
			var n int
			at := off
			if forward {
				if off == hi || hi-off < utf8.UTFMax && hi < end {
					break
				}
				r, n = utf8.DecodeRuneInString(text[off-lo:])
			} else {
				if off == lo || off-lo < utf8.UTFMax && lo > start {
					break
				}
				r, n = utf8.DecodeLastRuneInString(text[:off-lo])
				at -= n
			}
			if classOfRune(r) == run {
				if off += n; !forward {
					off = at
				}
				continue
			}
			cLo, cHi := m.clusterAt(line, at, &cs, &pos)
			same := cLo != at && classOf(m.buf.slice(cLo, cHi)) == run
			switch {
			case forward && !same:
				return cLo
			case forward:
				off = cHi
			case !same:
				return cHi
			default:
				off = cLo
			}
			if off < lo || off > hi {
				break
			}
		}
	}
	return off
}

func (m *model) nextWord(off int) int {
	if _, end := m.buf.lineBounds(m.buf.lineOf(off)); off >= end {
		return m.next(off)
	}
	run := classOf(m.buf.slice(off, m.next(off)))
	return m.skip(m.skip(off, true, run), true, classSpace)
}

func (m *model) prevWord(off int) int {
	start := m.buf.lineStart(m.buf.lineOf(off))
	if off == start {
		return m.prev(off)
	}
	if off = m.skip(off, false, classSpace); off == start {
		return off
	}
	return m.skip(off, false, classOf(m.buf.slice(m.prev(off), off)))
}

// wordAt returns the run of similar characters around the cluster at off.
func (m *model) wordAt(off int) (lo, hi int) {
	start, end := m.buf.lineBounds(m.buf.lineOf(off))
	if off >= end {
		if off == start {
			return off, off
		}
		off = m.prev(off)
	}
	run := classOf(m.buf.slice(off, m.next(off)))
	return m.skip(off, false, run), m.skip(off, true, run)
}

// Caret

// setCaret moves the caret, and the anchor too unless selecting.
func (m *model) setCaret(off int, selecting bool) {
	m.sel.caret = off
	if !selecting {
		m.sel.anchor = off
	}
	m.goal = -1
	m.last = editOther
	m.reveal()
}

// moveRows moves the caret n rows, keeping its column where the text allows.
func (m *model) moveRows(n int, selecting bool) {
	p, x, _ := m.locate(m.sel.caret)
	goal := m.goal
	if goal < 0 {
		goal = x
	}
	to := m.move(p, n)
	off := m.offsetAt(to, goal)
	if to == p { // already on the first or last row
		off = 0
		if n > 0 {
			off = m.buf.size
		}
	}
	m.setCaret(off, selecting)
	m.goal = goal
}

// home goes to the start of the row, then to the start of the line.
func (m *model) home(selecting bool) {
	p, _, _ := m.locate(m.sel.caret)
	off := m.offsetAt(p, 0)
	if off == m.sel.caret {
		off = m.buf.lineStart(p.line)
	}
	m.setCaret(off, selecting)
}

// end goes to the end of the row, then to the end of the line.
func (m *model) end(selecting bool) {
	p, _, _ := m.locate(m.sel.caret)
	off := m.offsetAt(p, m.width+1)
	if off == m.sel.caret {
		_, off = m.buf.lineBounds(p.line)
	}
	m.setCaret(off, selecting)
}

// Scrolling

// clampTop stops scrolling when the last row is at the bottom of the view.
func (m *model) clampTop() {
	last := m.buf.lineCount() - 1
	m.top.line = min(max(m.top.line, 0), last)
	m.top.row = max(m.top.row, 0)
	if m.top.row > 0 {
		m.top.row = min(m.top.row, len(m.layout(m.top.line).rows)-1)
	}
	if last-m.top.line >= m.height {
		return
	}
	end := place{last, len(m.layout(last).rows) - 1}
	if limit := m.move(end, 1-max(m.height, 1)); limit.before(m.top) {
		m.top = limit
	}
}

func (m *model) scroll(rows int) {
	m.top = m.move(m.top, rows)
	m.clampTop()
}

// reveal scrolls as little as needed to show the caret.
func (m *model) reveal() {
	m.clampTop()
	p, _, _ := m.locate(m.sel.caret)
	if p.before(m.top) {
		m.top = p
	} else if lowest := m.move(p, 1-max(m.height, 1)); m.top.before(lowest) {
		m.top = lowest
	}
}

// caretRow returns the caret's cell in the view, and whether it is in view.
func (m *model) caretRow() (x, y int, visible bool) {
	if m.height <= 0 {
		return 0, 0, false
	}
	p, x, _ := m.locate(m.sel.caret)
	if p.before(m.top) || p.line-m.top.line >= m.height {
		return 0, 0, false
	}
	y = p.row - m.top.row
	for line := m.top.line; line < p.line; line++ {
		y += len(m.layout(line).rows)
	}
	return x, y, y < m.height
}

// resize changes the text area. The text at the top stays at the top, except
// that a caret that was in view stays in view.
func (m *model) resize(width, height int) {
	_, _, visible := m.caretRow()
	if width != m.width {
		off := 0
		if m.top.row > 0 {
			off = m.layout(m.top.line).rows[m.top.row].off
		}
		m.width = width
		clear(m.layouts)
		if off > 0 {
			m.top.row = m.layout(m.top.line).rowOf(off)
		}
	}
	m.height = height
	m.clampTop()
	if visible {
		m.reveal()
	}
}

// Editing

// splice changes the text and keeps everything known about it in step.
func (m *model) splice(off int, old, new string) {
	line := m.buf.lineOf(off)
	at := off - m.buf.lineStart(line)
	gone, added := strings.Count(old, "\n"), strings.Count(new, "\n")
	recount := m.uncount(off, len(old), len(new))
	m.buf.replace(off, len(old), new)
	recount()
	m.blocks.edit(m.buf, line, gone, added)
	if gone == 0 && added == 0 {
		if l := m.layouts[line]; l != nil {
			start, end := m.buf.lineBounds(line)
			m.layouts[line] = l.update(m.buf, start, end, m.width, at, len(old), len(new))
		}
		return
	}
	moved := make(map[int]*layout, len(m.layouts))
	for k, l := range m.layouts {
		if k < line {
			moved[k] = l
		} else if k > line+gone {
			moved[k-gone+added] = l
		}
	}
	m.layouts = moved
}

// edit replaces the text from lo to hi as one undo step, or as part of the
// previous one when both are the same kind of typing in the same word.
func (m *model) edit(lo, hi int, text string, kind editKind) {
	if lo == hi && text == "" {
		return
	}
	c := change{off: lo, old: m.buf.slice(lo, hi), new: text, before: m.sel}
	touched := text
	if kind != editType {
		touched = c.old
	}
	space := classOf(touched) == classSpace
	if kind != editOther && kind == m.last && m.sel.anchor == m.sel.caret {
		if kind == editBackspace {
			c.joins = m.space || !space // spaces, then the word before them
		} else {
			c.joins = space || !m.space // a word, then the spaces after it
		}
	}
	m.splice(lo, c.old, text)
	caret := m.snap(lo + len(text))
	c.after = selection{caret, caret}
	m.hist.push(c)
	m.setCaret(caret, false)
	m.last, m.space = kind, space
}

func (m *model) setText(text string) {
	old := m.buf.String()
	if old == text {
		return
	}
	// Whole lines only, so that no cluster or line ending is ever cut.
	lo := 0
	for n := min(len(old), len(text)); lo < n && old[lo] == text[lo]; {
		lo++
	}
	lo = strings.LastIndexByte(old[:lo], '\n') + 1
	tail := 0
	for n := min(len(old), len(text)) - lo; tail < n && old[len(old)-1-tail] == text[len(text)-1-tail]; {
		tail++
	}
	if i := strings.IndexByte(old[len(old)-tail:], '\n'); i >= 0 {
		tail -= i + 1
	} else {
		tail = 0
	}
	hi := len(old) - tail
	// Copies, since a part of either text would keep all of it in memory.
	c := change{off: lo, old: strings.Clone(old[lo:hi]), new: strings.Clone(text[lo : len(text)-tail]), before: m.sel}
	caret, top := m.sel.caret, m.top
	if caret >= hi {
		caret += len(c.new) - len(c.old)
	} else {
		caret = min(caret, lo+len(c.new))
	}
	line := m.buf.lineOf(lo)
	if gone := strings.Count(c.old, "\n"); top.line > line+gone {
		top.line += strings.Count(c.new, "\n") - gone
	}
	m.splice(lo, c.old, c.new)
	caret = m.snap(caret)
	c.after = selection{caret, caret}
	m.hist.push(c)
	m.setCaret(caret, false)
	m.top = top // someone reading further on is not moved to the caret
	m.clampTop()
}

// insert replaces the selection.
func (m *model) insert(text string, kind editKind) {
	lo, hi := m.sel.bounds()
	m.edit(lo, hi, m.buf.withEOL(text), kind)
}

// enter starts a new line. In a list or quote the new line gets the same
// markers, and on an item without text the marker is removed instead.
func (m *model) enter() {
	caret := m.sel.caret
	line := m.buf.lineOf(caret)
	text, start := m.lineText(line)
	if m.sel.anchor == caret && caret > start && mayHaveMarker(text) {
		if s, front := m.blocks.at(m.buf, line); !front && s.kind == noBlock {
			// Someone who types a list right below a paragraph wants a list, even
			// where Markdown sees more of the paragraph.
			s.para = false
			var marks []marker
			next, kind, _ := s.next(text, &marks)
			// A line that opens or is a block of code gets no marker.
			plain := next.kind != noBlock || kind == lineCode || kind == lineMath || kind == lineHTML || kind == lineRule
			if n := len(marks); n > 0 && !plain && caret-start >= marks[n-1].end {
				from := 0
				if line == 0 && strings.HasPrefix(text, bom) {
					from = len(bom)
				}
				if strings.Trim(text[marks[n-1].end:], " \t") != "" {
					m.insert("\n"+continued(text, from, marks), editOther)
					return
				}
				if n > 1 {
					from = marks[n-2].end
				}
				_, end := m.buf.lineBounds(line)
				m.edit(start+from, end, "", editOther)
				return
			}
		}
	}
	m.insert("\n", editOther)
}

// mayHaveMarker is a quick check that spares most lines the full one.
func mayHaveMarker(text string) bool {
	text = strings.TrimLeft(strings.TrimPrefix(text, bom), " \t")
	return text != "" && (text[0] == '>' || listMarker(text) > 0)
}

// continued returns the markers for the line after text, whose indent starts at
// at. Only the last list marker is repeated; the ones before it become spaces,
// which keeps the new item inside theirs.
func continued(text string, at int, marks []marker) string {
	var sb strings.Builder
	for i, k := range marks {
		sb.WriteString(text[at:k.start])
		mark := text[k.start:k.end]
		at = k.end
		if k.quote {
			sb.WriteString(mark)
			continue
		}
		if k.box > 0 {
			mark = text[k.start:k.box] + "[ ] "
		}
		if i < len(marks)-1 {
			for _, c := range []byte(text[k.start:k.end]) {
				if c != '\t' {
					c = ' '
				}
				sb.WriteByte(c)
			}
			continue
		}
		digits := listMarker(mark) - 1
		if n, err := strconv.Atoi(mark[:digits]); err == nil {
			if n < 999999999 { // a longer number is not a list
				n++
			}
			sb.WriteString(fmt.Sprintf("%0*d", digits, n))
			mark = mark[digits:]
		}
		sb.WriteString(mark)
	}
	return sb.String()
}

// remove deletes the selection, or the text between the caret and to.
func (m *model) remove(to int, kind editKind) {
	if m.sel.anchor != m.sel.caret {
		lo, hi := m.sel.bounds()
		m.edit(lo, hi, "", editOther)
		return
	}
	m.edit(min(to, m.sel.caret), max(to, m.sel.caret), "", kind)
}

// tab inserts spaces up to the next tab stop, counted from the start of the
// line and not of the wrapped row, so the result does not depend on the width.
// Past tabLookBack bytes they are counted from the last multiple of it, because
// measuring all of a very long line would be slow.
func (m *model) tab() {
	lo, _ := m.sel.bounds()
	start := m.buf.lineStart(m.buf.lineOf(lo))
	start += (lo - start) / tabLookBack * tabLookBack
	col := 0
	for _, c := range term.Clusters(m.buf.slice(start, lo), 0) {
		col += c.Width
	}
	m.insert(strings.Repeat(" ", term.TabStop-col%term.TabStop), editOther)
}

func (m *model) undo() {
	cs := m.hist.undo()
	for _, c := range cs {
		m.splice(c.off, c.new, c.old)
	}
	if len(cs) > 0 {
		m.restore(cs[len(cs)-1].before)
	}
}

func (m *model) redo() {
	cs := m.hist.redo()
	for _, c := range cs {
		m.splice(c.off, c.old, c.new)
	}
	if len(cs) > 0 {
		m.restore(cs[len(cs)-1].after)
	}
}

func (m *model) restore(s selection) {
	m.setCaret(s.caret, false)
	m.sel.anchor = s.anchor
}
