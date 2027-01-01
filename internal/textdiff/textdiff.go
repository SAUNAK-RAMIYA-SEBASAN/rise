// Package textdiff compares two texts line by line. Either can be hostile, so
// time and memory are limited: where two parts have too little in common to
// find out quickly, one is shown as removed and the other as added.
package textdiff

import (
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	around   = 3          // equal lines shown around a difference
	maxLines = 400_000    // between the first and the last difference, in both texts
	maxSteps = 50_000_000 // about a second
)

// Kind says in which text a line is.
type Kind uint8

const (
	Same Kind = iota
	Old
	New
	Gap // stands for equal lines that are left out
)

// Row is a line of the comparison. Its text is raw, without its line ending.
type Row struct {
	Kind     Kind
	Line     int // in the text it is from, from 0; for Same, in the new one
	Skipped  int // for a Gap, how many lines
	Text     string
	From, To int // the part of Text that differs from the line it goes with
}

// Result is a comparison.
type Result struct {
	Rows    []Row
	Changes []int // the row where each difference starts
	TooMany bool  // the texts differ in too many lines; there are no rows
	Endings bool  // lines that are the same otherwise end differently, \n or \r\n
}

// Compare lists what differs between two texts. Line endings do not count as a
// difference.
func Compare(old, new string) Result {
	var res Result
	was, is := endings(old), endings(new)
	res.Endings = was.kind*is.kind != 0 && was.kind != is.kind
	same := old == new
	old, new = strings.ReplaceAll(old, "\r\n", "\n"), strings.ReplaceAll(new, "\r\n", "\n")
	if old == new {
		res.Endings = !same
		return res
	}
	// What is the same at both ends does not need to be split into lines,
	// except for the few lines to show.
	start := commonStart(old, new)
	for i := 0; i <= around; i++ {
		start = strings.LastIndexByte(old[:max(start, 0)], '\n')
	}
	start++
	first := strings.Count(old[:start], "\n")
	old, new = old[start:], new[start:]
	end := commonEnd(old, new)
	tail := old[len(old)-end:]
	rest := 0 // lines left out at the end
	cut := 0
	for i := 0; i <= around && cut >= 0; i++ {
		if n := strings.IndexByte(tail[cut:], '\n'); n >= 0 {
			cut += n + 1
		} else {
			cut = -1
		}
	}
	if cut >= 0 {
		rest = strings.Count(tail[cut:], "\n") + 1
		old, new = old[:len(old)-len(tail)+cut-1], new[:len(new)-len(tail)+cut-1]
	}
	if strings.Count(old, "\n")+strings.Count(new, "\n")+2 > maxLines {
		res.TooMany = true
		return res
	}
	a, b := strings.Split(old, "\n"), strings.Split(new, "\n")
	d := differ{steps: maxSteps}
	d.a, d.b = number(a, b)
	d.gone, d.added = make([]bool, len(a)), make([]bool, len(b))
	size := len(a) + len(b) + 3
	d.down, d.up = make([]int32, size), make([]int32, size)
	d.compare(0, len(a), 0, len(b))
	if was.kind == mixed && is.kind == mixed {
		res.Endings = !slices.Equal(was.crlf[:first], is.crlf[:first])
		i, j := 0, 0
		for i < len(a) || j < len(b) {
			switch {
			case i < len(a) && d.gone[i]:
				i++
			case j < len(b) && d.added[j]:
				j++
			default:
				x, y := first+i, first+j
				if x < len(was.crlf) && y < len(is.crlf) && was.crlf[x] != is.crlf[y] {
					res.Endings = true
				}
				i, j = i+1, j+1
			}
		}
		tail := func(s []bool, from int) []bool { return s[min(from, len(s)):] }
		res.Endings = res.Endings || !slices.Equal(tail(was.crlf, first+len(a)), tail(is.crlf, first+len(b)))
	}
	res.rows(a, b, &d, first, rest)
	return res
}

const (
	lf = 1 + iota
	crlf
	mixed
)

// lineEnds says how lines end: kind is 0 if there is only one line. crlf has
// an entry for each line, but only if they are mixed.
type lineEnds struct {
	kind int
	crlf []bool
}

func endings(s string) lineEnds {
	all, with := strings.Count(s, "\n"), strings.Count(s, "\r\n")
	switch {
	case all == 0:
		return lineEnds{}
	case with == 0:
		return lineEnds{kind: lf}
	case with == all:
		return lineEnds{kind: crlf}
	}
	e := lineEnds{mixed, make([]bool, 0, all)}
	for i := range len(s) {
		if s[i] == '\n' {
			e.crlf = append(e.crlf, i > 0 && s[i-1] == '\r')
		}
	}
	return e
}

func commonStart(a, b string) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[i] != b[i] {
			return i
		}
	}
	return n
}

func commonEnd(a, b string) int {
	n := min(len(a), len(b))
	for i := range n {
		if a[len(a)-1-i] != b[len(b)-1-i] {
			return i
		}
	}
	return n
}

// number gives equal lines the same number, since those compare faster.
func number(a, b []string) (x, y []int32) {
	seen := make(map[string]int32, len(a))
	of := func(lines []string) []int32 {
		out := make([]int32, len(lines))
		for i, l := range lines {
			n, ok := seen[l]
			if !ok {
				n = int32(len(seen))
				seen[l] = n
			}
			out[i] = n
		}
		return out
	}
	return of(a), of(b)
}

// differ finds the shortest way from a to b after Myers, "An O(ND) Difference
// Algorithm and Its Variations", in linear space.
type differ struct {
	a, b        []int32
	gone, added []bool
	down, up    []int32
	steps       int
}

func (d *differ) compare(a0, a1, b0, b1 int) {
	for {
		for a0 < a1 && b0 < b1 && d.a[a0] == d.b[b0] {
			a0++
			b0++
		}
		for a0 < a1 && b0 < b1 && d.a[a1-1] == d.b[b1-1] {
			a1--
			b1--
		}
		if a0 == a1 || b0 == b1 {
			break
		}
		x, y, ok := d.middle(a0, a1, b0, b1)
		if !ok {
			break
		}
		// The smaller half by recursion, so that it never gets deep.
		if x-a0+y-b0 < a1-x+b1-y {
			d.compare(a0, x, b0, y)
			a0, b0 = x, y
		} else {
			d.compare(x, a1, y, b1)
			a1, b1 = x, y
		}
	}
	for i := a0; i < a1; i++ {
		d.gone[i] = true
	}
	for i := b0; i < b1; i++ {
		d.added[i] = true
	}
}

// middle returns a point in the middle of a shortest way. It gives up when the
// steps are used up. Neither end of the way is a match.
func (d *differ) middle(a0, a1, b0, b1 int) (x, y int, ok bool) {
	n, m := a1-a0, b1-b0
	delta, most := n-m, (n+m+1)/2
	// Diagonals go from -most to most; they wrap round in the slices.
	size := 2*most + 2
	down, up := d.down[:size], d.up[:size]
	at := func(k int) int {
		if k < 0 {
			k += size
		}
		return k
	}
	down[1], up[1] = 0, 0
	for c := 0; c <= most; c++ {
		if d.steps -= 2 * (c + 1); d.steps < 0 {
			return 0, 0, false
		}
		for k := -c; k <= c; k += 2 {
			var x int
			if k == -c || k != c && down[at(k-1)] < down[at(k+1)] {
				x = int(down[at(k+1)])
			} else {
				x = int(down[at(k-1)]) + 1
			}
			y := x - k
			from := x
			for x < n && y < m && d.a[a0+x] == d.b[b0+y] {
				x++
				y++
			}
			d.steps -= x - from
			down[at(k)] = int32(x)
			if back := delta - k; delta&1 != 0 && back >= -(c-1) && back <= c-1 && x+int(up[at(back)]) >= n {
				return a0 + x, b0 + y, x <= n && y <= m && y >= 0
			}
		}
		for k := -c; k <= c; k += 2 {
			var x int
			if k == -c || k != c && up[at(k-1)] < up[at(k+1)] {
				x = int(up[at(k+1)])
			} else {
				x = int(up[at(k-1)]) + 1
			}
			y := x - k
			from := x
			for x < n && y < m && d.a[a1-1-x] == d.b[b1-1-y] {
				x++
				y++
			}
			d.steps -= x - from
			up[at(k)] = int32(x)
			if forth := delta - k; delta&1 == 0 && forth >= -c && forth <= c && x+int(down[at(forth)]) >= n {
				return a1 - x, b1 - y, x <= n && y <= m && y >= 0
			}
		}
	}
	return 0, 0, false
}

// rows lists the differences with the lines around them. first is the number of
// the first line, and rest how many equal lines come after the last.
func (res *Result) rows(a, b []string, d *differ, first, rest int) {
	skipped := first // equal lines since the last one that was shown
	i, j := 0, 0
	gap := func(n int) {
		if n > 0 {
			res.Rows = append(res.Rows, Row{Kind: Gap, Skipped: n})
		}
	}
	same := func(from, to int) {
		for k := from; k < to; k++ {
			res.Rows = append(res.Rows, Row{Kind: Same, Line: first + k, Text: b[k]})
		}
	}
	for {
		start := j
		for i < len(a) && j < len(b) && !d.gone[i] && !d.added[j] {
			i++
			j++
		}
		last := i == len(a) && j == len(b)
		equal := j - start
		before, after := around, around // how many of them to show at each end
		if len(res.Changes) == 0 {
			before = 0
		}
		if last {
			after = 0
		}
		if equal <= before+after {
			if equal > 0 && before == 0 {
				gap(skipped)
				skipped = 0
			}
			same(start, j)
		} else {
			same(start, start+before)
			gap(skipped + equal - before - after)
			skipped = 0
			same(j-after, j)
		}
		if last {
			if equal > before {
				if rest > 0 { // join the two
					res.Rows[len(res.Rows)-1].Skipped += rest
				}
			} else {
				gap(rest)
			}
			return
		}
		gap(skipped)
		skipped = 0
		res.Changes = append(res.Changes, len(res.Rows))
		i0, j0 := i, j
		for i < len(a) && d.gone[i] {
			i++
		}
		for j < len(b) && d.added[j] {
			j++
		}
		at := len(res.Rows)
		for k := i0; k < i; k++ {
			res.Rows = append(res.Rows, Row{Kind: Old, Line: first + k, Text: a[k], To: len(a[k])})
		}
		for k := j0; k < j; k++ {
			res.Rows = append(res.Rows, Row{Kind: New, Line: first + k, Text: b[k], To: len(b[k])})
		}
		if i-i0 == j-j0 { // most likely the same lines, edited
			for k := range i - i0 {
				mark(&res.Rows[at+k], &res.Rows[at+i-i0+k])
			}
		}
	}
}

// mark finds the part of two lines that differs, in whole characters.
func mark(a, b *Row) {
	from := commonStart(a.Text, b.Text)
	for from > 0 && (from < len(a.Text) && !utf8.RuneStart(a.Text[from]) || from < len(b.Text) && !utf8.RuneStart(b.Text[from])) {
		from--
	}
	end := commonEnd(a.Text[from:], b.Text[from:])
	for end > 0 && !utf8.RuneStart(a.Text[len(a.Text)-end]) {
		end--
	}
	a.From, a.To = from, len(a.Text)-end
	b.From, b.To = from, len(b.Text)-end
}
