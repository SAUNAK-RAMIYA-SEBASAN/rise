package preview

import (
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
)

const (
	minColumn = 3 // a column never shrinks below this, or its own width
	unwrapped = 1 << 30

	// Pictures narrower than this because of their column go below the table.
	minPicture = 30
	minCaption = 24 // the words below a picture may be wider than it up to this
	// Images after so many in one table stay text.
	maxTablePics = 50
)

type cell struct {
	runs  []run
	parts []imagePart // instead of runs, if it shows pictures
	width int         // cells needed without wrapping
	align east.Alignment
}

type tableRow struct {
	cells []cell
	line  int32
}

func (tr *tableRow) dropClusters() {
	for _, c := range tr.cells {
		dropClusters(c.runs)
		for _, p := range c.parts {
			dropClusters(p.runs)
		}
	}
}

func dropClusters(runs []run) {
	for i := range runs {
		if x := &runs[i]; x.clusters != nil {
			x.clusters, x.wide = nil, true
		}
	}
}

func (r *layout) table(n *east.Table, width int, line int32) []row {
	var rows []tableRow
	held := r.held
	defer r.gather()()
	left, shown := 0, false // pictures
	if r.source != nil {
		left = maxTablePics
	}
	want := int32(1)
	if c := n.FirstChild(); c != nil {
		cols := 0
		for tc := c.FirstChild(); tc != nil; tc = tc.NextSibling() {
			cols++
		}
		want = int32(max(width/max(cols, 1), 1))
	}
	for c := n.FirstChild(); c != nil && !r.stopped(); c = n.FirstChild() {
		sty := style(0)
		if len(rows) == 0 {
			sty = sStrong
		} else {
			line = r.lineOf(c, line)
		}
		tr := tableRow{line: line}
		for tc := c.FirstChild(); tc != nil; tc = tc.NextSibling() {
			if left > 0 {
				before := len(r.pics)
				if parts, ok := r.images(tc, line, left, want); ok {
					c := r.imageCell(tc, parts, line)
					for _, p := range c.parts {
						if p.pic != nil {
							left, shown = left-1, true
						}
					}
					left -= len(r.pics) - before
					tr.cells = append(tr.cells, c)
					continue
				}
			}
			tr.cells = append(tr.cells, r.cell(tc, sty, line))
		}
		if len(rows) > 0 {
			// The header stays as it is, since a list repeats it. The clusters
			// of all other cells would take most of the memory.
			tr.dropClusters()
			r.held = held
		} else {
			held = r.held
		}
		rows = append(rows, tr)
		n.RemoveChild(n, c) // frees the nodes, which take more than our cells
	}
	if len(rows) == 0 || len(rows[0].cells) == 0 {
		return nil
	}
	widths, ok := r.columns(rows, width)
	if shown && !(ok && r.picturesFit(rows, widths)) {
		below := r.numberPictures(rows)
		widths, ok = r.columns(rows, width)
		return append(r.tableRows(rows, widths, ok, width), r.picturesBelow(below, min(width, r.width))...)
	}
	return r.tableRows(rows, widths, ok, width)
}

// columns returns the width of each column. It is false if they do not fit.
func (r *layout) columns(rows []tableRow, width int) ([]int, bool) {
	cols := len(rows[0].cells)
	widths := make([]int, cols)
	for _, tr := range rows {
		for i, c := range tr.cells[:min(cols, len(tr.cells))] {
			widths[i] = max(widths[i], c.width, 1)
		}
	}
	return widths, shrink(widths, width-3*(cols-1))
}

// imageCell makes a cell from parts.
func (r *layout) imageCell(n ast.Node, parts []imagePart, line int32) cell {
	var c cell
	if tc, ok := n.(*east.TableCell); ok {
		c.align = tc.Alignment
	}
	if len(parts) == 1 && parts[0].pic == nil {
		c.runs = parts[0].runs
		c.width = r.measure(c.runs, line)
		return c
	}
	c.parts = parts
	for i := range parts {
		p := &parts[i]
		p.line = line
		p.width = r.measure(p.runs, line)
		if p.pic == nil {
			c.width = max(c.width, p.width)
			continue
		}
		cols, _ := r.source.Cells(&p.pic.known, r.full)
		c.width = max(c.width, cols, min(p.width, minCaption))
	}
	return c
}

// picturesFit reports whether the columns are wide enough for the pictures.
func (r *layout) picturesFit(rows []tableRow, widths []int) bool {
	for _, tr := range rows {
		for i, c := range tr.cells[:min(len(widths), len(tr.cells))] {
			for _, p := range c.parts {
				if p.pic == nil {
					continue
				}
				if cols, _ := r.source.Cells(&p.pic.known, r.full); widths[i] < min(cols, minPicture) {
					return false
				}
			}
		}
	}
	return true
}

// numberPictures puts a number in the place of each picture, and returns them.
func (r *layout) numberPictures(rows []tableRow) []imagePart {
	var out []imagePart
	for _, tr := range rows {
		for i := range tr.cells {
			c := &tr.cells[i]
			for _, p := range c.parts {
				if len(c.runs) > 0 {
					c.runs = append(c.runs, run{text: " ", line: tr.line})
				}
				if p.pic == nil {
					c.runs = append(c.runs, p.runs...)
					continue
				}
				number := run{text: "[" + strconv.Itoa(len(out)+1) + "]", sty: sAccent, line: tr.line}
				c.runs = append(c.runs, number)
				number.text += " "
				p.runs = append([]run{number}, p.runs...)
				out = append(out, p)
			}
			if c.parts != nil {
				c.parts = nil
				c.width = r.measure(c.runs, tr.line)
			}
		}
	}
	return out
}

func (r *layout) picturesBelow(parts []imagePart, width int) []row {
	var out []row
	for _, p := range parts {
		if r.spent() {
			break
		}
		r.chargeRow()
		out = append(out, row{line: p.line})
		rows := r.picture(p, width)
		p.pic.want = p.pic.cols
		r.pics = append(r.pics, *p.pic)
		rows[0].pic, rows[0].pics = int32(len(r.pics)), 1
		out = append(append(out, rows...), r.wrapRuns(p.runs, width)...)
	}
	for i := range out {
		out[i].num = false // the rows of the table have these numbers
	}
	return out
}

func (r *layout) tableRows(rows []tableRow, widths []int, fit bool, width int) []row {
	if !fit {
		return r.tableAsList(rows, width)
	}
	var out []row
	for i, tr := range rows {
		if r.spent() {
			break
		}
		out = append(out, r.tableRow(tr, widths)...)
		if i == 0 {
			var b strings.Builder
			for j, w := range widths {
				if j > 0 {
					b.WriteString("─┼─")
				}
				b.WriteString(strings.Repeat("─", w))
			}
			s := plainSpan(b.String(), sRule)
			out = append(out, row{spans: []span{s}, w: s.w, line: tr.line + 1})
		}
	}
	return out
}

func (r *layout) cell(n ast.Node, sty style, line int32) cell {
	c := cell{runs: r.inline(n, sty, line)}
	if tc, ok := n.(*east.TableCell); ok {
		c.align = tc.Alignment
	}
	c.width = r.measure(c.runs, line)
	return c
}

// measure returns the cells that the runs of a table row need without
// wrapping, and sets their line.
func (r *layout) measure(runs []run, line int32) (width int) {
	for i := range runs {
		runs[i].line = line
	}
	before := r.cost
	for _, row := range r.wrapRuns(runs, unwrapped) {
		width = max(width, int(row.w))
	}
	r.refund(before)
	return width
}

// cellRows lays out a cell. The pictures in it are added to pics.
func (r *layout) cellRows(c cell, width int, pics []pic) ([]row, []pic) {
	if c.parts == nil {
		return r.wrapRuns(c.runs, width), pics
	}
	var out []row
	for _, p := range c.parts {
		caption := width
		if p.pic != nil {
			off := len(out)
			out = append(out, r.picture(p, width)...)
			q := *p.pic
			q.off, q.want = int32(off), q.cols
			pics = append(pics, q)
			caption = min(width, max(int(q.cols), minCaption))
		}
		out = append(out, r.wrapRuns(p.runs, caption)...)
	}
	return out, pics
}

// shrink lowers the widest columns until all fit into avail cells. It reports
// false, and changes nothing, when they cannot.
func shrink(widths []int, avail int) bool {
	total, least, widest := 0, 0, 0
	for _, w := range widths {
		total += w
		least += min(w, minColumn)
		widest = max(widest, w)
	}
	if total <= avail {
		return true
	}
	if least > avail {
		return false
	}
	capped := func(limit int) (sum int) {
		for _, w := range widths {
			sum += min(w, limit)
		}
		return sum
	}
	lo, hi := minColumn, widest // capped(lo) fits, capped(hi) does not
	for hi-lo > 1 {
		if mid := (lo + hi) / 2; capped(mid) <= avail {
			lo = mid
		} else {
			hi = mid
		}
	}
	left := avail - capped(lo)
	for i, w := range widths {
		if w <= lo {
			continue
		}
		widths[i] = lo
		if left > 0 {
			widths[i]++
			left--
		}
	}
	return true
}

func (r *layout) tableRow(tr tableRow, widths []int) []row {
	cells := make([][]row, len(widths))
	height := 1
	before := r.cost
	var pics []pic
	from := make([]int, len(widths)+1) // the pictures of each column
	for i := range widths {
		if i < len(tr.cells) {
			cells[i], pics = r.cellRows(tr.cells[i], widths[i], pics)
			height = max(height, len(cells[i]))
		}
		from[i+1] = len(pics)
	}
	r.refund(before) // the spans are counted again below
	var out []row
	for y := range height {
		if y > 0 && r.spent() {
			break
		}
		r.chargeRow()
		o := row{line: tr.line, num: y == 0}
		add := func(s span) {
			if s.w > 0 {
				r.charge(spanCost)
				o.spans = append(o.spans, s)
				o.w += s.w
			}
		}
		for i, w := range widths {
			if i > 0 {
				add(plainSpan(" │ ", sRule))
			}
			var c row
			if y < len(cells[i]) {
				c = cells[i][y]
			}
			free := max(w-int(c.w), 0)
			before := 0
			if i < len(tr.cells) {
				switch tr.cells[i].align {
				case east.AlignRight:
					before = free
				case east.AlignCenter:
					before = free / 2
				}
			}
			add(spaces(before))
			r.charge(spanCost * len(c.spans))
			o.spans = append(o.spans, c.spans...)
			o.w += c.w
			for k := from[i]; k < from[i+1]; k++ {
				if p := &pics[k]; int(p.off) == y {
					p.after = -o.w // completed below
				}
			}
			if i < len(widths)-1 {
				add(spaces(free - before))
			}
		}
		for k := range pics {
			if int(pics[k].off) == y {
				pics[k].after += o.w
			}
		}
		out = append(out, o)
	}
	if len(pics) > 0 {
		out[0].pic, out[0].pics = int32(len(r.pics)+1), uint16(len(pics))
		r.pics = append(r.pics, pics...)
	}
	return out
}

// tableAsList is for tables with too many columns for the width: one
// "header: value" entry per cell, and a blank row between table rows.
func (r *layout) tableAsList(rows []tableRow, width int) []row {
	head := rows[0]
	if len(rows) == 1 {
		var out []row
		for _, c := range head.cells {
			out = append(out, r.wrapRuns(c.runs, width)...)
		}
		return out
	}
	var out []row
	for i, tr := range rows[1:] {
		if r.spent() {
			break
		}
		if i > 0 {
			r.chargeRow()
			out = append(out, row{line: tr.line})
		}
		for j, c := range tr.cells {
			if r.spent() {
				break
			}
			var runs []run
			if j < len(head.cells) {
				runs = append(runs, head.cells[j].runs...)
			}
			for k := range runs {
				runs[k].line = tr.line
			}
			runs = append(runs, run{text: ": ", sty: sStrong, line: tr.line})
			out = append(out, r.wrapRuns(append(runs, c.runs...), width)...)
		}
	}
	return out
}
