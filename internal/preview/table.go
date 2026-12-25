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

func (r *layout) table(n *east.Table, width int, line int32) []row {
	var rows []tableRow
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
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
		rows = append(rows, tr)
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
	for _, row := range wrapRuns(c.runs, unwrapped, r.tick) {
		c.width = max(c.width, int(row.w))
	}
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
	for i := range widths {
		if i < len(tr.cells) {
			cells[i] = wrapRuns(tr.cells[i].runs, widths[i], r.tick)
			height = max(height, len(cells[i]))
		}
	}
	out := make([]row, height)
	for y := range out {
		o := row{line: tr.line}
		add := func(s span) {
			if s.w > 0 {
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
			o.spans = append(o.spans, c.spans...)
			o.w += c.w
			if i < len(widths)-1 {
				add(spaces(free - before))
			}
		}
		out[y] = o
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
			out = append(out, wrapRuns(c.runs, width, r.tick)...)
		}
		return out
	}
	var out []row
	for i, tr := range rows[1:] {
		if i > 0 {
			out = append(out, row{line: tr.line})
		}
		for j, c := range tr.cells {
			var runs []run
			if j < len(head.cells) {
				runs = append(runs, head.cells[j].runs...)
			}
			for k := range runs {
				runs[k].line = tr.line
			}
			runs = append(runs, run{text: ": ", sty: sStrong, line: tr.line})
			out = append(out, wrapRuns(append(runs, c.runs...), width, r.tick)...)
		}
	}
	return out
}
