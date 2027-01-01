package preview

import (
	"strings"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// style is a set of meanings; the widget turns it into a lipgloss style when
// a row is drawn.
type style uint32

const (
	sStrong style = 1 << iota
	sEmphasis
	sStrike
	sMark
	sLink
	sCode
	sMath
	sHeading
	sQuote
	sRule
	sAccent
	sMuted
	sVerbatim // spaces are kept as written

	// Parts of source code; see highlight.go.
	sKeyword
	sString
	sComment
	sNumber
	sFunction
	sType
)

// span is a piece of a row with one style. text is always safe to draw.
type span struct {
	text string
	w    int32
	link int32 // index into block.links plus one, or 0
	sty  style
}

// row is one screen line. line is the source line, relative to the block. num
// is set where that line starts: not on rows that continue a paragraph, a
// table row or a line of code, and not on decoration.
type row struct {
	spans []span
	w     int32
	line  int32
	code  int32 // for code to color, index into block.langs plus one
	pic   int32 // where pictures start, index of the first into block.pics plus one
	pics  uint16
	num   bool
	cont  bool // continues the source line of the row above; set by hardWrap
}

func (r row) text() string {
	var b strings.Builder
	for _, s := range r.spans {
		b.WriteString(s.text)
	}
	return b.String()
}

// run is a stretch of safe inline text with one style.
type run struct {
	text     string
	clusters []term.Cluster // nil when text is printable ASCII
	sty      style
	link     int32
	line     int32
	brk      bool // a hard line break; text is empty
	wide     bool // clusters were dropped to save memory; make them again
}

func plainASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// safeText makes one line of raw text drawable. The clusters index into the
// returned string, and are nil when it is printable ASCII.
func safeText(raw string) (string, []term.Cluster) {
	if plainASCII(raw) {
		return raw, nil
	}
	cl := term.Clusters(raw, 0)
	same := true
	for _, c := range cl {
		if c.Text != raw[c.Start:c.End] {
			same = false
			break
		}
	}
	if same {
		return raw, cl
	}
	var b strings.Builder
	for i, c := range cl {
		cl[i].Start = b.Len()
		b.WriteString(c.Text)
		cl[i].End = b.Len()
	}
	return b.String(), cl
}

type piece struct{ run, start, end, w int }

type wrapper struct {
	runs  []run
	width int
	r     *layout

	all    []span // spans of every row, sliced up at the end
	ends   []int  // end of each row in all
	rows   []row
	col    int
	line   int32
	last   piece // what the last span of the current row shows; run < 0 for none
	word   []piece
	wordW  int
	pend   piece // spaces waiting for the next word; w == 0 for none
	inited bool  // line is set for the current row
}

// wrapRuns breaks runs into rows of at most width cells, at spaces and beside
// wide characters. A character wider than the row still gets a row. It returns
// what fits in the output budget.
func (r *layout) wrapRuns(runs []run, width int) []row {
	w := &wrapper{runs: runs, width: max(width, 1), r: r}
	w.last.run = -1
	for i := range runs {
		w.add(i)
	}
	w.flush()
	if w.col > 0 {
		w.newRow()
	}
	start := 0
	for i, end := range w.ends {
		w.rows[i].spans = w.all[start:end:end]
		w.rows[i].num = i == 0
		start = end
	}
	return w.rows
}

func (w *wrapper) add(i int) {
	r := &w.runs[i]
	if r.brk {
		w.flush()
		if !w.inited {
			w.line = r.line
		}
		w.newRow()
		return
	}
	clusters := r.clusters
	if r.wide {
		clusters = term.Clusters(r.text, 0)
		w.r.passing(clusterCost * len(r.text))
	}
	if clusters == nil {
		for p := 0; p < len(r.text); {
			if r.text[p] == ' ' {
				w.space(i, p)
				p++
				continue
			}
			end := len(r.text)
			if n := strings.IndexByte(r.text[p:], ' '); n >= 0 {
				end = p + n
			}
			w.word = append(w.word, piece{i, p, end, end - p})
			w.wordW += end - p
			p = end
		}
		return
	}
	cur := piece{run: i}
	push := func() {
		if cur.w > 0 {
			w.word = append(w.word, cur)
			w.wordW += cur.w
		}
		cur.w = 0
	}
	for _, c := range clusters {
		switch {
		case c.Text == " ":
			push()
			w.space(i, c.Start)
		case c.Width > 1:
			push()
			w.flush()
			w.word = append(w.word, piece{i, c.Start, c.End, c.Width})
			w.wordW = c.Width
			w.flush()
		default:
			if cur.w == 0 {
				cur.start = c.Start
			}
			cur.end = c.End
			cur.w += c.Width
		}
	}
	push()
}

func (w *wrapper) space(run, at int) {
	w.flush()
	if p := &w.pend; w.runs[run].sty&sVerbatim != 0 && p.w > 0 && p.run == run && p.end == at {
		p.end++
		p.w++
		return
	}
	w.pend = piece{run, at, at + 1, 1}
}

// flush places the current word, on a new row if it does not fit.
func (w *wrapper) flush() {
	if len(w.word) == 0 {
		return
	}
	w.r.tick()
	if w.r.spent() {
		w.word, w.wordW = w.word[:0], 0
		return
	}
	if w.col > 0 && w.col+w.pend.w+w.wordW > w.width {
		w.newRow()
	}
	if w.col > 0 && w.pend.w > 0 {
		w.put(w.pend)
	}
	w.pend.w = 0
	fits := w.col+w.wordW <= w.width
	for _, p := range w.word {
		if fits {
			w.put(p)
		} else {
			w.split(p)
		}
	}
	w.word, w.wordW = w.word[:0], 0
}

func (w *wrapper) split(p piece) {
	r := &w.runs[p.run]
	if r.clusters == nil && !r.wide {
		for p.start < p.end && !w.r.spent() {
			if w.col >= w.width {
				w.newRow()
			}
			n := min(w.width-w.col, p.end-p.start)
			w.put(piece{p.run, p.start, p.start + n, n})
			p.start += n
		}
		return
	}
	for _, c := range term.Clusters(r.text[p.start:p.end], 0) {
		if w.r.spent() {
			return
		}
		if w.col > 0 && w.col+c.Width > w.width {
			w.newRow()
		}
		w.put(piece{p.run, p.start + c.Start, p.start + c.End, c.Width})
	}
}

func (w *wrapper) put(p piece) {
	r := &w.runs[p.run]
	if !w.inited {
		w.line, w.inited = r.line, true
	}
	w.col += p.w
	if w.last.run == p.run && w.last.end == p.start {
		s := &w.all[len(w.all)-1]
		w.last.end = p.end
		s.text = r.text[w.last.start:p.end]
		s.w += int32(p.w)
		return
	}
	w.last = p
	w.r.charge(spanCost)
	w.all = append(w.all, span{r.text[p.start:p.end], int32(p.w), r.link, r.sty})
}

func (w *wrapper) newRow() {
	w.r.tick()
	w.r.chargeRow()
	w.rows = append(w.rows, row{w: int32(w.col), line: w.line})
	w.ends = append(w.ends, len(w.all))
	w.col, w.inited, w.last.run, w.pend.w = 0, false, -1, 0
}

// hardWrap cuts one raw source line, such as a line of code, into rows
// without changing its spaces. Tabs are expanded. It returns at least one row,
// and then what fits in the output budget.
func (r *layout) hardWrap(raw string, width int, sty style, line int32) []row {
	width = max(width, 1)
	s, clusters := safeText(raw)
	r.charge(len(s))
	var rows []row
	emit := func(a, b, w int) {
		r.tick()
		r.chargeRow()
		o := row{line: line, w: int32(w), num: len(rows) == 0, cont: len(rows) > 0}
		if b > a {
			r.charge(spanCost)
			o.spans = []span{{text: s[a:b], w: int32(w), sty: sty}}
		}
		rows = append(rows, o)
	}
	if clusters == nil {
		for a := 0; a == 0 || a < len(s) && !r.spent(); a += width {
			b := min(a+width, len(s))
			emit(a, b, b-a)
		}
		return rows
	}
	start, w := 0, 0
	for _, c := range clusters {
		if len(rows) > 0 && r.spent() {
			return rows
		}
		// Only a tab gives a cluster of several plain cells; let it split.
		if w > 0 && w+c.Width > width {
			emit(start, c.Start, w)
			start, w = c.Start, 0
		}
		for c.Width > width && c.Text[0] == ' ' {
			emit(start, start+width, width)
			start += width
			c.Width -= width
		}
		w += c.Width
	}
	emit(start, len(s), w)
	return rows
}

// prefix puts first before the first row and rest before the others.
func prefix(rows []row, first, rest []span) []row {
	width := func(ss []span) (w int32) {
		for _, s := range ss {
			w += s.w
		}
		return w
	}
	fw, rw := width(first), width(rest)
	for i := range rows {
		if i > 0 && len(rest) == 1 && isBlank(rest[0]) && len(rows[i].spans) > 0 && isBlank(rows[i].spans[0]) {
			// One indent for all levels, instead of a copy of the row for each.
			rows[i].spans[0] = spaces(int(rw + rows[i].spans[0].w))
			rows[i].w += rw
			continue
		}
		p, w := rest, rw
		if i == 0 {
			p, w = first, fw
		}
		spans := make([]span, 0, len(p)+len(rows[i].spans))
		rows[i].spans = append(append(spans, p...), rows[i].spans...)
		rows[i].w += w
	}
	return rows
}

// plainSpan makes a span from text known to be printable and one cell per rune.
func plainSpan(s string, sty style) span {
	return span{text: s, w: int32(len([]rune(s))), sty: sty}
}

var blanks = strings.Repeat(" ", 1024)

func isBlank(s span) bool {
	return s.sty == 0 && s.link == 0 && len(s.text) <= len(blanks) && s.text == blanks[:len(s.text)]
}

func spaces(n int) span {
	n = max(n, 0)
	if n <= len(blanks) {
		return span{text: blanks[:n], w: int32(n)}
	}
	return span{text: strings.Repeat(" ", n), w: int32(n)}
}
