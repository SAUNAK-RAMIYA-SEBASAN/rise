// Package editor is the Edit view: a text area with its own undo, selection and
// word wrap. It keeps the exact bytes of the file and works only on the lines
// near the screen, so large files stay fast.
package editor

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

const (
	wheelRows   = 3
	doubleClick = 500 * time.Millisecond
)

// Position is a caret position, 0-based. Col counts clusters before the caret.
type Position struct{ Line, Col int }

// Editor is the Edit view of one document.
type Editor struct {
	m             model
	theme         term.Theme
	width, height int
	numbers       bool // line numbers are wanted
	gutter        int  // cells they take now
	highlight     bool
	brushes       map[ink]brush
	paint         painter
	found         []span // matches in the line being drawn that are not passed yet

	dragging bool
	click    struct { // the last click, to recognize a double click
		x, y int
		at   time.Time
	}
	now func() time.Time
}

// New returns an editor for text. Call SetSize before View.
func New(text string, theme term.Theme) *Editor {
	return &Editor{
		m: newModel(text), theme: theme, now: time.Now,
		numbers: true, highlight: true, brushes: map[ink]brush{},
	}
}

// SetSize sets the size of the whole view, line numbers and scrollbar included.
func (e *Editor) SetSize(width, height int) {
	e.width, e.height = max(width, 0), max(height, 0)
	e.fit()
}

// SetLineNumbers shows or hides the column of line numbers.
func (e *Editor) SetLineNumbers(on bool) {
	e.numbers = on
	e.fit()
}

// fit gives the text the cells that the line numbers and the scrollbar leave.
// It runs after every edit, because the column grows with the number of lines.
func (e *Editor) fit() {
	e.gutter = 0
	if e.numbers {
		e.gutter = term.GutterWidth(e.LineCount(), e.width)
	}
	text := e.width - 1 - e.gutter
	if text < 1 {
		text = 80 // nothing is drawn, so do not wrap to one cell per row
	}
	if text != e.m.width || e.height != e.m.height {
		e.m.resize(text, e.height)
	}
}

// Text returns the exact text, original line endings included.
func (e *Editor) Text() string { return e.m.buf.String() }

// Size returns the length of the text in bytes.
func (e *Editor) Size() int { return e.m.buf.size }

// Version changes on every text change, including undo and redo.
func (e *Editor) Version() uint64 { return e.m.hist.version }

// Dirty reports whether the text differs from the last saved state.
func (e *Editor) Dirty() bool { return e.m.hist.dirty() }

// MarkSaved records that version v was written. Later edits stay dirty.
func (e *Editor) MarkSaved(v uint64) { e.m.hist.markSaved(v) }

// Position returns where the caret is in the source text.
func (e *Editor) Position() Position {
	p, _, col := e.m.locate(e.m.sel.caret)
	return Position{p.line, col}
}

// LineCount returns the number of lines, at least 1.
func (e *Editor) LineCount() int { return e.m.buf.lineCount() }

// TopLine returns the line of the first visible row.
func (e *Editor) TopLine() int { return e.m.top.line }

// ScrollToLine puts line at the top, or as near to it as the end of the text
// allows. The caret does not move.
func (e *Editor) ScrollToLine(line int) {
	e.m.top = place{line: line}
	e.m.clampTop()
}

// SelectedText returns the selected text, or "".
func (e *Editor) SelectedText() string { return e.m.buf.slice(e.m.sel.bounds()) }

// DeleteSelection removes the selected text as one undo step.
func (e *Editor) DeleteSelection() {
	e.m.remove(e.m.sel.caret, editOther)
	e.fit()
}

// Insert replaces the selection with text as one undo step. Line endings in
// text become the ones the file uses.
func (e *Editor) Insert(text string) {
	e.m.insert(text, editOther)
	e.fit()
}

// SetText replaces the whole text as one undo step, exactly as given. Only the
// lines that differ are touched, so the caret and the view stay where they are
// as far as possible.
func (e *Editor) SetText(text string) {
	e.m.setText(text)
	e.fit()
}

// Update handles keys, pasted text and the mouse.
func (e *Editor) Update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		e.key(msg)
		e.fit()
	case tea.PasteMsg:
		e.Insert(msg.Content)
	case tea.MouseClickMsg:
		e.mouseDown(msg.Mouse())
	case tea.MouseMotionMsg:
		e.mouseDrag(msg.Mouse())
	case tea.MouseReleaseMsg:
		e.dragging = false
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			e.m.scroll(-wheelRows)
		case tea.MouseWheelDown:
			e.m.scroll(wheelRows)
		}
	}
	return nil
}

func (e *Editor) key(k tea.KeyPressMsg) {
	m := &e.m
	// Text first: an input method can send a whole word, such as "up", that
	// would otherwise look like the name of a key.
	if k.Text != "" {
		m.insert(k.Text, editType)
		return
	}
	if k.Mod&(tea.ModAlt|tea.ModMeta|tea.ModSuper|tea.ModHyper) != 0 {
		return
	}
	shift, ctrl := k.Mod&tea.ModShift != 0, k.Mod&tea.ModCtrl != 0
	caret := m.sel.caret
	lo, hi := m.sel.bounds()
	collapse := lo != hi && !shift // an arrow key first drops the selection
	page := max(e.height-1, 1)

	switch k.Code {
	case tea.KeyLeft:
		switch {
		case ctrl:
			m.setCaret(m.prevWord(caret), shift)
		case collapse:
			m.setCaret(lo, false)
		default:
			m.setCaret(m.prev(caret), shift)
		}
	case tea.KeyRight:
		switch {
		case ctrl:
			m.setCaret(m.nextWord(caret), shift)
		case collapse:
			m.setCaret(hi, false)
		default:
			m.setCaret(m.next(caret), shift)
		}
	case tea.KeyUp:
		if !ctrl {
			m.moveRows(-1, shift)
		}
	case tea.KeyDown:
		if !ctrl {
			m.moveRows(1, shift)
		}
	case tea.KeyPgUp:
		m.scroll(-page)
		m.moveRows(-page, shift)
	case tea.KeyPgDown:
		m.scroll(page)
		m.moveRows(page, shift)
	case tea.KeyHome:
		if ctrl {
			m.setCaret(0, shift)
		} else {
			m.home(shift)
		}
	case tea.KeyEnd:
		if ctrl {
			m.setCaret(m.buf.size, shift)
		} else {
			m.end(shift)
		}
	case tea.KeyEnter, tea.KeyKpEnter:
		if !ctrl {
			m.enter()
		}
	case tea.KeyTab:
		if !ctrl && !shift {
			m.tab()
		}
	case tea.KeyBackspace:
		if ctrl {
			m.remove(m.prevWord(caret), editOther)
		} else {
			m.remove(m.prev(caret), editBackspace)
		}
	case tea.KeyDelete:
		if ctrl {
			m.remove(m.nextWord(caret), editOther)
		} else {
			m.remove(m.next(caret), editDelete)
		}
	case 'a', 'z', 'y':
		if !ctrl || shift {
			return
		}
		switch k.Code {
		case 'a':
			top := m.top
			m.setCaret(m.buf.size, false)
			m.sel.anchor = 0
			m.top = top // selecting everything should not lose your place
		case 'z':
			m.undo()
		case 'y':
			m.redo()
		}
	}
}

// offsetUnder returns the caret position for a cell of the view. A cell of a
// line number stands for the start of its row.
func (e *Editor) offsetUnder(x, y int) int {
	x -= e.gutter
	p := e.m.move(e.m.top, y)
	if y > 0 && p == e.m.move(e.m.top, y-1) {
		return e.m.buf.size // below the last row
	}
	return e.m.offsetAt(p, x)
}

func (e *Editor) mouseDown(mouse tea.Mouse) {
	x, y := mouse.X, mouse.Y
	// The last column is the scrollbar, not text.
	if mouse.Button != tea.MouseLeft || x < 0 || y < 0 || x >= e.width-1 || y >= e.height {
		return
	}
	off, now := e.offsetUnder(x, y), e.now()
	double := x == e.click.x && y == e.click.y && !e.click.at.IsZero() && now.Sub(e.click.at) <= doubleClick &&
		x >= e.gutter // a line number is not a word
	e.click.x, e.click.y, e.click.at = x, y, now
	if double {
		e.click.at = time.Time{}
		e.dragging = false
		lo, hi := e.m.wordAt(off)
		e.m.setCaret(lo, false)
		e.m.setCaret(hi, true)
		return
	}
	e.dragging = true
	e.m.setCaret(off, mouse.Mod&tea.ModShift != 0)
}

func (e *Editor) mouseDrag(mouse tea.Mouse) {
	if !e.dragging || e.height == 0 {
		return
	}
	y := mouse.Y
	if y < 0 {
		e.m.scroll(-1)
		y = 0
	} else if y >= e.height {
		e.m.scroll(1)
		y = e.height - 1
	}
	e.m.setCaret(e.offsetUnder(mouse.X, y), true)
}

// Cursor returns the cell for the terminal cursor. It is not visible when the
// caret is scrolled out of view. After the last cell of a full row it sits on
// the scrollbar column.
func (e *Editor) Cursor() (x, y int, visible bool) {
	if e.width == 0 {
		return 0, 0, false
	}
	x, y, visible = e.m.caretRow()
	if !visible {
		return 0, 0, false
	}
	return min(x+e.gutter, e.width-1), y, true
}

// View draws the visible rows, each exactly as wide as the view.
func (e *Editor) View() string {
	if e.height == 0 {
		return ""
	}
	rows := make([]string, e.height)
	if e.width == 0 {
		return strings.Join(rows, "\n")
	}
	m := &e.m
	p, atEnd := m.top, false
	current, cells := m.buf.lineOf(m.sel.caret), e.width-1-e.gutter
	var above state
	if e.highlight {
		above, _ = m.blocks.at(m.buf, p.line)
	}
	for y := range rows {
		if atEnd {
			rows[y] = term.Fit("", e.width-1)
			continue
		}
		if y == 0 || p.row == 0 {
			e.paint.reset()
			if e.highlight {
				text, _ := m.lineText(p.line)
				above = e.paint.line(text, above, p.line <= m.blocks.front)
			}
			e.findInLine(p, e.height-y)
		}
		last := p.row == len(m.layout(p.line).rows)-1
		number := -1
		if p.row == 0 {
			number = p.line
		}
		rows[y] = term.Gutter(e.theme, e.gutter, number, p.line == current) + term.Fit(e.drawRow(p, last), cells)
		if p.row++; last {
			p = place{line: p.line + 1}
			atEnd = p.line == m.buf.lineCount()
		}
	}
	for y, bar := range e.scrollbar(atEnd) {
		rows[y] += bar
	}
	return strings.Join(rows, "\n")
}

func (e *Editor) drawRow(p place, last bool) string {
	if e.width < 2 {
		return ""
	}
	cs, pos := e.m.clusters(p)
	lo, hi := e.m.sel.bounds()
	l := e.m.layout(p.line)
	x := l.indent(p.row)
	start := pos - l.rows[p.row].off // of the line

	var out strings.Builder
	var now ink
	b := e.brush(0)
	out.WriteString(b.open)
	out.WriteString(strings.Repeat(" ", x))
	use := func(k ink) {
		if k != now {
			out.WriteString(b.close)
			now, b = k, e.brush(k)
			out.WriteString(b.open)
		}
	}
	for _, c := range cs {
		off := pos + c.Start
		k := e.paint.at(off - start)
		for len(e.found) > 0 && e.found[0].hi <= off {
			e.found = e.found[1:]
		}
		if off >= lo && off < hi {
			k = inkSelected
		} else if len(e.found) > 0 && e.found[0].lo <= off {
			k = inkMatch
		}
		use(k)
		out.WriteString(c.Text)
		x += c.Width
	}
	// A selected line ending shows as one cell, so selected empty lines can
	// be seen.
	if last && x < e.width-1-e.gutter {
		if _, end := e.m.buf.lineBounds(p.line); end >= lo && end < hi {
			use(inkSelected)
			out.WriteByte(' ')
		}
	}
	out.WriteString(b.close)
	return out.String()
}

// findInLine collects the matches in the rows that are visible from p on in its
// line.
func (e *Editor) findInLine(p place, rows int) {
	e.found = e.found[:0]
	m := &e.m
	if m.search.f == nil {
		return
	}
	l := m.layout(p.line)
	start, end := m.buf.lineBounds(p.line)
	lo, hi := start+l.rows[p.row].off, end
	if p.row+rows < len(l.rows) {
		hi = start + l.rows[p.row+rows].off
	}
	if lo == hi {
		return
	}
	from, to := m.widen(lo, hi)
	m.eachMatch(from, to, func(s span) bool {
		if s.hi > lo && s.lo < hi {
			e.found = append(e.found, s)
		}
		return s.lo < hi
	})
}

// scrollbar estimates the number of rows, because counting them exactly would
// mean wrapping the whole file. It is exact about the two ends.
func (e *Editor) scrollbar(atEnd bool) []string {
	m := &e.m
	if atEnd && m.top == (place{}) {
		return term.Scrollbar(e.theme, e.height, 0, 0)
	}
	total := max(m.buf.lineCount(), m.buf.size/m.width+1, e.height+1)
	top := total - e.height
	if !atEnd {
		off := m.buf.lineStart(m.top.line)
		if m.top.row > 0 {
			off += m.layout(m.top.line).rows[m.top.row].off
		}
		top = min(top, int(int64(total)*int64(off)/int64(max(m.buf.size, 1))))
	}
	return term.Scrollbar(e.theme, e.height, total, top)
}
