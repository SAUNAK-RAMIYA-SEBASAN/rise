package preview

import (
	"bytes"
	"context"
	"sort"
	"strconv"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// The index is what Render knows about the whole file. Building it runs only
// the block phase of goldmark, and drops the tree while it grows. It cuts the
// file into parts that can be parsed again on their own, with the same result,
// when they come near the screen.
//
// Goldmark looks back only a little, which is what makes the cuts safe: a part
// starts at a top-level block, or at an item of a top-level list. What a part
// cannot know by itself is kept here: link definitions, footnote numbers, and
// how the list around it looks.

const (
	partTarget = 4 << 10  // bytes after which the next block starts a new part
	heavyPart  = 16 << 10 // larger parts are laid out by Render, not while scrolling
	heavyCells = 4000     // so are parts with a table of more cells
	longDest   = 512      // and links, when some definition has a longer target
	keepNodes  = 4        // top-level nodes goldmark may still look back at
	pruneLines = 64       // lines after which older nodes are dropped
	keepLines  = 512      // lines of code that the index pass keeps
)

// listPart describes the list that a part starts with or holds some items of.
type listPart struct {
	start, digits int // digits is 0 for a whole list
	tight         bool
}

// part is a piece of the source. Offsets are in index.body.
type part struct {
	start, end int32
	from       int32 // source line of start
	line       int32 // source line of the first block; definitions may precede it
	item       int32 // number of list items before this part
	list       *listPart
	heavy      bool
}

type stretch struct{ start, end int32 }

type note struct {
	pos    int32 // where the definition starts
	number int32 // 0 while no link to it was found
	stretch
	links []int32 // notes it links to, while they are numbered
}

type headingAt struct {
	start, end int32
	level      int8
	breaks     bool   // joined has a breakMark
	note       int32  // where the footnote it is in starts, plus one, or 0
	joined     string // the text, if it has several lines
}

type index struct {
	src       []byte // the whole file
	body      []byte // src without the frontmatter
	bodyLine  int    // source line where body starts
	parts     []part
	notes     []note
	noteOf    map[string]int32
	noteLimit int     // offset from which footnote definitions are text
	termLimit int     // offset from which descriptions are text
	order     []int32 // the notes that are shown, by number
	headings  []headingAt
	refs      parser.Context
	hasRefs   bool
	lines     *lineIndex
}

type listState struct {
	start  int // of a definition list
	items  int
	loose  bool
	last   int32 // start of the last part
	cuts   []int32
	before []int32 // items before each cut
}

// recorder collects the index while goldmark runs.
type recorder struct {
	*index
	target int
	pc     parser.Context
	root   ast.Node
	lists  map[ast.Node]*listState
	tables []int32   // starts of large tables
	tops   []stretch // footnote definitions outside other blocks
	steps  int

	last    int // start of the last block
	prev    ast.NodeKind
	open    bool         // the last part has no end yet
	sealed  bool         // nothing may join the last part
	cutAt   map[int]bool // where a very long paragraph was cut in two
	pending int          // start of link definitions that belong to the next block, or -1
}

func buildIndex(ctx context.Context, src string, target int) *index {
	front, end := splitFront(src)
	ix := &index{src: []byte(src), noteOf: map[string]int32{}, refs: parser.NewContext()}
	ix.body = ix.src[end:]
	if end > front {
		ix.bodyLine = bytes.Count(ix.src[:end], []byte{'\n'})
	}
	ix.noteLimit, ix.termLimit = len(ix.body), len(ix.body)
	ix.lines = newLineIndex(ix.body)

	g := newGuard(ctx, len(ix.src))
	pc := parser.NewContext()
	pc.Set(guardKey, g)
	r := &recorder{index: ix, target: target, pc: pc, lists: map[ast.Node]*listState{}, cutAt: map[int]bool{}, pending: -1}
	g.rec = r
	r.root = indexParser().Parse(&guardReader{text.NewReader(ix.body), g, pc}, parser.WithContext(pc))
	r.prune(0)
	r.close(len(ix.body))

	long := false
	for _, ref := range pc.References() {
		ix.refs.AddReference(ref)
		ix.hasRefs = true
		long = long || len(ref.Destination()) > longDest
	}
	for i := range ix.parts {
		p := &ix.parts[i]
		p.from, p.line = int32(ix.lineAt(int(p.start))), int32(ix.lineAt(int(p.line)))
		p.heavy = p.end-p.start > heavyPart || long && bytes.IndexByte(ix.body[p.start:p.end], '[') >= 0
	}
	for _, pos := range r.tables {
		if p := ix.partOf(pos); p != nil {
			p.heavy = true
		}
	}
	for i := range ix.notes {
		n := &ix.notes[i]
		if p := ix.partOf(n.pos); p != nil {
			n.stretch = stretch{p.start, p.end}
			continue
		}
		if j := sort.Search(len(r.tops), func(j int) bool { return r.tops[j].start > n.pos }); j > 0 {
			n.stretch = r.tops[j-1]
		}
	}
	if len(ix.notes) > 0 {
		ix.numberNotes(ctx, r.tops)
	}
	return ix
}

func (ix *index) lineAt(pos int) int { return ix.bodyLine + ix.lines.at(pos) }

// partOf returns the part that holds an offset, or nil.
func (ix *index) partOf(pos int32) *part {
	i := sort.Search(len(ix.parts), func(i int) bool { return ix.parts[i].start > pos }) - 1
	if i < 0 || pos >= ix.parts[i].end {
		return nil
	}
	return &ix.parts[i]
}

// numberNotes numbers the footnotes in the order of the first link to each.
// Only parsing tells a link from the same text in code.
func (ix *index) numberNotes(ctx context.Context, tops []stretch) {
	g := newGuard(ctx, len(ix.src))
	g.numbering = true
	number := func(s stretch) {
		g.check()
		if bytes.Contains(ix.body[s.start:s.end], []byte("[^")) {
			ix.parse(g, s.start, s.end)
		}
	}
	for _, p := range ix.parts {
		for len(tops) > 0 && tops[0].start < p.start {
			number(tops[0])
			tops = tops[1:]
		}
		number(stretch{p.start, p.end})
	}
	for _, s := range tops {
		number(s)
	}
	// Then the notes that only other notes link to.
	for i := 0; i < len(ix.order); i++ {
		for _, j := range ix.notes[ix.order[i]].links {
			ix.number(j)
		}
	}
	for i := range ix.notes {
		ix.notes[i].links = nil
	}
}

func (ix *index) number(i int32) {
	if n := &ix.notes[i]; n.number == 0 {
		ix.order = append(ix.order, i)
		n.number = int32(len(ix.order))
	}
}

// noteLink notes a link to footnote i in the block parent. A link in another
// footnote counts only once that one is shown.
func (ix *index) noteLink(i int32, parent ast.Node, base int) {
	for ; parent != nil; parent = parent.Parent() {
		if f, ok := parent.(*east.Footnote); ok {
			from := ix.noteOf[string(f.Ref)]
			if n := &ix.notes[from]; int(n.pos) == base+f.Pos() {
				n.links = append(n.links, i)
			}
			return
		}
	}
	ix.number(i)
}

// pieceContext gives a part the link definitions of the whole file.
type pieceContext struct {
	parser.Context
	refs parser.Context
}

func (c pieceContext) Reference(label string) (parser.Reference, bool) {
	return c.refs.Reference(label)
}
func (pieceContext) AddReference(parser.Reference) {}

// parse returns the full tree of a piece of the body. Positions in it count
// from start. The guard may be used for one piece after another.
func (ix *index) parse(g *guard, start, end int32) ast.Node {
	g.ix, g.base, g.noMathUntil, g.noteList, g.inlines = ix, int(start), 0, nil, 0
	pc := pieceContext{parser.NewContext(), ix.refs}
	pc.Set(guardKey, g)
	// The capacity ends with the piece, so nothing can write past it.
	g.fresh()
	return markdown().Parse(&guardReader{text.NewReader(ix.body[start:end:end]), g, pc}, parser.WithContext(pc))
}

// --- recording ---

// prune records the oldest top-level nodes and drops them, except for keep.
func (r *recorder) prune(keep int) {
	if r.root == nil {
		return
	}
	// ChildCount is no help: goldmark counts some insertions twice.
	stop := r.root.LastChild()
	for i := 1; i < keep && stop != nil; i++ {
		stop = stop.PreviousSibling()
	}
	if stop == nil {
		return // no more than keep
	}
	for n := r.root.FirstChild(); n != nil && (keep == 0 || n != stop); n = r.root.FirstChild() {
		r.record(n)
		r.root.RemoveChild(r.root, n)
	}
}

// step runs after each line.
func (r *recorder) step() {
	if r.root == nil {
		if open := r.pc.OpenedBlocks(); len(open) > 0 {
			if p := open[0].Node.Parent(); p != nil && p.Kind() == ast.KindDocument {
				r.root = p
			}
		}
	} else if r.steps++; r.steps%pruneLines == 0 {
		r.prune(keepNodes)
	}
}

func (r *recorder) record(n ast.Node) {
	kind := n.Kind()
	pos := nodeStart(n)
	if kind == east.KindFootnoteList || pos < 0 {
		return
	}
	st := r.lists[n]
	delete(r.lists, n)
	if st != nil && kind == east.KindDefinitionList {
		pos = st.start
	}
	at := max(bytes.LastIndexByte(r.body[:pos], '\n')+1, r.last)
	// Without a blank line between them, the text after a paragraph or a link
	// definition can mean something else when it stands alone.
	free := kind == ast.KindList || r.prev != ast.KindParagraph && r.prev != ast.KindLinkReferenceDefinition ||
		blankBefore(r.body, at) || r.cutAt[at]
	r.last, r.prev = at, kind

	h, _ := n.(*ast.Heading)
	if kind == ast.KindLinkReferenceDefinition || kind == kindNoteMark || h != nil && h.Lines().Len() == 0 {
		if !free && (r.open || kind != kindNoteMark) {
			return // stays with what is before it, or comes after it
		}
		if !free && r.pending >= 0 {
			at = r.pending // a footnote below link definitions
		}
		r.close(at)
		switch kind {
		case ast.KindLinkReferenceDefinition:
			r.pending = at
		case kindNoteMark:
			r.tops = append(r.tops, stretch{int32(at), -1})
		}
		return
	}
	var info *listPart
	if list, ok := n.(*ast.List); ok && st != nil {
		info = &listPart{start: list.Start, tight: list.IsTight && !st.loose}
		if len(st.cuts) > 0 {
			info.digits = len(strconv.Itoa(list.Start + st.items - 1))
			r.begin(at, at)
			r.parts[len(r.parts)-1].list = info
			for i, cut := range st.cuts {
				r.begin(int(cut), int(cut))
				p := &r.parts[len(r.parts)-1]
				p.list, p.item = info, st.before[i]
			}
			r.sealed = true
			return
		}
	}
	if !r.open || r.sealed || free && at-int(r.parts[len(r.parts)-1].start) >= r.target {
		start := at
		if !free && r.pending >= 0 {
			start = r.pending
		}
		r.begin(start, at)
		// Goldmark sees a blank line before the start of a text, so a list there
		// can look loose.
		r.parts[len(r.parts)-1].list = info
	}
	if st != nil && kind == east.KindDefinitionList {
		for _, cut := range st.cuts {
			r.begin(int(cut), int(cut))
		}
	}
}

// begin starts a part. Its line is an offset until buildIndex is done.
func (r *recorder) begin(start, block int) {
	r.close(start)
	r.parts = append(r.parts, part{start: int32(start), line: int32(block)})
	r.open = true
}

func (r *recorder) close(at int) {
	if r.open {
		r.parts[len(r.parts)-1].end = int32(at)
	}
	if n := len(r.tops); n > 0 && r.tops[n-1].end < 0 {
		r.tops[n-1].end = int32(at)
	}
	r.open, r.sealed, r.pending = false, false, -1
}

func blankBefore(src []byte, at int) bool {
	if at == 0 {
		return true
	}
	from := bytes.LastIndexByte(src[:at-1], '\n') + 1
	return len(bytes.TrimSpace(src[from:at])) == 0
}

func topList(n ast.Node) bool {
	return n != nil && n.Kind() == ast.KindList && n.Parent() != nil && n.Parent().Kind() == ast.KindDocument
}

func (r *recorder) list(n ast.Node) *listState {
	st := r.lists[n]
	if st == nil {
		st = &listState{last: int32(bytes.LastIndexByte(r.body[:n.Pos()], '\n') + 1)}
		r.lists[n] = st
	}
	return st
}

func (st *listState) cut(start, before, target int) {
	if start-int(st.last) >= target {
		st.cuts = append(st.cuts, int32(start))
		st.before = append(st.before, int32(before))
		st.last = int32(start)
	}
}

// skipItems steps over items of one line of plain text, as most items of a
// long list are. Each becomes a paragraph and leaves nothing behind that
// goldmark looks at later, as long as another such item follows it.
func (r *recorder) skipItems(in text.Reader) {
	open := r.pc.OpenedBlocks()
	if len(open) != 3 || !topList(open[0].Node) || !ast.IsParagraph(open[2].Node) {
		return
	}
	list := open[0].Node.(*ast.List)
	_, seg := in.Position()
	if seg.Start < 0 || seg.Start >= len(r.body) {
		return
	}
	next := plainItem(r.body[seg.Start:], list.Marker)
	if next == 0 {
		return
	}
	st, pos := r.list(list), seg.Start
	for skipped := 1; ; skipped++ {
		after := plainItem(r.body[pos+next:], list.Marker)
		if after == 0 {
			return
		}
		if skipped&1023 == 0 {
			guardOf(r.pc).check()
		}
		st.cut(pos, st.items+1, r.target) // one more item is still open
		st.items++
		pos += next
		next = after
		in.AdvanceLine()
	}
}

// plainItem returns the length of the first line of src if it is a list item
// with that marker and nothing but text, and otherwise 0.
func plainItem(src []byte, marker byte) int {
	i := 0
	if marker == '.' || marker == ')' {
		for i < len(src) && i < 9 && src[i] >= '0' && src[i] <= '9' {
			i++
		}
		if i == 0 {
			return 0
		}
	}
	if len(src) < i+3 || src[i] != marker || src[i+1] != ' ' {
		return 0
	}
	i += 2
	if len(src) > i+4 && src[i] == '[' && (src[i+1] == ' ' || src[i+1] == 'x') && src[i+2] == ']' && src[i+3] == ' ' {
		i += 4
	}
	if c := src[i] | 0x20; c < 'a' || c > 'z' {
		return 0
	}
	if n := bytes.IndexByte(src[i:], '\n'); n >= 0 {
		return i + n + 1
	}
	return len(src)
}

// itemClosed notes an item of a top-level list, and drops it from the tree.
func (r *recorder) itemClosed(n ast.Node) {
	list := n.Parent()
	if !topList(list) {
		return
	}
	st, pos := r.list(list), n.Pos()
	start := bytes.LastIndexByte(r.body[:pos], '\n') + 1
	if pos-start < 4 && len(bytes.Trim(r.body[start:pos], " ")) == 0 {
		st.cut(start, st.items, r.target)
	}
	// Goldmark decides this when the list ends, from all items.
	st.loose = st.loose || pos != list.Pos() && n.HasBlankPreviousLines()
	if c := n.FirstChild(); c != nil {
		for c = c.NextSibling(); c != nil && !st.loose; c = c.NextSibling() {
			st.loose = c.HasBlankPreviousLines()
		}
	}
	st.items++
	if n.NextSibling() != nil {
		list.RemoveChild(list, n) // only the last item is still looked at
	}
}

// definitionClosed notes a description of a top-level definition list, and drops
// what is before it. Goldmark makes one list of all that follow each other. It
// can be cut at each term after a description.
func (r *recorder) definitionClosed(n ast.Node) {
	list := n.Parent()
	if list == nil || list.Kind() != east.KindDefinitionList || list.Parent() == nil || list.Parent().Kind() != ast.KindDocument {
		return
	}
	st := r.lists[list]
	if st == nil {
		pos := nodeStart(list)
		st = &listState{start: pos, last: int32(bytes.LastIndexByte(r.body[:pos], '\n') + 1)}
		r.lists[list] = st
	} else if term, ok := list.FirstChild().NextSibling().(*east.DefinitionTerm); ok {
		pos := nodeStart(term)
		start := bytes.LastIndexByte(r.body[:pos], '\n') + 1
		if len(bytes.Trim(r.body[start:pos], " ")) == 0 && blankBefore(r.body, start) && r.onlyTerms(term) {
			st.cut(start, 0, r.target)
		}
	}
	for c := list.FirstChild(); c != n; c = list.FirstChild() {
		list.RemoveChild(list, c)
	}
}

// onlyTerms reports whether the terms from n on mean the same at the start of a
// list. Only there does goldmark look for link definitions and tables in them.
func (r *recorder) onlyTerms(n ast.Node) bool {
	for first := true; n != nil && n.Kind() == east.KindDefinitionTerm; n = n.NextSibling() {
		seg := n.Lines().At(0)
		line := seg.Value(r.body)
		if first && line[0] == '[' || !first && len(bytes.Trim(line, "|:- \t\r\n")) == 0 {
			return false
		}
		first = false
	}
	return true
}

func (r *recorder) noteClosed(n *east.Footnote) {
	if _, ok := r.noteOf[string(n.Ref)]; !ok { // the first of several wins
		r.noteOf[string(n.Ref)] = int32(len(r.notes))
		r.notes = append(r.notes, note{pos: int32(n.Pos())})
	}
	n.RemoveChildren(n)
}

// breakMark stands for a backslash that ended a line, which cannot be told from
// other backslashes once the lines are joined. Like a backslash, it is
// punctuation, which matters for the emphasis next to it.
const breakMark = "⸎"

// join makes one line of the text of a heading, and reports whether it put a
// breakMark into it.
func (r *recorder) join(lines *text.Segments) (joined string, breaks bool) {
	marks := !bytes.Contains(lines.Value(r.body), []byte(breakMark))
	var words [][]byte
	for i := range lines.Len() {
		seg := lines.At(i)
		line := bytes.TrimRight(seg.Value(r.body), "\r\n")
		if rest := bytes.TrimRight(line, "\\"); marks && i < lines.Len()-1 && (len(line)-len(rest))%2 == 1 {
			line = append(bytes.Clone(line[:len(line)-1]), breakMark...)
			breaks = true
		}
		words = append(words, bytes.Fields(line)...)
	}
	return string(bytes.Join(words, []byte{' '})), breaks
}

func (r *recorder) headingClosed(n *ast.Heading) {
	lines := n.Lines()
	if lines.Len() == 0 {
		return
	}
	h := headingAt{start: int32(lines.At(0).Start), end: int32(lines.At(0).Stop), level: int8(n.Level)}
	for p := n.Parent(); p != nil; p = p.Parent() {
		if _, ok := p.(*east.Footnote); ok {
			h.note = int32(p.Pos()) + 1
			break
		}
	}
	if lines.Len() > 1 {
		h.joined, h.breaks = r.join(lines)
	}
	r.headings = append(r.headings, h)
}
