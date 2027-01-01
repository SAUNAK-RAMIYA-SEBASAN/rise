package editor

import (
	"strings"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// This file lines up the columns of a table in the source.

const (
	maxTableRows = 5000
	maxTableLine = 16 << 10
	maxAligned   = 10 << 20 // the largest file that can be saved
)

// tableRow is a source line that may belong to a table.
type tableRow struct {
	start, end int
	prefix     string // quote and list markers, and indentation
	cells      []string
	at         []int // where each cell starts in the buffer
	opens      bool  // a quote, list item or note starts here, so no earlier table goes on
	depth      uint8 // quotes, lists and notes around it
	unsure     bool  // renderers do not agree on where its last cell ends
}

// tableRowAt reads a line. It returns false if the line has no cells.
func (m *model) tableRowAt(line int) (r tableRow, ok bool) {
	r.start, r.end = m.buf.lineBounds(line)
	if r.end-r.start > maxTableLine {
		return r, false
	}
	text := m.buf.slice(r.start, r.end)
	if strings.IndexByte(text, '|') < 0 {
		return r, false
	}
	s, front := m.blocks.at(m.buf, line)
	if front {
		return r, false
	}
	var marks []marker
	after, kind, from := s.next(text, &marks)
	if kind != lineText {
		return r, false
	}
	r.depth = after.depth
	for from < len(text) && isBlankByte(text[from]) {
		from++
	}
	r.prefix = text[:from]
	r.opens = strings.Contains(r.prefix, "[^")
	for _, k := range marks {
		r.opens = r.opens || !k.quote || k.opens
	}
	body := strings.TrimRight(text[from:], " \t")
	if strings.HasSuffix(body, `\|`) {
		r.unsure = true
		return r, false
	}
	if body == "" || body[0] == '<' && !startsInline(body) || strings.HasPrefix(body, ": ") || strings.HasPrefix(body, ":\t") {
		return r, false // HTML or a definition, which would end a table
	}
	pos := r.start + from
	if strings.HasPrefix(body, "|") {
		body, pos = body[1:], pos+1
	}
	bars := 0
	add := func(cell string, pos int) {
		trimmed := strings.TrimLeft(cell, " \t")
		r.at = append(r.at, pos+len(cell)-len(trimmed))
		r.cells = append(r.cells, strings.TrimRight(trimmed, " \t"))
	}
	from = 0
	for i := 0; i < len(body); i++ {
		// The renderer takes a bar after any backslash, even an escaped one, as
		// part of the cell.
		if body[i] == '|' && (i == 0 || body[i-1] != '\\') {
			bars++
			add(body[from:i], pos+from)
			from = i + 1
		}
	}
	if from < len(body) {
		add(body[from:], pos+from)
	}
	return r, len(r.cells) > 0 && (bars > 0 || pos > r.start+len(r.prefix))
}

// startsInline reports whether a line that starts with a tag surely goes on as
// text: a plain tag, such as <b>, with something after it.
func startsInline(s string) bool {
	tag, rest, ok := strings.Cut(strings.TrimPrefix(s[1:], "/"), ">")
	if !ok || strings.TrimSpace(rest) == "" {
		return false
	}
	switch strings.ToLower(tag) {
	case "a", "abbr", "b", "bdi", "bdo", "br", "cite", "code", "del", "em", "i", "ins", "kbd", "mark", "q", "s", "samp",
		"small", "span", "strong", "sub", "sup", "u", "var":
		return true
	}
	return false
}

// isDelimiter reports whether r is the line below a table's header.
func (r *tableRow) isDelimiter() bool {
	for _, c := range r.cells {
		c = strings.TrimSuffix(strings.TrimPrefix(c, ":"), ":")
		if c == "" || strings.Trim(c, "-") != "" {
			return false
		}
	}
	return len(r.cells) > 0
}

func cellWidth(s string) int {
	w := 0
	for _, c := range term.Clusters(s, 0) {
		w += c.Width
	}
	return w
}

// inTable reports whether a line that is no row, or one too many, may still
// belong to a table that starts above it. Text without bars can be a row too.
func (m *model) inTable(line int) bool {
	for n := 0; line >= 0; line, n = line-1, n+1 {
		start, end := m.buf.lineBounds(line)
		if n > maxTableRows || end-start > maxTableLine {
			return true
		}
		s, front := m.blocks.at(m.buf, line)
		if front {
			return false
		}
		text := m.buf.slice(start, end)
		if _, kind, _ := s.next(text, nil); kind != lineText {
			return false
		}
		if n == 0 && strings.IndexByte(text, '|') >= 0 {
			return true // maybe the header, in a form that is not read here
		}
		r, ok := m.tableRowAt(line)
		if ok && r.isDelimiter() {
			return true
		}
		if r.opens {
			return false
		}
	}
	return false
}

// AlignTable lines up the columns of the table that the caret is in, as one
// undo step. It returns false if there is no table, or a much too large one.
func (e *Editor) AlignTable() bool {
	m := &e.m
	caret := m.sel.caret
	line := m.buf.lineOf(caret)
	here, ok := m.tableRowAt(line)
	if !ok {
		return false
	}
	rows := []tableRow{here}
	first := line
	for ; first > 0 && len(rows) < maxTableRows && !rows[len(rows)-1].opens; first-- {
		r, ok := m.tableRowAt(first - 1)
		if r.unsure {
			return false
		}
		if !ok || r.depth != here.depth {
			break
		}
		rows = append(rows, r)
	}
	if first > 0 && !rows[len(rows)-1].opens && m.inTable(first-1) {
		return false
	}
	for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
		rows[i], rows[j] = rows[j], rows[i]
	}
	for next := line + 1; next < m.buf.lineCount(); next++ {
		r, ok := m.tableRowAt(next)
		if r.unsure {
			return false
		}
		if !ok || r.opens || r.depth != here.depth {
			break
		}
		if rows = append(rows, r); len(rows) > maxTableRows {
			return false
		}
	}
	head := 0
	for head+1 < len(rows) && !rows[head+1].isDelimiter() {
		head++
	}
	if head+1 >= len(rows) || first+head > line || len(rows[head].cells) != len(rows[head+1].cells) {
		return false
	}
	rows, line = rows[head:], line-first-head

	cols := len(rows[0].cells)
	widths := make([]int, cols)
	total := 1
	for i := range widths {
		widths[i] = 3
		for j, r := range rows {
			if j != 1 && i < len(r.cells) {
				widths[i] = max(widths[i], cellWidth(r.cells[i]))
			}
		}
		total += widths[i] + 3
	}
	lo, hi := rows[0].start, rows[len(rows)-1].end
	if total*len(rows) > 8*(hi-lo)+64<<10 || m.buf.size-(hi-lo)+total*len(rows) > maxAligned {
		return false // one very long cell would fill the file with spaces
	}
	var b strings.Builder
	target := lo
	for i, r := range rows {
		if i > 0 {
			b.WriteString(m.buf.slice(rows[i-1].end, r.start)) // the line ending as it was
		}
		if i == line {
			target = lo + b.Len() // unless it is in a cell
		}
		b.WriteString(r.prefix)
		b.WriteByte('|')
		for j := range max(cols, len(r.cells)) {
			cell := ""
			if j < len(r.cells) {
				cell = r.cells[j]
			}
			before, after := 0, 0
			if j < cols {
				rule := rows[1].cells[j]
				left, right := rule[0] == ':', rule[len(rule)-1] == ':'
				if i == 1 {
					cell = strings.Repeat("-", widths[j])
					if left {
						cell = ":" + cell[1:]
					}
					if right {
						cell = cell[:len(cell)-1] + ":"
					}
				} else {
					after = widths[j] - cellWidth(cell)
					if right {
						before = after
						if left {
							before /= 2
						}
						after -= before
					}
				}
			}
			b.WriteByte(' ')
			b.WriteString(strings.Repeat(" ", before))
			if i == line && j < len(r.cells) && caret >= r.at[j] {
				target = lo + b.Len() + min(caret-r.at[j], len(cell))
			}
			b.WriteString(cell)
			b.WriteString(strings.Repeat(" ", after))
			b.WriteString(" |")
		}
	}
	text := b.String()
	if m.buf.size-(hi-lo)+len(text) > maxAligned {
		return false
	}
	if text != m.buf.slice(lo, hi) {
		top := m.top
		m.edit(lo, hi, text, editOther)
		m.top = top
		m.clampTop()
		target = m.snap(target)
		m.hist.done[len(m.hist.done)-1].after = selection{target, target}
		m.setCaret(target, false)
		e.fit()
	}
	return true
}

// ToggleTask turns the check box at a byte offset of the text on or off, as one
// undo step. The caret and the view stay where they are. It returns false if
// there is no box.
func (e *Editor) ToggleTask(off int) bool {
	m := &e.m
	if off < 0 || off+3 > m.buf.size {
		return false
	}
	c := change{off: off + 1, before: m.sel, after: m.sel}
	switch s := m.buf.slice(off, off+3); s {
	case "[ ]", "[\t]":
		c.old, c.new = s[1:2], "x"
	case "[x]", "[X]":
		c.old, c.new = s[1:2], " "
	default:
		return false
	}
	m.splice(c.off, c.old, c.new)
	m.hist.push(c)
	m.last = editOther
	m.clampTop()
	return true
}

// Undo takes back the last step.
func (e *Editor) Undo() {
	e.m.undo()
	e.fit()
}

// Place puts the caret and the view where Position and TopLine once said they
// were, as far as the text still allows.
func (e *Editor) Place(at Position, top int) {
	m := &e.m
	off := m.offsetOf(at.Line, max(at.Col, 0))
	m.sel = selection{off, off}
	m.goal, m.last = -1, editOther
	e.ScrollToLine(min(max(top, 0), m.buf.lineCount()-1))
}
