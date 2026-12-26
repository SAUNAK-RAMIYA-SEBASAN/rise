package preview

import (
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
)

const (
	minColumn = 3 // a column never shrinks below this, or its own width
	unwrapped = 1 << 30
)

type cell struct {
	runs  []run
	width int // cells needed without wrapping
	align east.Alignment
}

type tableRow struct {
	cells []cell
	line  int32
}

func (tr *tableRow) dropClusters() {
	for _, c := range tr.cells {
		for i := range c.runs {
			if x := &c.runs[i]; x.clusters != nil {
				x.clusters, x.wide = nil, true
			}
		}
	}
}

func (r *layout) table(n *east.Table, width int, line int32) []row {
	var rows []tableRow
	held := r.held
	defer r.gather()()
	for c := n.FirstChild(); c != nil && !r.stopped(); c = n.FirstChild() {
		sty := style(0)
		if len(rows) == 0 {
			sty = sStrong
		} else {
			line = r.lineOf(c, line)
		}
		tr := tableRow{line: line}
		for tc := c.FirstChild(); tc != nil; tc = tc.NextSibling() {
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
	cols := len(rows[0].cells)
	widths := make([]int, cols)
	for _, tr := range rows {
		for i, c := range tr.cells[:min(cols, len(tr.cells))] {
			widths[i] = max(widths[i], c.width, 1)
		}
	}
	if !shrink(widths, width-3*(cols-1)) {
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
	for i := range c.runs {
		c.runs[i].line = line
	}
	before := r.cost
	for _, row := range r.wrapRuns(c.runs, unwrapped) {
		c.width = max(c.width, int(row.w))
	}
	r.refund(before) // only measured
	return c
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
	for i := range widths {
		if i < len(tr.cells) {
			cells[i] = r.wrapRuns(tr.cells[i].runs, widths[i])
			height = max(height, len(cells[i]))
		}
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
			if i < len(widths)-1 {
				add(spaces(free - before))
			}
		}
		out = append(out, o)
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
