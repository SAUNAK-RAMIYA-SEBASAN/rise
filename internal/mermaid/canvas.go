package mermaid

import (
	"strings"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// dirs are the sides of a cell that a line leads to.
type dirs uint8

const (
	up dirs = 1 << iota
	down
	left
	right
)

type stroke uint8

const (
	solid stroke = iota
	dotted
	thick
	active // a thick lifeline that thin lines start from
	hidden
)

var glyphs = [...][16]string{
	solid:  {" ", "│", "│", "│", "─", "┘", "┐", "┤", "─", "└", "┌", "├", "─", "┴", "┬", "┼"},
	dotted: {" ", "╎", "╎", "╎", "╌", "┘", "┐", "┤", "╌", "└", "┌", "├", "╌", "┴", "┬", "┼"},
	thick:  {" ", "┃", "┃", "┃", "━", "┛", "┓", "┫", "━", "┗", "┏", "┣", "━", "┻", "┳", "╋"},
	active: {" ", "┃", "┃", "┃", "─", "┘", "┐", "┨", "─", "└", "┌", "┠", "─", "┴", "┬", "╂"},
}

var rounded = map[string]string{"┘": "╯", "┐": "╮", "└": "╰", "┌": "╭"}

// line is a line that runs through a cell. Lines of one owner join, those of
// others cross.
type line struct {
	owner int32
	to    dirs
	sty   stroke
	round bool
	grid  bool // the edge of a frame, which may be drawn through a lifeline
}

type cell struct {
	text  string // covers any line
	kind  Kind
	rest  bool // the second half of a wide character
	lines [2]line
}

type canvas struct {
	w, h  int
	cells []cell
	bad   bool // something would be drawn wrong
}

func newCanvas(w, h int) (*canvas, *Error) {
	if w <= 0 || h <= 0 || w > maxCells || h > maxCells || w*h > maxCells {
		return nil, errLarge
	}
	return &canvas{w: w, h: h, cells: make([]cell, w*h)}, nil
}

func (c *canvas) at(x, y int) *cell {
	if x < 0 || y < 0 || x >= c.w || y >= c.h {
		c.bad = true
		return &cell{}
	}
	return &c.cells[y*c.w+x]
}

// line adds sides to the line of an owner in one cell.
func (c *canvas) line(x, y int, l line) {
	cell := c.at(x, y)
	for i := range cell.lines {
		o := &cell.lines[i]
		if o.to == 0 {
			*o = l
			return
		}
		if o.owner == l.owner {
			if o.to |= l.to; o.sty != l.sty {
				o.sty = solid
			}
			return
		}
	}
	c.bad = true
}

// join adds sides to the line that is already there, as where an arrow leaves
// the edge of a box.
func (c *canvas) join(x, y int, to dirs) {
	l := &c.at(x, y).lines[0]
	if l.to == 0 {
		c.bad = true
	}
	l.to |= to
}

func (c *canvas) clear(x, y, w, h int) {
	for j := y; j < y+h; j++ {
		for i := x; i < x+w; i++ {
			*c.at(i, j) = cell{}
		}
	}
}

// text writes one line. It must not touch other text.
func (c *canvas) text(x, y int, s string) {
	for _, cl := range term.Clusters(s, 0) {
		for i := range cl.Width {
			cell := c.at(x+i, y)
			if cell.text != "" || cell.rest {
				c.bad = true
			}
			if i == 0 {
				cell.text, cell.kind = cl.Text, Text
			} else {
				cell.rest = true
			}
		}
		x += cl.Width
	}
}

// mark writes one character that belongs to a line, such as an arrow head.
func (c *canvas) mark(x, y int, s string) {
	cell := c.at(x, y)
	if cell.text != "" || cell.rest {
		c.bad = true
	}
	cell.text, cell.kind = s, Line
}

// box draws a frame.
func (c *canvas) box(x, y, w, h int, l line) {
	for i := x + 1; i < x+w-1; i++ {
		l.to = left | right
		c.line(i, y, l)
		c.line(i, y+h-1, l)
	}
	for j := y + 1; j < y+h-1; j++ {
		l.to = up | down
		c.line(x, j, l)
		c.line(x+w-1, j, l)
	}
	for _, k := range []struct {
		x, y int
		to   dirs
	}{{x, y, down | right}, {x + w - 1, y, down | left}, {x, y + h - 1, up | right}, {x + w - 1, y + h - 1, up | left}} {
		l.to = k.to
		c.line(k.x, k.y, l)
	}
}

// glyph returns what the lines of a cell look like. Where two cross, the
// vertical one is drawn, and the other seems to pass below it: a ┼ would say
// that they are joined. Only the edge of a frame is drawn as ┼, as it leads
// nowhere and a gap in it looks broken.
func (c *canvas) glyph(cell *cell) string {
	a, b := cell.lines[0], cell.lines[1]
	if b.to != 0 {
		if a.to == left|right {
			a, b = b, a
		}
		if a.to != up|down || b.to != left|right {
			c.bad = true
			return "?"
		}
		if b.grid {
			return glyphs[a.sty][up|down|left|right]
		}
	}
	g := glyphs[a.sty][a.to]
	if r, ok := rounded[g]; ok && a.round {
		return r
	}
	return g
}

// rows returns the drawing without blanks at the end of its rows. It reports
// false if a line could be misread.
func (c *canvas) rows() ([][]Span, bool) {
	out := make([][]Span, c.h)
	for y := range out {
		var row []Span
		var b strings.Builder
		kind, w, gap := Text, 0, 0
		flush := func() {
			if b.Len() > 0 {
				row = append(row, Span{b.String(), w, kind})
				b.Reset()
				w = 0
			}
		}
		for x := range c.w {
			cell := &c.cells[y*c.w+x]
			if cell.rest {
				continue
			}
			s, k := cell.text, cell.kind
			if s == "" && cell.lines[0].to != 0 {
				s, k = c.glyph(cell), Line
			}
			if s == "" || s == " " {
				gap++
				continue
			}
			if k != kind {
				flush()
				kind = k
			}
			b.WriteString(strings.Repeat(" ", gap))
			b.WriteString(s)
			w += gap + 1
			for i := x + 1; i < c.w && c.cells[y*c.w+i].rest; i++ {
				w++
			}
			gap = 0
		}
		flush()
		out[y] = row
	}
	return out, !c.bad
}

// span makes a span of a single line of raw text.
func (c *canvas) span(s string, kind Kind) Span {
	var b strings.Builder
	w := 0
	for _, cl := range term.Clusters(s, 0) {
		b.WriteString(cl.Text)
		w += cl.Width
	}
	return Span{b.String(), w, kind}
}
