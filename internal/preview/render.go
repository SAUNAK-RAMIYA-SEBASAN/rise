// Package preview turns Markdown into styled terminal rows and shows them.
//
// Rendering has three stages: parse.go builds the goldmark tree, this file
// lays each top-level block out as rows that remember their source line, and
// preview.go draws the visible rows. All text becomes safe to draw in wrap.go
// (safeText), the only way from the source into a span.
package preview

import (
	"bytes"
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"

	"rise/internal/term"
)

// maxTextWidth is where text stops growing and is centered instead. Tables
// and code may use the full width.
const maxTextWidth = 100

// The output budget. A few bytes of Markdown can ask for a lot of output, such
// as a table header that is repeated for every row, and running out of memory
// ends the program. Costs are estimates of the memory a document keeps. The
// budget grows with the file, so that plain text of any kind stays far from it.
const (
	budgetBase    = 40 << 20
	budgetPerByte = 96
	rowCost       = 32
	spanCost      = 32
	clusterCost   = 40 // per byte of text that is not all ASCII
)

const stopNote = "[Preview stops here: showing the rest would take too much memory]"

// Options says how to render a document.
type Options struct {
	Width int // from Preview.ContentWidth
	Theme term.Theme
}

type link struct {
	url string
	row int32 // first row that shows it, relative to the block
}

// block is one rendered top-level block. It never changes once built, and
// may be shared by several documents through the cache.
type block struct {
	rows  []row
	links []link
	left  int32 // cells before the block, to center it

	cost, peak int // of the output budget, once done and at most
}

func (b *block) size() int {
	n := 128
	for _, r := range b.rows {
		n += 40
		for _, s := range r.spans {
			n += 40 + len(s.text)
		}
	}
	for _, l := range b.links {
		n += 32 + len(l.url)
	}
	return n
}

// finish drops links that ended up with nothing to show, numbers the rest in
// reading order, and records the row each one starts on.
func (b *block) finish(urls []string) {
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
				b.links = append(b.links, link{urls[s.link-1], int32(y)})
				ids[s.link] = int32(len(b.links))
			}
			r.spans[i].link = ids[s.link]
		}
	}
}

// placed is a block at its position in a document. One blank row separates
// it from the next.
type placed struct {
	*block
	top       int // first row
	line      int // source line of the block's relative line 0
	firstLink int // number of links before this block
}

// Document is a rendered file. It never changes after Render returns it.
type Document struct {
	theme  term.Theme
	width  int
	blocks []placed
	main   int // blocks[:main] are in source order; footnotes follow
	rows   int
	links  int
}

func (d *Document) add(b *block, line int) {
	if len(b.rows) == 0 {
		return
	}
	if len(d.blocks) > 0 {
		d.rows++
	}
	d.blocks = append(d.blocks, placed{b, d.rows, line, d.links})
	d.rows += len(b.rows)
	d.links += len(b.links)
}

// Render lays out src. It has no side effects besides the cache, which may be
// nil, and stops soon after ctx ends, returning its error.
func Render(ctx context.Context, src string, opt Options, cache *Cache) (*Document, error) {
	return render(ctx, src, opt, cache, false)
}

func render(ctx context.Context, src string, opt Options, cache *Cache, plain bool) (doc *Document, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer func() {
		switch p := recover().(type) {
		case nil:
		case canceled:
			doc, err = nil, p.err
		default:
			// A panic in a tea.Cmd would end the program and lose unsaved text.
			doc, err = nil, fmt.Errorf("preview failed: %v", p)
		}
	}()

	r := &layout{ctx: ctx, full: max(opt.Width, 1), plain: plain, limit: budgetBase + budgetPerByte*len(src)}
	r.width = r.full
	if !plain {
		r.width = min(r.full, maxTextWidth)
	}
	r.min = max(1, min(16, r.width/2))
	margin := (r.full - r.width) / 2

	doc = &Document{theme: opt.Theme, width: r.full}
	start, end := splitFront(src)
	base := strings.Count(src[:end], "\n")
	if end > start {
		b := &block{left: int32(margin)}
		for i, l := range strings.Split(strings.TrimRight(src[start:end], "\r\n"), "\n") {
			l = strings.Clone(strings.TrimSuffix(l, "\r"))
			b.rows = append(b.rows, r.hardWrap(l, r.width, sMuted, int32(i))...)
		}
		doc.add(b, 0)
	}

	body := []byte(src[end:])
	r.src, r.lines = body, newLineIndex(body)
	root, pc := parse(ctx, body)
	refs := refsKey(root, pc)
	if guardOf(pc).full {
		cache = nil
	}

	at := 0 // start of the current block's first line
	var notes *east.FootnoteList
	for n := root.FirstChild(); n != nil; n = n.NextSibling() {
		r.tick()
		if list, ok := n.(*east.FootnoteList); ok {
			notes = list
			continue
		}
		if pos := nodeStart(n); pos >= 0 {
			at = max(at, r.lines.start(pos))
		}
		stop := len(body)
		for next := n.NextSibling(); next != nil; next = next.NextSibling() {
			if pos := nodeStart(next); pos >= 0 && next.Kind() != east.KindFootnoteList {
				stop = max(at, r.lines.start(pos))
				break
			}
		}
		line := r.lines.at(at)
		var k cacheKey
		if cache != nil {
			k = cache.key(r.full, n.Kind().String(), refs, body[at:stop])
			// A block that no longer fits is laid out again, to be cut short.
			if b := cache.get(k); b != nil && r.cost+b.peak <= r.limit {
				r.cost += b.cost
				doc.add(b, base+line)
				continue
			}
		}
		b := r.top(n, line, margin)
		doc.add(b, base+line)
		if r.stopped() {
			doc.addNote(ctx, r.width, margin)
			doc.main = len(doc.blocks)
			return doc, nil
		}
		if cache != nil {
			cache.put(k, b)
		}
	}
	doc.main = len(doc.blocks)

	if notes != nil {
		first := true
		for f := notes.FirstChild(); f != nil; f = f.NextSibling() {
			line := r.lines.at(max(nodeStart(f), 0))
			b := r.top(f, line, margin)
			if first {
				rule := plainSpan(strings.Repeat("─", min(20, r.width)), sRule)
				doc.add(&block{rows: []row{{spans: []span{rule}, w: rule.w}}, left: int32(margin)}, base+line)
				first = false
			}
			doc.add(b, base+line)
			if r.stopped() {
				doc.addNote(ctx, r.width, margin)
				break
			}
		}
	}
	return doc, nil
}

// addNote tells the reader that the document goes on after this point.
func (d *Document) addNote(ctx context.Context, width, margin int) {
	line := 0
	if len(d.blocks) > 0 {
		last := d.blocks[len(d.blocks)-1]
		line = last.line + int(last.rows[len(last.rows)-1].line)
	}
	r := &layout{ctx: ctx, limit: budgetBase}
	d.add(&block{rows: r.wrapRuns([]run{{text: stopNote, sty: sStrong}}, width), left: int32(margin)}, line)
}

// Plain renders src as text without escape codes or centering, for --print.
// Lines end in \n except the last. A width of 0 or less means 80.
func Plain(src string, width int) string {
	if width <= 0 {
		width = 80
	}
	doc, err := render(context.Background(), src, Options{Width: width}, nil, true)
	if err != nil {
		return term.Safe(strings.ReplaceAll(src, "\r\n", "\n"))
	}
	var b strings.Builder
	for i, p := range doc.blocks {
		if i > 0 {
			b.WriteString("\n\n")
		}
		for j, r := range p.rows {
			if j > 0 {
				b.WriteByte('\n')
			}
			b.WriteString(strings.TrimRight(r.text(), " "))
		}
	}
	return b.String()
}

// layout renders blocks. Its rows carry lines relative to base.
type layout struct {
	ctx   context.Context
	calls int
	src   []byte
	lines *lineIndex
	full  int // cells available to tables and code
	width int // cells available to text
	min   int // indentation stops when less than this would remain
	plain bool

	base  int      // line where the current top-level block starts
	links []string // targets in the current top-level block
	rule  string   // the last horizontal rule drawn, since many are the same

	// The output budget; see budgetBase.
	limit, cost int
	held        int // needed only until the current top-level block is done
	peak        int // the most that cost and held have been together
	need        int // like peak, for gathering text
	from, until int // the budget that gathering started at and may reach
	short       bool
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
	r.base, r.links = line, nil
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
	b.finish(r.links)
	b.cost, b.peak = r.cost-before, max(r.peak, r.need)-before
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
		return []row{{spans: []span{s}, w: s.w, line: line}}
	case *ast.FencedCodeBlock:
		return r.code(n.Lines(), string(n.Language(r.src)), width, line)
	case *ast.CodeBlock:
		return r.code(n.Lines(), "", width, line)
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
			rows = []row{{line: line}}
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
	case *ast.LinkReferenceDefinition:
		return nil
	}
	if c := n.FirstChild(); c != nil && c.Type() == ast.TypeBlock {
		return r.blocks(n, width, false, depth+1)
	}
	return r.wrapRuns(r.inline(n, 0, line), width)
}

// hang puts a marker before content that is indented to line up after it.
// Without room for that, the content keeps the full width.
func (r *layout) hang(marker string, width int, line int32, content func(width int) []row) []row {
	m := plainSpan(marker, sAccent)
	mw := int(m.w)
	if width-mw >= r.min {
		r.hung++
		rows := content(width - mw)
		r.hung--
		if len(rows) == 0 {
			rows = []row{{line: line}}
		}
		return prefix(rows, []span{m}, []span{spaces(mw)})
	}
	rows := content(width)
	if len(rows) > 0 && int(rows[0].w)+mw <= width {
		return append(prefix(rows[:1:1], []span{m}, nil), rows[1:]...)
	}
	return append(r.hardWrap(strings.TrimRight(marker, " "), width, sAccent, line), rows...)
}

func (r *layout) heading(n *ast.Heading, width int, line int32) []row {
	runs := r.inline(n, sHeading, line)
	if n.Level > 2 {
		mark := run{text: strings.Repeat("#", n.Level) + " ", sty: sHeading, line: line}
		runs = append([]run{mark}, runs...)
	}
	rows := r.wrapRuns(runs, width)
	if len(rows) == 0 || n.Level > 2 {
		return rows
	}
	widest := int32(1)
	for _, row := range rows {
		widest = max(widest, row.w)
	}
	under := "═"
	if n.Level == 2 {
		under = "─"
	}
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

// code draws a frame open on the right, so that code is recognizable without
// color. A dotted edge marks rows that continue a long line.
func (r *layout) code(lines *text.Segments, label string, width int, line int32) []row {
	framed := width-2 >= r.min
	var out []row
	if label != "" || framed {
		top := label
		if framed {
			top = strings.TrimRight("╭─ "+label, " ")
		}
		out = r.hardWrap(top, width, sMuted, line)[:1]
	}
	if !framed {
		return append(out, r.verbatim(lines, width, sCode)...)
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
		out = append(out, prefix(rows, edge, more)...)
	}
	return append(out, row{spans: []span{plainSpan("╰─", sMuted)}, w: 2, line: line})
}

func (r *layout) mathBlock(n *mathBlock, width int, line int32) []row {
	src := bytes.TrimSpace(n.Lines().Value(r.src))
	inner := bytes.TrimSuffix(bytes.TrimPrefix(src, dollars), dollars)
	out, ok := mathText(string(inner))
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
	digits := len(strconv.Itoa(n.Start + max(n.ChildCount()-1, 0)))
	num := n.Start
	var out []row
	for c := n.FirstChild(); c != nil && !r.stopped(); c = c.NextSibling() {
		line := r.lineOf(c, 0)
		marker := bullet
		if n.IsOrdered() {
			marker = fmt.Sprintf("%*d%c ", digits, num, n.Marker)
			num++
		}
		if box := taskBox(c); box != nil {
			if !n.IsOrdered() {
				marker = ""
			}
			if box.IsChecked {
				marker += "[x] "
			} else {
				marker += "[ ] "
			}
		}
		rows := r.hang(marker, width, line, func(w int) []row {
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
	defer r.gather()()
	in := &inliner{r: r, line: line}
	in.children(n, sty, 0)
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
		// The backticks stay, as the cue that does not depend on color.
		sty |= sCode | sVerbatim
		in.str("`", sty, link)
		for c := n.FirstChild(); c != nil; c = c.NextSibling() {
			if t, ok := c.(*ast.Text); ok {
				in.line = r.lineAt(t.Segment.Start)
				in.add(t.Segment.Value(r.src), sty, link)
			}
		}
		in.str("`", sty, link)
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
		r.links = append(r.links, url)
		in.add(n.Label(r.src), sty|sLink, int32(len(r.links)))
	case *ast.Image:
		in.str("[image: ", sty|sAccent, link)
		in.children(n, sty|sAccent, link)
		in.str("]", sty|sAccent, link)
		dest := unescape(n.Destination)
		if len(dest) > 60 && bytes.EqualFold(dest[:5], []byte("data:")) {
			dest = append(bytes.Clone(dest[:40]), "…"...) // embedded data, not a place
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

func (in *inliner) marked(n ast.Node, mark string, sty style, link int32) {
	if in.r.plain {
		in.str(mark, sty, link)
	}
	in.children(n, sty, link)
	if in.r.plain {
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
		in.r.links = append(in.r.links, string(dest))
		id = int32(len(in.r.links))
	}
	start := len(in.buf)
	in.children(n, sty|sLink, id)
	if !bytes.Equal(in.buf[start:], dest) {
		in.target(dest, sty, id)
	}
}

func (in *inliner) target(dest []byte, sty style, link int32) {
	in.str(" (", sty|sMuted, link)
	in.add(dest, sty|sMuted, link)
	in.str(")", sty|sMuted, link)
}

// rowFor returns the best row to put at the top to show a source line: the
// first row of the nearest line at or before it.
func (d *Document) rowFor(line int) int {
	i := sort.Search(d.main, func(i int) bool { return d.blocks[i].line > line }) - 1
	for j := d.main; j < len(d.blocks); j++ {
		if l := d.blocks[j].line; l <= line && (i < 0 || l > d.blocks[i].line) {
			i = j
		}
	}
	if i < 0 {
		return 0
	}
	b := d.blocks[i]
	best, at := int32(-1), 0
	for y, r := range b.rows {
		if int(r.line) <= line-b.line && r.line > best {
			best, at = r.line, y
		}
	}
	if at+1 < len(b.rows) && len(b.rows[at].spans) == 0 && b.rows[at+1].line == best {
		at++ // skip the blank row above
	}
	return b.top + at
}

// find returns the block that holds row y, and the row within it. For the
// blank row after a block, the row is len(rows).
func (d *Document) find(y int) (i, inner int) {
	i = sort.Search(len(d.blocks), func(i int) bool { return d.blocks[i].top > y }) - 1
	if i < 0 {
		return -1, 0
	}
	return i, y - d.blocks[i].top
}

// lineAt returns the source line of row y. A blank row between blocks belongs
// to the block below it.
func (d *Document) lineAt(y int) int {
	i, inner := d.find(y)
	if i < 0 {
		return 0
	}
	if inner >= len(d.blocks[i].rows) {
		if i+1 == len(d.blocks) {
			inner = len(d.blocks[i].rows) - 1
		} else {
			i, inner = i+1, 0
		}
	}
	return d.blocks[i].line + int(d.blocks[i].rows[inner].line)
}

// sameLine counts the rows from y on that show the same source line.
func (d *Document) sameLine(y int) int {
	i, inner := d.find(y)
	if i < 0 {
		return 1
	}
	rows := d.blocks[i].rows
	n := 1
	for inner+n < len(rows) && rows[inner+n].line == rows[inner].line {
		n++
	}
	return n
}
