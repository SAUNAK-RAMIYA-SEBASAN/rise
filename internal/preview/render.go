// Package preview turns Markdown into styled terminal rows and shows them.
//
// Rendering has four stages: index.go cuts the file into parts, parse.go builds
// the goldmark tree of a part, this file lays its blocks out as rows that
// remember their source line, and preview.go draws the visible rows. Only parts
// near the screen go past the first stage; document.go decides which. All text
// becomes safe to draw in wrap.go (safeText), the only way from the source into
// a span.
package preview

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/mermaid"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/picture"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// maxTextWidth is where text stops growing and is centered instead, unless
// Options says otherwise. Tables and code may use the full width.
const maxTextWidth = 100

// The output budget. A few bytes of Markdown can ask for a lot of output, such
// as a table header that is repeated for every row, and running out of memory
// ends the program. Costs are estimates of the memory a document keeps. The
// budget grows with the file, so that plain text of any kind stays far from it.
const (
	budgetBase    = 40 << 20
	budgetPerByte = 96
	budgetMost    = 256 << 20
	rowCost       = 56
	spanCost      = 32
	clusterCost   = 40 // per byte of text that is not all ASCII
)

const stopNote = "[Preview stops here: showing the rest would take too much memory]"

// Options says how to render a document.
type Options struct {
	Width     int // from Preview.ContentWidth
	Theme     term.Theme
	MaxText   int             // widest text column; 0 means 100
	Highlight bool            // color code blocks
	NoColor   bool            // the terminal shows no colors, so that other cues are needed
	Pictures  *picture.Source // nil shows the text of images only
}

// link is anything that can be focused and clicked.
type link struct {
	url string
	act action
	pos int32 // for the other actions, a position in the file
	row int32 // first row that shows it, relative to the block
}

type action uint8

const (
	actOpen action = iota
	actTick        // the check box at pos
	actCopy        // the code that starts at pos
)

func (l *link) same(o *link) bool { return l.url == o.url && l.act == o.act }

// pic is an image that is not part of a line of text.
type pic struct {
	target     string
	known      picture.Picture // what the layout is based on, without the pixels
	loaded     bool            // false if nothing was known
	cols, rows int32           // 0 if it is shown as text
	row        int32           // its first row, relative to the block
	off        int32           // the same, relative to the row that refers to it
	after      int32           // cells of its first row that come after it
	want       int32           // how wide to load it, in cells; 0 for as wide as the view
}

// block is one rendered top-level block, or some items of a long list.
type block struct {
	rows  []row
	links []link
	langs []string // languages of the code blocks to color
	pics  []pic    // the images that stand on their own
	left  int32    // cells before the block, to center it
	peak  int      // the most it took of the output budget
}

// finish drops links that ended up with nothing to show, numbers the rest in
// reading order, and records the row each one starts on.
func (b *block) finish(urls []link) {
	if len(urls) == 0 {
		return
	}
	ids := make([]int32, len(urls)+1)
	for y, r := range b.rows {
		for i, s := range r.spans {
			if s.link == 0 {
				continue
			}
			if ids[s.link] == 0 {
				l := urls[s.link-1]
				l.row = int32(y)
				b.links = append(b.links, l)
				ids[s.link] = int32(len(b.links))
			}
			r.spans[i].link = ids[s.link]
		}
	}
}

// layout renders blocks. Its rows carry lines relative to base.
type layout struct {
	ctx   context.Context
	calls int
	src   []byte
	lines *lineIndex
	full  int  // cells available to tables and code
	width int  // cells available to text
	min   int  // indentation stops when less than this would remain
	plain bool // printed, so there is nothing to click
	marks bool // show ~~ and ==, since nothing else tells
	ticks bool // show the backticks of code
	color bool // color code blocks

	digits int // width of the numbers of the next list, if known

	base   int             // line where the current top-level block starts
	first  int             // line of the file where src starts
	start  int             // where src starts in the file
	links  []link          // in the current top-level block
	langs  []string        // see block
	pics   []pic           // see block
	source *picture.Source // where pictures come from; nil for text only
	rule   string          // the last horizontal rule drawn, since many are the same

	// The output budget; see budgetBase.
	limit, cost int
	held        int // needed only until the current top-level block is done
	peak        int // the most that cost and held have been together
	need        int // like peak, for gathering text
	from, until int // the budget that gathering started at and may reach
	short       bool
	drawn       int // work spent on diagrams in the current section
	hung        int // spans that containers will put before each row
}

func (r *layout) charge(n int) {
	r.cost += n
	r.peak = max(r.peak, r.cost+r.held)
}

func (r *layout) chargeRow() { r.charge(rowCost + r.hung*spanCost) }

// passing notes n that are needed for a moment only.
func (r *layout) passing(n int) { r.peak = max(r.peak, r.cost+r.held+n) }

// refund takes back what was charged for output that is not kept.
func (r *layout) refund(before int) { r.cost = before }

// spent reports whether the budget was exceeded. From then on the layout
// functions return early with what they have.
func (r *layout) spent() bool { return r.peak > r.limit }

// gather starts collecting the text of one paragraph or table, before any of
// it is laid out. That may take only half of the budget that is left, so that
// the start of the text can still be shown. It returns a function to end it.
func (r *layout) gather() func() {
	if r.until > 0 {
		return func() {} // part of a table
	}
	r.from = r.cost + r.held
	r.until = r.from + (r.limit-r.from)/2
	return func() { r.until = 0 }
}

// room reports whether n more may be used while gathering.
func (r *layout) room(n int) bool {
	used := r.cost + r.held + n
	if used > r.until {
		r.short = true
		return false
	}
	r.need = max(r.need, 2*used-r.from)
	return true
}

// stopped reports whether nothing should follow what was gathered so far.
func (r *layout) stopped() bool { return r.short || r.spent() }

func (r *layout) tick() {
	r.calls++
	if r.calls&255 == 0 {
		if err := r.ctx.Err(); err != nil {
			panic(canceled{err})
		}
	}
}

func (r *layout) lineAt(pos int) int32 { return int32(max(r.lines.at(pos)-r.base, 0)) }

func (r *layout) lineOf(n ast.Node, fallback int32) int32 {
	if pos := nodeStart(n); pos >= 0 {
		return r.lineAt(pos)
	}
	return fallback
}

// top renders a top-level block and decides where it sits horizontally.
func (r *layout) top(n ast.Node, line, margin int) *block {
	r.base, r.links, r.langs, r.pics = line, nil, nil, nil
	before := r.cost
	r.held, r.peak, r.need = 0, before, before
	b := &block{left: int32(margin)}
	switch n.Kind() {
	case east.KindTable, ast.KindCodeBlock, ast.KindFencedCodeBlock:
		b.rows = r.block(n, r.full, 0)
		widest := 0
		for _, row := range b.rows {
			widest = max(widest, int(row.w))
		}
		if widest > r.width {
			b.left = int32((r.full - widest) / 2)
		}
	default:
		b.rows = r.block(n, r.width, 0)
	}
	b.langs, b.pics = r.langs, r.pics
	if len(b.pics) > 0 {
		placed := make([]bool, len(b.pics))
		for y, row := range b.rows {
			for i := int(row.pic); i < int(row.pic)+int(row.pics); i++ {
				p := &b.pics[i-1]
				p.row = int32(y) + p.off
				placed[i-1] = int(p.row+p.rows) <= len(b.rows)
			}
		}
		for i := range b.pics {
			if !placed[i] { // cut off when the budget was used up
				b.pics[i].rows = 0
			}
		}
	}
	b.finish(r.links)
	b.peak = max(r.peak, r.need) - before
	return b
}

// blocks renders the children of a container, one blank row apart if loose.
func (r *layout) blocks(parent ast.Node, width int, tight bool, depth int) []row {
	var out []row
	for c := parent.FirstChild(); c != nil && !r.stopped(); c = c.NextSibling() {
		rows := r.block(c, width, depth)
		if len(rows) == 0 {
			continue
		}
		if out == nil {
			out = rows
			continue
		}
		if !tight {
			r.chargeRow()
			out = append(out, row{line: rows[0].line})
		}
		out = append(out, rows...)
	}
	return out
}

func (r *layout) block(n ast.Node, width, depth int) []row {
	r.tick()
	line := r.lineOf(n, 0)
	switch n := n.(type) {
	case *ast.Heading:
		return r.heading(n, width, line)
	case *ast.ThematicBreak:
		if len(r.rule) != width*len("─") {
			r.rule = strings.Repeat("─", width)
			r.charge(len(r.rule))
		}
		r.charge(rowCost + spanCost)
		s := plainSpan(r.rule, sRule)
		return []row{{spans: []span{s}, w: s.w, line: line, num: true}}
	case *ast.FencedCodeBlock:
		why := ""
		if strings.EqualFold(string(n.Language(r.src)), "mermaid") {
			var rows []row
			if rows, why = r.diagram(n.Lines(), width, line); why == "" {
				return rows
			}
		}
		rows := r.code(n.Lines(), string(n.Language(r.src)), width, line, n.Lines().Len() > 0 && !r.plain)
		if why != "" && !r.spent() {
			note, cl := safeText("Not drawn: " + why)
			more := r.wrapRuns([]run{{text: note, clusters: cl, sty: sMuted, line: line}}, width)
			for i := range more {
				more[i].num = false
				more[i].line = rows[len(rows)-1].line
			}
			rows = append(rows, more...)
		}
		return rows
	case *ast.CodeBlock:
		return r.code(n.Lines(), "", width, line, false)
	case *ast.HTMLBlock:
		rows := r.verbatim(n.Lines(), width, sMuted)
		if n.HasClosure() {
			segs := text.NewSegments()
			segs.Append(n.ClosureLine)
			rows = append(rows, r.verbatim(segs, width, sMuted)...)
		}
		return rows
	case *sourceBlock:
		return r.verbatim(n.Lines(), width, 0)
	case *mathBlock:
		return r.mathBlock(n, width, line)
	case *ast.Blockquote:
		if width-2 < r.min {
			return r.blocks(n, width, false, depth+1)
		}
		bar := []span{plainSpan("▌ ", sQuote)}
		r.hung++
		rows := r.blocks(n, width-2, false, depth+1)
		r.hung--
		if len(rows) == 0 {
			rows = []row{{line: line, num: true}}
		}
		return prefix(rows, bar, bar)
	case *ast.List:
		return r.list(n, width, depth)
	case *east.Table:
		return r.table(n, width, line)
	case *east.DefinitionList:
		return r.definitions(n, width, depth)
	case *east.Footnote:
		return r.hang("["+strconv.Itoa(n.Index)+"] ", width, line, func(w int) []row {
			return r.blocks(n, w, false, depth+1)
		})
	case *ast.LinkReferenceDefinition, *noteMark, *east.FootnoteList:
		return nil // definitions show nothing where they are
	}
	if c := n.FirstChild(); c != nil && c.Type() == ast.TypeBlock {
		return r.blocks(n, width, false, depth+1)
	}
	if rows, ok := r.pictures(n, width, line); ok {
		return rows
	}
	return r.wrapRuns(r.inline(n, 0, line), width)
}

// hang puts a marker before content that is indented to line up after it.
// Without room for that, the content keeps the full width.
func (r *layout) hang(marker string, width int, line int32, content func(width int) []row) []row {
	return r.hangSpans([]span{plainSpan(marker, sAccent)}, width, line, content)
}

func (r *layout) hangSpans(m []span, width int, line int32, content func(width int) []row) []row {
	mw, marker := 0, ""
	for _, s := range m {
		mw += int(s.w)
		marker += s.text
	}
	if width-mw >= r.min {
		r.hung++
		rows := content(width - mw)
		r.hung--
		if len(rows) == 0 {
			rows = []row{{line: line, num: true}}
		}
		return prefix(rows, m, []span{spaces(mw)})
	}
	rows := content(width)
	if len(rows) > 0 && int(rows[0].w)+mw <= width {
		return append(prefix(rows[:1:1], m, nil), rows[1:]...)
	}
	return append(r.hardWrap(strings.TrimRight(marker, " "), width, sAccent, line), rows...)
}

// heading tells the levels apart by a line below or by italics, since a
// terminal has one size of letters and color alone is not enough.
func (r *layout) heading(n *ast.Heading, width int, line int32) []row {
	sty := sHeading
	if n.Level > 4 {
		sty |= sEmphasis
	}
	rows := r.wrapRuns(r.inline(n, sty, line), width)
	if len(rows) == 0 || n.Level > 3 {
		return rows
	}
	widest := int32(1)
	for _, row := range rows {
		widest = max(widest, row.w)
	}
	under := [...]string{"═", "─", "┄"}[n.Level-1]
	s := plainSpan(strings.Repeat(under, min(int(widest), width)), sHeading)
	return append(rows, row{spans: []span{s}, w: s.w, line: rows[len(rows)-1].line})
}

// verbatim shows source lines as they are.
func (r *layout) verbatim(lines *text.Segments, width int, sty style) []row {
	var out []row
	for i := range lines.Len() {
		if r.spent() {
			break
		}
		seg := lines.At(i)
		out = append(out, r.hardWrap(lineText(seg.Value(r.src)), width, sty, r.lineAt(seg.Start))...)
	}
	return out
}

func lineText(b []byte) string {
	b = bytes.TrimSuffix(b, []byte("\n"))
	return string(bytes.TrimSuffix(b, []byte("\r")))
}

// maxDiagrams is how much work the diagrams of one section may take. All of
// them are laid out at once.
const maxDiagrams = 3 * mermaid.MaxWork

// diagram draws a Mermaid diagram, or says why it is shown as its source.
func (r *layout) diagram(lines *text.Segments, width int, line int32) (out []row, why string) {
	left := maxDiagrams - r.drawn
	if left <= 0 {
		return nil, "there are too many large diagrams in this part"
	}
	pic, err := mermaid.Draw(string(lines.Value(r.src)), width, &left)
	r.drawn = maxDiagrams - left
	if err != nil {
		why = err.Error()
		if e, ok := err.(*mermaid.Error); ok && e.Line >= 0 && e.Line < lines.Len() {
			why += fmt.Sprintf(" (line %d)", r.first+r.base+int(r.lineAt(lines.At(e.Line).Start))+1)
		}
		return nil, why
	}
	for i, spans := range pic {
		if r.spent() {
			break
		}
		r.chargeRow()
		o := row{line: line, num: i == 0}
		for _, s := range spans {
			r.charge(spanCost + len(s.Text))
			sty := style(0)
			switch s.Kind {
			case mermaid.Line:
				sty = sMuted
			case mermaid.Title:
				sty = sStrong
			}
			o.spans = append(o.spans, span{text: s.Text, w: int32(s.Width), sty: sty})
			o.w += int32(s.Width)
		}
		out = append(out, o)
	}
	return out, ""
}

// code draws a frame open on the right, so that code is recognizable without
// color. A dotted edge marks rows that continue a long line.
func (r *layout) code(lines *text.Segments, label string, width int, line int32, canCopy bool) []row {
	framed := width-2 >= r.min
	var out []row
	id := int32(0)
	if r.color {
		if lang := language(label); lang != "" {
			r.langs = append(r.langs, lang)
			id = int32(len(r.langs))
		}
	}
	colored := func(rows []row) []row {
		for i := range rows {
			rows[i].code = id
		}
		return rows
	}
	if label != "" || framed {
		top := label
		if framed {
			top = strings.TrimRight("╭─ "+label, " ")
		}
		out = r.hardWrap(top, width, sMuted, line)[:1]
		out[0].num = false
		if s := plainSpan("[copy]", sLink); canCopy && int(out[0].w+1+s.w) <= width {
			s.link = r.action(actCopy, lines.At(0).Start)
			out[0].spans = append(out[0].spans, spaces(1), s)
			out[0].w += 1 + s.w
		}
	}
	if !framed {
		return append(out, colored(r.verbatim(lines, width, sCode))...)
	}
	edge := []span{plainSpan("│ ", sMuted)}
	more := []span{plainSpan("┊ ", sMuted)}
	r.hung++
	defer func() { r.hung-- }()
	for i := range lines.Len() {
		if r.spent() {
			return out
		}
		seg := lines.At(i)
		line = r.lineAt(seg.Start)
		rows := r.hardWrap(lineText(seg.Value(r.src)), width-2, sCode, line)
		out = append(out, prefix(colored(rows), edge, more)...)
	}
	return append(out, row{spans: []span{plainSpan("╰─", sMuted)}, w: 2, line: line})
}

func (r *layout) mathBlock(n *mathBlock, width int, line int32) []row {
	src := bytes.TrimSpace(n.Lines().Value(r.src))
	inner := bytes.TrimSuffix(bytes.TrimPrefix(src, dollars), dollars)
	out, ok := mathText(string(inner))
	if tall, drawn := mathRows(string(inner)); drawn && (tall.rows != nil) && (len(tall.rows) > 1 || !ok) {
		indent := min(4, width-tall.w)
		if indent >= 0 {
			var rows []row
			for i, s := range tall.rows {
				if r.spent() {
					break
				}
				o := r.hardWrap(strings.Repeat(" ", indent)+s, width, sMath, line)[0]
				o.num, o.cont = i == 0, false
				rows = append(rows, o)
			}
			return rows
		}
	}
	if !ok || out == "" {
		return r.verbatim(n.Lines(), width, sMath)
	}
	safe, cl := safeText(out)
	rows := r.wrapRuns([]run{{text: safe, clusters: cl, sty: sMath | sVerbatim, line: line}}, max(width-4, r.min))
	if width-4 >= r.min {
		rows = prefix(rows, []span{spaces(4)}, []span{spaces(4)})
	}
	return rows
}

func (r *layout) list(n *ast.List, width, depth int) []row {
	bullet := "• "
	if depth%2 == 1 {
		bullet = "◦ "
	}
	digits := r.digits
	r.digits = 0
	if digits == 0 {
		digits = len(strconv.Itoa(n.Start + max(n.ChildCount()-1, 0)))
	}
	num := n.Start
	var out []row
	for c := n.FirstChild(); c != nil && !r.stopped(); c = c.NextSibling() {
		line := r.lineOf(c, 0)
		marker := bullet
		if n.IsOrdered() {
			marker = fmt.Sprintf("%*d%c ", digits, num, n.Marker)
			num++
		}
		markers := []span{plainSpan(marker, sAccent)}
		if box := taskBox(c); box != nil {
			mark := plainSpan("[ ]", sAccent)
			if box.IsChecked {
				mark.text = "[x]"
			}
			if at := r.boxAt(c.FirstChild()); at >= 0 && !r.plain {
				mark.link = r.action(actTick, at)
			}
			markers = []span{mark, plainSpan(" ", sAccent)}
			if n.IsOrdered() {
				markers = append([]span{plainSpan(marker, sAccent)}, markers...)
			}
		}
		rows := r.hangSpans(markers, width, line, func(w int) []row {
			return r.blocks(c, w, n.IsTight, depth+1)
		})
		if !n.IsTight && len(out) > 0 {
			r.chargeRow()
			out = append(out, row{line: line})
		}
		out = append(out, rows...)
	}
	return out
}

// taskBox returns the check box that starts a list item, or nil.
func taskBox(item ast.Node) *east.TaskCheckBox {
	if c := item.FirstChild(); c != nil && c.FirstChild() != nil {
		box, _ := c.FirstChild().(*east.TaskCheckBox)
		return box
	}
	return nil
}

// boxAt returns where the check box at the start of n is, or -1.
func (r *layout) boxAt(n ast.Node) int {
	if n.Lines().Len() == 0 {
		return -1
	}
	i := n.Lines().At(0).Start
	for i < len(r.src) && (r.src[i] == ' ' || r.src[i] == '\t') {
		i++
	}
	if i+2 < len(r.src) && r.src[i] == '[' && r.src[i+2] == ']' {
		return i
	}
	return -1
}

// action adds something other than a link to an address.
func (r *layout) action(act action, pos int) int32 {
	r.charge(rowCost)
	r.links = append(r.links, link{act: act, pos: int32(r.start + pos)})
	return int32(len(r.links))
}

func (r *layout) definitions(n ast.Node, width, depth int) []row {
	var out []row
	for c := n.FirstChild(); c != nil && !r.stopped(); c = c.NextSibling() {
		line := r.lineOf(c, 0)
		desc, ok := c.(*east.DefinitionDescription)
		if !ok {
			if _, after := c.PreviousSibling().(*east.DefinitionDescription); after {
				out = append(out, row{line: line})
			}
			out = append(out, r.wrapRuns(r.inline(c, sStrong, line), width)...)
			continue
		}
		out = append(out, r.hang(": ", width, line, func(w int) []row {
			return r.blocks(desc, w, desc.IsTight, depth+1)
		})...)
	}
	return out
}

// --- inline content ---

type rawRun struct {
	start, end int
	sty        style
	link, line int32
	brk        bool
	wide       bool // not all ASCII, so it will need clusters
}

// inliner flattens inline nodes into runs over one shared buffer.
type inliner struct {
	r    *layout
	buf  []byte
	runs []rawRun
	line int32
}

func (r *layout) inline(n ast.Node, sty style, line int32) []run {
	return r.inlines(line, func(in *inliner) { in.children(n, sty, 0) })
}

func (r *layout) inlines(line int32, fill func(*inliner)) []run {
	defer r.gather()()
	in := &inliner{r: r, line: line}
	fill(in)
	all := string(in.buf)
	runs := make([]run, len(in.runs))
	for i, x := range in.runs {
		runs[i] = run{sty: x.sty, link: x.link, line: x.line, brk: x.brk}
		if !x.brk {
			runs[i].text, runs[i].clusters = safeText(all[x.start:x.end])
		}
	}
	return runs
}

// add appends raw text. Line endings and tabs become single spaces.
func (in *inliner) add(b []byte, sty style, link int32) {
	if len(b) == 0 || in.r.stopped() {
		return
	}
	var last *rawRun // the run that b continues, if any
	if n := len(in.runs); n > 0 {
		if x := &in.runs[n-1]; !x.brk && x.sty == sty && x.link == link && x.line == in.line {
			last = x
		}
	}
	extra, wide := 0, last != nil && last.wide
	if wide {
		extra = clusterCost * len(b)
	} else if bytes.ContainsFunc(b, func(r rune) bool { return r < 0x20 || r > 0x7e }) {
		wide, extra = true, clusterCost*len(b)
		if last != nil {
			extra += clusterCost * (last.end - last.start)
		}
	}
	if !in.r.room(len(b) + extra) {
		return
	}
	in.r.held += extra
	in.r.charge(len(b))
	start := len(in.buf)
	for i, c := range b {
		switch {
		case c == '\r' && i+1 < len(b) && b[i+1] == '\n':
			continue
		case c == '\n' || c == '\t':
			c = ' '
		}
		in.buf = append(in.buf, c)
	}
	if len(in.buf) == start {
		return
	}
	if last != nil {
		last.end, last.wide = len(in.buf), wide
		return
	}
	in.runs = append(in.runs, rawRun{start: start, end: len(in.buf), sty: sty, link: link, line: in.line, wide: wide})
}

func (in *inliner) str(s string, sty style, link int32) { in.add([]byte(s), sty, link) }

func (in *inliner) children(n ast.Node, sty style, link int32) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		in.node(c, sty, link)
	}
}

func (in *inliner) node(n ast.Node, sty style, link int32) {
	r := in.r
	r.tick()
	switch n := n.(type) {
	case *ast.Text:
		in.line = r.lineAt(n.Segment.Start)
		v := n.Segment.Value(r.src)
		if !n.IsRaw() {
			v = unescape(v)
		}
		in.add(v, sty, link)
		if n.HardLineBreak() {
			in.runs = append(in.runs, rawRun{line: in.line, brk: true})
		} else if n.SoftLineBreak() {
			in.str(" ", sty, link)
		}
	case *ast.String:
		in.add(n.Value, sty, link)
	case *ast.CodeSpan:
		// Without color the backticks stay, or nothing would tell that it is
		// code. They also stay around spaces, which could not be seen.
		sty |= sCode | sEmphasis | sVerbatim
		ticks := r.ticks || blankCode(n, r.src)
		if ticks {
			in.str("`", sty, link)
		}
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if t, ok := c.(*ast.Text); ok {
				in.line = r.lineAt(t.Segment.Start)
				in.add(t.Segment.Value(r.src), sty, link)
			}
		}
		if ticks {
			in.str("`", sty, link)
		}
	case *ast.Emphasis:
		if n.Level > 1 {
			sty |= sStrong
		} else {
			sty |= sEmphasis
		}
		in.children(n, sty, link)
	case *east.Strikethrough:
		in.marked(n, "~~", sty|sStrike, link)
	case *markNode:
		in.marked(n, "==", sty|sMark, link)
	case *scriptNode:
		in.str(script(string(unescape(n.seg.Value(r.src))), n.sub), sty, link)
	case *mathNode:
		src := n.seg.Value(r.src)
		if out, ok := mathText(string(src[n.delim : len(src)-n.delim])); ok && out != "" {
			in.str(out, sty|sMath|sVerbatim, link)
		} else {
			in.add(src, sty|sMath|sVerbatim, link)
		}
	case *ast.RawHTML:
		for i := range n.Segments.Len() {
			seg := n.Segments.At(i)
			in.line = r.lineAt(seg.Start)
			in.add(seg.Value(r.src), sty|sMuted|sVerbatim, link)
		}
	case *ast.Link:
		in.link(n, unescape(n.Destination), sty)
	case *ast.AutoLink:
		url := string(n.URL(r.src))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(url), "mailto:") {
			url = "mailto:" + url
		}
		// The text is the address itself, so nothing is hidden.
		r.links = append(r.links, linkTo([]byte(url)))
		in.add(n.Label(r.src), sty|sLink, int32(len(r.links)))
	case *ast.Image:
		if dest := unescape(n.Destination); platform.MediaKind(string(dest)) != "" {
			in.media(n, dest, sty, link)
			return
		}
		in.str("[image: ", sty|sAccent, link)
		in.children(n, sty|sAccent, link)
		in.str("]", sty|sAccent, link)
		dest := unescape(n.Destination)
		if link > 0 && !r.marks && isWeb(dest) && n.HasChildren() {
			return // a badge: what follows is where it leads
		}
		if len(dest) > 60 && bytes.EqualFold(dest[:5], []byte("data:")) {
			dest = append(bytes.Clone(dest[:40]), "…"...) // embedded data, not a place
		}
		if !r.marks {
			dest = shortWeb(dest)
		}
		in.target(dest, sty, link)
	case *east.FootnoteLink:
		in.str("["+strconv.Itoa(n.Index)+"]", sty|sAccent, link)
	case *east.FootnoteBacklink, *east.TaskCheckBox:
		// Backlinks are not shown; the list item draws the box.
	default:
		in.children(n, sty, link)
	}
}

func blankCode(n ast.Node, src []byte) bool {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok && len(bytes.TrimSpace(t.Segment.Value(src))) > 0 {
			return false
		}
	}
	return true
}

func isWeb(dest []byte) bool {
	s := strings.ToLower(string(dest[:min(len(dest), 8)]))
	return strings.HasPrefix(s, "http://") || s == "https://"
}

// shortWeb leaves out what comes after the name of the server in a long web
// address, so that a row of badges does not fill the screen. An address that
// could be read in two ways stays whole.
func shortWeb(dest []byte) []byte {
	const long = 40
	if len(dest) <= long || !isWeb(dest) || bytes.ContainsAny(dest, "@\\") {
		return dest
	}
	from := bytes.Index(dest, []byte("//")) + 2
	n := bytes.IndexAny(dest[from:], "/?#")
	if n <= 0 || from+n+4 >= len(dest) {
		return dest
	}
	return append(bytes.Clone(dest[:from+n]), "/…"...)
}

func (in *inliner) marked(n ast.Node, mark string, sty style, link int32) {
	if in.r.marks {
		in.str(mark, sty, link)
	}
	in.children(n, sty, link)
	if in.r.marks {
		in.str(mark, sty, link)
	}
}

// link shows the target after the text unless they are the same.
func (in *inliner) link(n ast.Node, dest []byte, sty style) {
	if in.r.stopped() || !in.r.room(len(dest)) {
		return
	}
	var id int32
	if len(dest) > 0 {
		in.r.charge(len(dest))
		in.r.links = append(in.r.links, link{url: string(dest)})
		id = int32(len(in.r.links))
	}
	start := len(in.buf)
	in.children(n, sty|sLink, id)
	if !bytes.Equal(in.buf[start:], dest) {
		if img, _ := imageIn(n); img != nil && !in.r.marks && isWeb(img.Destination) {
			dest = shortWeb(dest)
		}
		in.target(dest, sty, id)
	}
}

// media shows a video or a sound as a line that opens it in another program.
func (in *inliner) media(n ast.Node, dest []byte, sty style, id int32) {
	if in.r.stopped() || !in.r.room(len(dest)) {
		return
	}
	if id == 0 {
		in.r.charge(len(dest))
		in.r.links = append(in.r.links, link{url: string(dest)})
		id = int32(len(in.r.links))
	}
	in.str("▶ ", sty|sAccent, id)
	start := len(in.buf)
	in.children(n, sty|sLink, id)
	named := len(in.buf) > start
	if !named {
		in.add(dest, sty|sLink, id)
	}
	in.str(" · "+platform.MediaKind(string(dest)), sty|sMuted, id)
	if named {
		in.target(dest, sty, id)
	}
}

func (in *inliner) target(dest []byte, sty style, link int32) {
	in.str(" (", sty|sMuted, link)
	in.add(dest, sty|sMuted, link)
	in.str(")", sty|sMuted, link)
}
