package preview

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/util"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/picture"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

const (
	// lazyLimit is the output budget of one part that is laid out while
	// scrolling. Parts that could need more are heavy, so Render did them.
	lazyLimit = 32 << 20
	// lazyTargets is how much such a part may read for broken link targets.
	lazyTargets = 5e6
	// keepParts is how many parts stay laid out besides those near the screen.
	keepParts = 24
	nearParts = 4
)

// placed is a block at its position in a part. One blank row separates it
// from the next.
type placed struct {
	*block
	top       int // first row
	line      int // source line of the block's relative line 0
	firstLink int // number of links before this block
}

// laid is the layout of one part. With a gap, it starts with a blank row that
// separates it from the part before.
type laid struct {
	blocks []placed
	gap    bool
	items  bool // it continues a list
	rows   int
	links  int
	last   int // the highest line number shown in it, or -1
}

func (l *laid) add(b *block, line int) {
	if len(b.rows) == 0 {
		return
	}
	if l.gap || len(l.blocks) > 0 {
		l.rows++
	}
	l.blocks = append(l.blocks, placed{b, l.rows, line, l.links})
	l.rows += len(b.rows)
	l.links += len(b.links)
}

// number decides which rows show a line number: each number once, and never
// a lower one after a higher one.
func (l *laid) number(last int) {
	l.last = -1
	for _, b := range l.blocks {
		for i := range b.rows {
			if r := &b.rows[i]; r.num {
				if line := b.line + int(r.line); line > last {
					last, l.last = line, line
				} else {
					r.num = false
				}
			}
		}
	}
}

// find returns the block at row y and the row within it, which is outside the
// block for the blank row before or after it.
func (l *laid) find(y int) (i, inner int) {
	i = max(sort.Search(len(l.blocks), func(i int) bool { return l.blocks[i].top > y })-1, 0)
	if len(l.blocks) == 0 {
		return -1, 0
	}
	return i, y - l.blocks[i].top
}

// row returns row y and its block, or nil for a blank row between blocks.
func (l *laid) row(y int) (*placed, *row) {
	i, inner := l.find(y)
	if i < 0 || inner < 0 || inner >= len(l.blocks[i].rows) {
		return nil, nil
	}
	return &l.blocks[i], &l.blocks[i].rows[inner]
}

// lineAt returns the source line of row y. A blank row between blocks belongs
// to the block below it.
func (l *laid) lineAt(y int) int {
	i, inner := l.find(y)
	if i < 0 {
		return 0
	}
	if inner < 0 && l.items {
		return l.blocks[0].line
	}
	if inner >= len(l.blocks[i].rows) {
		if i+1 == len(l.blocks) {
			inner = len(l.blocks[i].rows) - 1
		} else {
			i, inner = i+1, 0
		}
	}
	return l.blocks[i].line + int(l.blocks[i].rows[max(inner, 0)].line)
}

// sameLine counts the rows of one block from y on that show the same line.
func (l *laid) sameLine(y int) int {
	i, inner := l.find(y)
	if i < 0 || inner < 0 || inner >= len(l.blocks[i].rows) {
		return 1
	}
	rows := l.blocks[i].rows
	n := 1
	for inner+n < len(rows) && rows[inner+n].line == rows[inner].line {
		n++
	}
	return n
}

// rowFor returns the best row to put at the top to show a line that is in b:
// the first row of the nearest line at or before it.
func (b *placed) rowFor(line int) int {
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

type sectionKind uint8

const (
	sectionPart sectionKind = iota
	sectionFront
	sectionNotes
)

// section is a part in one document.
type section struct {
	part
	kind   sectionKind
	gap    bool
	pinned bool  // laid out by Render, and kept
	rows   int32 // an estimate until the section was laid out once
	links  int32 // -1 until then
	body   *laid
}

// Document is a file prepared for one width. Only what is near the screen is
// laid out, on demand, so after Render only one goroutine may use it.
type Document struct {
	theme     term.Theme
	ix        *index
	full      int // cells available to tables and code
	width     int // cells available to text
	plain     bool
	noColor   bool
	highlight bool
	pictures  *picture.Source
	sections  []section
	main      int   // sections[:main] are in source order; footnotes follow
	live      []int // sections that are laid out and not pinned
	painter   painter
}

// place is a row of the document.
type place struct{ sec, row int }

func (a place) before(b place) bool { return a.sec < b.sec || a.sec == b.sec && a.row < b.row }

// Render prepares src. It has no side effects besides the cache, which may be
// nil, and stops soon after ctx ends, returning its error.
func Render(ctx context.Context, src string, opt Options, cache *Cache) (*Document, error) {
	return render(ctx, src, opt, cache, partTarget, nil)
}

// render hands every part to emit if there is one, and keeps none.
func render(ctx context.Context, src string, opt Options, cache *Cache, target int, emit func(*laid)) (doc *Document, err error) {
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
	ix := cache.get(src)
	if ix == nil {
		ix = buildIndex(ctx, src, target)
		cache.put(ix)
	}
	d := &Document{theme: opt.Theme, ix: ix, full: max(opt.Width, 1), plain: emit != nil, noColor: opt.NoColor, highlight: opt.Highlight, pictures: opt.Pictures}
	d.width = d.full
	if !d.plain {
		text := opt.MaxText
		if text <= 0 {
			text = maxTextWidth
		}
		d.width = min(d.full, text)
	}
	d.prepare(ctx, emit)
	return d, nil
}

func (d *Document) layout(ctx context.Context, limit int) *layout {
	return &layout{ctx: ctx, full: d.full, width: d.width, plain: d.plain, marks: d.plain && d.noColor, ticks: d.noColor, color: d.highlight,
		min: max(1, min(16, d.width/2)), limit: limit}
}

func (d *Document) margin() int { return (d.full - d.width) / 2 }

// prepare makes the sections, and lays out those that cannot wait: the first
// one with something to show, the heavy ones, and the footnotes.
func (d *Document) prepare(ctx context.Context, emit func(*laid)) {
	ix := d.ix
	r := d.layout(ctx, min(budgetBase+budgetPerByte*len(ix.src), budgetMost))
	g := newGuard(ctx, len(ix.src))
	d.sections = make([]section, 0, len(ix.parts)+2)
	started := false
	// add reports false when the output budget is used up.
	add := func(s section, now bool, fill func(*section) *laid) bool {
		if !now {
			s.links, s.rows = -1, int32(d.estimate(&s))
			d.sections = append(d.sections, s)
			return true
		}
		l := fill(&s)
		if r.stopped() {
			d.addNote(ctx, l)
		}
		started = started || l.rows > 0
		if emit != nil {
			emit(l)
		} else {
			s.body, s.pinned, s.rows, s.links = l, true, int32(l.rows), int32(l.links)
			d.sections = append(d.sections, s)
		}
		return !r.stopped()
	}
	fill := func(s *section) *laid { return d.fill(r, g, s) }

	if ix.bodyLine > 0 && !add(section{kind: sectionFront}, true, fill) {
		d.main = len(d.sections)
		return
	}
	for i, p := range ix.parts {
		if i&63 == 0 {
			g.check()
		}
		s := section{part: p, gap: started && (p.item == 0 || !p.list.tight)}
		if !add(s, emit != nil || p.heavy || !started, fill) {
			d.main = len(d.sections)
			return
		}
	}
	d.main = len(d.sections)
	if len(ix.order) > 0 {
		blocks := d.notes(r, g)
		add(section{kind: sectionNotes, gap: started}, true, func(s *section) *laid {
			l := &laid{gap: s.gap}
			for _, b := range blocks {
				if b.block == nil {
					continue
				}
				if len(l.blocks) == 0 {
					rule := plainSpan(strings.Repeat("─", min(20, d.width)), sRule)
					l.add(&block{rows: []row{{spans: []span{rule}, w: rule.w}}, left: int32(d.margin())}, b.line)
				}
				l.add(b.block, b.line)
			}
			last := -1
			if emit == nil {
				for i := d.main - 1; i >= 0 && last < 0; i-- {
					g.check()
					last = d.lay(i).last
					d.trim(i, i)
				}
			}
			l.number(last)
			return l
		})
	}
}

// notes lays out the footnotes, ordered by number. They are taken from the
// parts they are in, so that each part is parsed only once.
func (d *Document) notes(r *layout, g *guard) []placed {
	ix := d.ix
	r.source = nil // footnotes and heavy parts are never laid out again
	out := make([]placed, len(ix.order))
	var starts []stretch
	for _, i := range ix.order {
		starts = append(starts, ix.notes[i].stretch)
	}
	slices.SortFunc(starts, func(a, b stretch) int { return int(a.start - b.start) })
	for _, s := range slices.Compact(starts) {
		g.check()
		ix.parse(g, s.start, s.end)
		if g.noteList == nil {
			continue
		}
		r.src, r.start = ix.body[s.start:s.end:s.end], ix.offset(s.start)
		r.lines = newLineIndex(r.src)
		from := ix.lineAt(int(s.start))
		r.first = from
		for c := g.noteList.FirstChild(); c != nil; c = c.NextSibling() {
			f := c.(*east.Footnote)
			i, ok := ix.noteOf[string(f.Ref)]
			if !ok {
				continue
			}
			n := ix.notes[i]
			if n.number == 0 || int(n.pos-s.start) != f.Pos() || out[n.number-1].block != nil {
				continue
			}
			f.Index = int(n.number)
			line := r.lines.at(f.Pos())
			out[n.number-1] = placed{block: r.top(f, line, d.margin()), line: from + line}
			if r.stopped() {
				return out
			}
		}
	}
	return out
}

// fill lays out a section.
func (d *Document) fill(r *layout, g *guard, s *section) *laid {
	ix, l := d.ix, &laid{gap: s.gap, items: s.item > 0}
	r.source = d.pictures
	if s.heavy {
		r.source = nil
	}
	if s.kind == sectionFront {
		b := &block{left: int32(d.margin())}
		front := strings.TrimPrefix(string(ix.src[:len(ix.src)-len(ix.body)]), "\ufeff")
		for i, t := range strings.Split(strings.TrimRight(front, "\r\n"), "\n") {
			if r.spent() {
				break
			}
			b.rows = append(b.rows, r.hardWrap(strings.TrimSuffix(t, "\r"), d.width, sMuted, int32(i))...)
		}
		l.add(b, 0)
		l.number(-1)
		return l
	}
	root := ix.parse(g, s.start, s.end)
	r.src, r.start = ix.body[s.start:s.end:s.end], ix.offset(s.start)
	r.lines = newLineIndex(r.src)
	r.first, r.drawn = int(s.from), 0
	info := s.list // for the first list
	at := 0        // start of the current block's first line
	for n := root.FirstChild(); n != nil && !r.stopped(); n = n.NextSibling() {
		r.tick()
		if pos := nodeStart(n); pos >= 0 && n.Kind() != east.KindFootnoteList {
			at = max(at, r.lines.start(pos))
		}
		if list, ok := n.(*ast.List); ok && info != nil {
			list.Start, list.IsTight = info.start+int(s.item), info.tight
			r.digits, info = info.digits, nil
		}
		line := r.lines.at(at)
		l.add(r.top(n, line, d.margin()), int(s.from)+line)
	}
	l.number(int(s.from) - 1)
	return l
}

// addNote tells the reader that the document goes on after this point.
func (d *Document) addNote(ctx context.Context, l *laid) {
	line := 0
	if l.rows > 0 {
		line = l.lineAt(l.rows - 1)
	}
	r := &layout{ctx: ctx, limit: budgetBase}
	b := &block{rows: r.wrapRuns([]run{{text: stopNote, sty: sStrong}}, d.width), left: int32(d.margin())}
	b.rows[0].num = false
	l.add(b, line)
}

// estimate guesses how many rows a section takes, for the scrollbar.
func (d *Document) estimate(s *section) int {
	src, n := d.ix.body[s.start:s.end], 0
	for len(src) > 0 {
		end := bytes.IndexByte(src, '\n') + 1
		if end == 0 {
			end = len(src)
		}
		n += 1 + (end-2)/d.width
		src = src[end:]
	}
	return max(n, 1)
}

// lay returns the layout of a section, making it if needed.
func (d *Document) lay(i int) *laid {
	s := &d.sections[i]
	if s.body == nil {
		s.body = d.fillSafely(s)
		s.rows, s.links = int32(s.body.rows), int32(s.body.links)
		d.live = append(d.live, i)
	}
	return s.body
}

// fillSafely shows the source if the renderer has a bug, since a panic here
// would end the program and lose unsaved text.
func (d *Document) fillSafely(s *section) (l *laid) {
	ctx := context.Background()
	defer func() {
		if recover() == nil {
			return
		}
		r, b := d.layout(ctx, lazyLimit), &block{left: int32(d.margin())}
		src := strings.TrimRight(string(d.ix.body[s.start:s.end]), "\r\n")
		for i, t := range strings.Split(src, "\n") {
			b.rows = append(b.rows, r.hardWrap(strings.TrimSuffix(t, "\r"), d.width, 0, int32(i))...)
		}
		l = &laid{gap: s.gap}
		l.add(b, int(s.from))
		l.number(int(s.from) - 1)
	}()
	r := d.layout(ctx, lazyLimit)
	g := newGuard(ctx, len(d.ix.src))
	g.badTargets = maxBadTargets - lazyTargets
	l = d.fill(r, g, s)
	if r.stopped() {
		d.addNote(ctx, l)
	}
	return l
}

// trim drops layouts that are not near the sections from lo to hi.
func (d *Document) trim(lo, hi int) {
	if len(d.live) <= keepParts {
		return
	}
	d.live = slices.DeleteFunc(d.live, func(i int) bool {
		if i >= lo-nearParts && i <= hi+nearParts {
			return false
		}
		d.sections[i].body = nil
		return true
	})
}

// --- moving around ---

// forward moves a place past the end of its section to where it belongs. At
// the end of the document it stops on the last row.
func (d *Document) forward(p place) place {
	for {
		rows := d.lay(p.sec).rows
		if p.row < rows {
			return p
		}
		if p.sec == len(d.sections)-1 {
			p.row = max(rows-1, 0)
			return p
		}
		p = place{p.sec + 1, p.row - rows}
	}
}

// move returns the place a number of rows further down, or up if negative.
func (d *Document) move(p place, by int) place {
	if len(d.sections) == 0 {
		return place{}
	}
	p.row += by
	for p.row < 0 {
		if p.sec == 0 {
			p.row = 0
			break
		}
		p.sec--
		p.row += d.lay(p.sec).rows
	}
	return d.forward(p)
}

// below counts the rows from p to the end of the document, but not past limit.
func (d *Document) below(p place, limit int) int {
	n := -p.row
	for i := p.sec; i < len(d.sections) && n < limit; i++ {
		n += d.lay(i).rows
	}
	return min(n, limit)
}

// clamp keeps a view of some height from going past the end.
func (d *Document) clamp(p place, height int) place {
	if len(d.sections) == 0 {
		return place{}
	}
	if height = max(height, 1); d.below(p, height) == height {
		return d.forward(p)
	}
	return d.bottom(height)
}

// bottom returns the top of a view that ends with the document.
func (d *Document) bottom(height int) place {
	for i := len(d.sections) - 1; i >= 0; i-- {
		rows := d.lay(i).rows
		if rows >= height {
			return place{i, rows - height}
		}
		height -= rows
	}
	return d.move(place{}, 0)
}

// distance counts the rows from a down to b, but not past limit. It is -1 when
// b is above a.
func (d *Document) distance(a, b place, limit int) int {
	if b.before(a) {
		return -1
	}
	n := -a.row
	for i := a.sec; i < b.sec && n < limit; i++ {
		n += d.lay(i).rows
	}
	return min(n+b.row, limit)
}

// extent returns the rows above p and in total, for the scrollbar. Sections
// that were never laid out count with their estimate, so the numbers are exact
// at both ends of the document.
func (d *Document) extent(p place) (above, total int) {
	for i := range d.sections {
		if i == p.sec {
			above = total + p.row
		}
		total += int(d.sections[i].rows)
	}
	return above, total
}

func (d *Document) lineAt(p place) int {
	if p.sec >= len(d.sections) {
		return 0
	}
	return d.lay(p.sec).lineAt(p.row)
}

// placeFor returns the best row to put at the top to show a source line.
func (d *Document) placeFor(line int) place {
	sec := sort.Search(d.main, func(i int) bool { return int(d.sections[i].line) > line }) - 1
	for sec > 0 && d.lay(sec).rows == 0 {
		sec--
	}
	var best *placed
	at := place{}
	take := func(i int, b *placed) {
		if b.line <= line && (best == nil || b.line > best.line) {
			best, at = b, place{i, b.rowFor(line)}
		}
	}
	if sec >= 0 {
		bs := d.lay(sec).blocks
		if i := sort.Search(len(bs), func(i int) bool { return bs[i].line > line }) - 1; i >= 0 {
			take(sec, &bs[i])
		}
	}
	for i := d.main; i < len(d.sections); i++ {
		for j := range d.lay(i).blocks {
			take(i, &d.sections[i].body.blocks[j])
		}
	}
	return at
}

// --- links ---

// linkID is a link of a section.
type linkID struct{ sec, i int }

var noFocus = linkID{-1, 0}

// link returns a link and its first row, or nil.
func (d *Document) link(id linkID) (*link, place) {
	if id.sec < 0 || id.sec >= len(d.sections) || id.i < 0 || id.i >= d.links(id.sec) {
		return nil, place{}
	}
	bs := d.lay(id.sec).blocks
	n := sort.Search(len(bs), func(i int) bool { return bs[i].firstLink > id.i }) - 1
	l := &bs[n].links[id.i-bs[n].firstLink]
	return l, place{id.sec, bs[n].top + int(l.row)}
}

// links counts the links of a section, without laying it out if its text
// cannot have any.
func (d *Document) links(i int) int {
	s := &d.sections[i]
	if s.links < 0 {
		if src := d.ix.body[s.start:s.end]; d.ix.mayLink(src) {
			d.lay(i)
		} else {
			s.links = 0
		}
	}
	return int(s.links)
}

// mayLink reports whether src could have a link. It looks at every part between
// two links, so it must not say yes for things that are common in plain text.
func (ix *index) mayLink(src []byte) bool {
	has := func(s string) bool { return bytes.Contains(src, []byte(s)) }
	return has("[ ]") || has("[x]") || has("[X]") || has("[\t]") || has("```") || has("~~~") || // boxes and code
		has("](") || has("://") || has("www.") || hasMail(src) || hasScheme(src) || ix.hasRefs && ix.hasLabel(src)
}

// hasMail looks for an @ with a letter or digit after it and a character
// before it that an address may have.
func hasMail(src []byte) bool {
	for i := 0; ; i++ {
		n := bytes.IndexByte(src[i:], '@')
		if n < 0 {
			return false
		}
		i += n
		if i > 0 && src[i-1] > ' ' && bytes.IndexByte([]byte("()<>[]:;,\"\\"), src[i-1]) < 0 &&
			i+1 < len(src) && util.IsAlphaNumeric(src[i+1]) {
			return true
		}
	}
}

// hasScheme looks for the start of an address in angle brackets.
func hasScheme(src []byte) bool {
	for {
		n := bytes.IndexByte(src, '<')
		if n < 0 {
			return false
		}
		src = src[n+1:]
		i := 0
		for i < len(src) && (util.IsAlphaNumeric(src[i]) || src[i] == '+' || src[i] == '.' || src[i] == '-') {
			i++
		}
		if i > 0 && i < len(src) && src[i] == ':' {
			return true
		}
		src = src[i:]
	}
}

// hasLabel looks for the label of a link definition in brackets.
func (ix *index) hasLabel(src []byte) bool {
	const longest = 999 // characters; see the CommonMark spec
	for {
		n := bytes.IndexByte(src, '[')
		if n < 0 {
			return false
		}
		src = src[n+1:]
		end := bytes.IndexAny(src[:min(len(src), 4*longest)], "[]\\\n")
		if end < 0 {
			continue
		}
		switch src[end] {
		case '\\', '\n':
			return true // the label may not be the text between the brackets
		case ']':
			if _, ok := ix.refs.Reference(util.ToLinkReference(src[:end])); ok {
				return true
			}
		}
		src = src[end:]
	}
}

// offset turns a position in the body into one in the file.
func (ix *index) offset(pos int32) int { return len(ix.src) - len(ix.body) + int(pos) }

// codeAt returns the text of the code block whose text starts at an offset of
// the file, without the last line ending. It parses that part again.
func (ix *index) codeAt(offset int32) (code string) {
	defer func() {
		if recover() != nil {
			code = ""
		}
	}()
	pos := offset - int32(ix.offset(0))
	var piece stretch
	if p := ix.partOf(pos); p != nil {
		piece = stretch{p.start, p.end}
	} else {
		for _, n := range ix.notes {
			if n.start <= pos && pos < n.end {
				piece = n.stretch
			}
		}
	}
	if piece.end == 0 {
		return ""
	}
	g := newGuard(context.Background(), len(ix.src))
	roots := []ast.Node{ix.parse(g, piece.start, piece.end)}
	if g.noteList != nil {
		roots = append(roots, g.noteList)
	}
	src := ix.body[piece.start:piece.end:piece.end]
	for _, root := range roots {
		ast.Walk(root, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
			block, ok := n.(*ast.FencedCodeBlock)
			if !ok || !enter || block.Lines().Len() == 0 || block.Lines().At(0).Start != int(pos-piece.start) {
				return ast.WalkContinue, nil
			}
			code = lineText(block.Lines().Value(src))
			return ast.WalkStop, nil
		})
	}
	return code
}

// seek moves s.next in its direction to the first link from there on, wrapping
// around, or to noFocus if there is none. It returns false when time is up. The
// next call goes on from there. top is the section on screen.
func (d *Document) seek(s *search, top int, until time.Time) bool {
	for ; s.left > 0; s.left-- {
		if s.next.i >= 0 && s.next.i < d.links(s.next.sec) {
			return true
		}
		d.trim(top, top)
		s.next.sec = (s.next.sec + s.dir + len(d.sections)) % len(d.sections)
		s.next.i = 0
		if s.dir < 0 {
			s.next.i = d.links(s.next.sec) - 1
		}
		if time.Now().After(until) {
			s.left--
			return s.left == 0 && s.end()
		}
	}
	return s.end()
}

func (s *search) end() bool {
	s.next = noFocus
	return true
}

// Plain renders src as text without escape codes or centering, for --print.
// Lines end in \n except the last. A width of 0 or less means 80.
func Plain(src string, width int) string {
	return printed(src, Options{Width: width, NoColor: true}, func(_ *placed, r *row, _ int) string {
		return strings.TrimRight(r.text(), " ")
	})
}

// Colored is Plain with the styles of the theme, and thus with escape codes.
func Colored(src string, width int, theme term.Theme, highlight bool) string {
	colors := palette{theme: theme}
	var code painter
	return printed(src, Options{Width: width, Theme: theme, Highlight: highlight}, func(b *placed, r *row, y int) string {
		if y == 0 || r.code > 0 && b.rows[max(y-b.top-1, 0)].code != r.code {
			code.blocks, code.spans = nil, 0 // it is never drawn again
			code.begin()
		}
		var in []span
		if r.code > 0 {
			in = code.code(place{0, y}, b, r)
		}
		var out strings.Builder
		for _, s := range colors.spans(r, in) {
			out.WriteString(colors.draw(s))
		}
		return out.String()
	})
}

func printed(src string, opt Options, draw func(b *placed, r *row, y int) string) string {
	if opt.Width <= 0 {
		opt.Width = 80
	}
	var b strings.Builder
	first := true
	_, err := render(context.Background(), src, opt, nil, partTarget, func(l *laid) {
		for y := range l.rows {
			if !first {
				b.WriteByte('\n')
			}
			first = false
			if in, r := l.row(y); r != nil {
				b.WriteString(draw(in, r, y))
			}
		}
	})
	if err != nil {
		return term.Safe(strings.ReplaceAll(src, "\r\n", "\n"))
	}
	return b.String()
}
