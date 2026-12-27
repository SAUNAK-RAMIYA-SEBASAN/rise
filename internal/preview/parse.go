package preview

import (
	"bytes"
	"context"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// Limits that keep hostile files from taking quadratic time or unbounded
// stack. Past a limit the text is still shown, only without that markup.
const (
	maxOpenBlocks = 250     // nested block nodes; one list level uses two
	maxDelims     = 1000    // emphasis-like markers or brackets in one block
	maxHTMLFails  = 1000    // "<" that turned out not to be a tag, per block
	maxFootnotes  = 5000    // definitions in one document
	maxTerms      = 100000  // descriptions in definition lists, in one document
	maxInlines    = 200000  // links, code spans, curly quotes and so on in one part
	maxBlocks     = 200000  // containers in one top-level block or list item
	maxLines      = 100000  // lines of one before it is cut in two
	maxParagraph  = 1 << 20 // bytes of a paragraph before it is cut in two
	fewCells      = 250000  // table cells any document may have; see newGuard
	maxCells      = 600000  // table cells the largest document may have
	maxBadTargets = 50e6    // bytes read for broken link targets, per document
	maxInlineMath = 1000    // bytes between two dollar signs
	maxRefLines   = 500     // lines searched for link definitions at a time
	maxNoteLabel  = 1000    // bytes in a footnote label
	deepBlocks    = 20      // open block nodes that every line may have to pass
	maxDeepSteps  = 2000000 // containers passed by lines nested deeper than that
	keepBlocks    = 8       // open block nodes left once that is reached
)

// canceled is the panic value that carries a context error out of goldmark,
// which has no way to stop early. Render recovers it.
type canceled struct{ err error }

// guard is the state shared by the wrappers below. It counts for one parse, or
// for all the parts that Render lays out.
type guard struct {
	ctx         context.Context
	calls       int
	delims      int
	brackets    int
	htmlFails   int
	footnotes   int
	terms       int
	inlines     int // in this part
	blocks      int // since the last top-level block or item started
	blockLines  int
	cells       int // table cells so far
	maxCells    int
	badTargets  int // bytes read for link targets that never end
	noMathUntil int // no closing "$$" line exists before this offset
	deepSteps   int

	noteList ast.Node // the footnote definitions
	root     ast.Node // set together with noteList

	rec *recorder // set in the index pass, which only wants to know the blocks

	// Set when one part is parsed; see index.parse.
	ix        *index
	base      int  // where the part starts
	numbering bool // only find out which footnotes are used; see noteLink
}

// newGuard allows more table cells in larger files, since a table of a few
// megabytes can be ordinary. A cell takes up to 1 KB in goldmark's tree and
// our layout, so there is an upper limit too.
func newGuard(ctx context.Context, size int) *guard {
	return &guard{ctx: ctx, maxCells: min(max(fewCells, size/5), maxCells)}
}

var guardKey = parser.NewContextKey()

func (g *guard) tick() {
	g.calls++
	if g.calls&255 == 0 {
		g.check()
	}
}

func (g *guard) check() {
	if err := g.ctx.Err(); err != nil {
		panic(canceled{err})
	}
}

func guardOf(pc parser.Context) *guard { return pc.Get(guardKey).(*guard) }

// guardReader lets the block phase of the parser be canceled.
type guardReader struct {
	text.Reader
	g  *guard
	pc parser.Context
}

func (r *guardReader) PeekLine() ([]byte, text.Segment) {
	r.g.tick()
	return r.Reader.PeekLine()
}

// IsBlankLine keeps an optional method of the wrapped reader visible.
func (r *guardReader) IsBlankLine() bool {
	if b, ok := r.Reader.(interface{ IsBlankLine() bool }); ok {
		return b.IsBlankLine()
	}
	line, _ := r.Reader.PeekLine()
	return util.IsBlank(line)
}

// AdvanceLine and SkipBlankLines are where the index pass drops old nodes: the
// blocks that a line ended are closed by then. They also see the end of the
// block phase.
func (r *guardReader) AdvanceLine() {
	r.Reader.AdvanceLine()
	if r.g.rec != nil {
		r.g.rec.step()
		r.g.rec.skipItems(r.Reader)
	}
	r.atEnd()
}

func (r *guardReader) SkipBlankLines() (text.Segment, int, bool) {
	seg, n, ok := r.Reader.SkipBlankLines()
	if !ok {
		r.atEnd()
	}
	return seg, n, ok
}

func (r *guardReader) atEnd() {
	if len(r.pc.OpenedBlocks()) > 0 {
		return
	}
	if line, _ := r.Reader.PeekLine(); line == nil {
		if r.g.rec != nil {
			r.g.rec.prune(0)
		}
		r.g.attachNotes()
	}
}

// inlineGuard never matches. It cancels the inline phase and resets the
// per-block counters.
type inlineGuard struct{}

func (inlineGuard) Trigger() []byte { return []byte(" *_~[]<$^=") }
func (inlineGuard) Parse(_ ast.Node, _ text.Reader, pc parser.Context) ast.Node {
	guardOf(pc).tick()
	return nil
}
func (inlineGuard) CloseBlock(_ ast.Node, _ text.Reader, pc parser.Context) {
	g := guardOf(pc)
	g.delims, g.brackets, g.htmlFails = 0, 0, 0
}

// limited stops calling an inline parser once allow says no. seen is told
// whether a call matched.
type limited struct {
	parser.InlineParser
	allow func(*guard) bool
	seen  func(g *guard, matched bool)
}

func (l limited) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	g := guardOf(pc)
	g.check() // one call can read the whole block, so do not wait for tick
	if g.inlines >= maxInlines || !l.allow(g) {
		return nil
	}
	n := l.InlineParser.Parse(parent, block, pc)
	if n != nil {
		g.inlines++
	}
	l.seen(g, n != nil)
	return n
}

func (l limited) CloseBlock(parent ast.Node, block text.Reader, pc parser.Context) {
	switch c := l.InlineParser.(type) {
	case parser.CloseBlocker:
		c.CloseBlock(parent, block, pc)
	case interface {
		// The typographer has this older signature, which goldmark no longer
		// calls, so an open quote would leak into the next block.
		CloseBlock(ast.Node, parser.Context)
	}:
		c.CloseBlock(parent, pc)
	}
}

// links stops looking for link targets once too much text was read for
// targets that never end.
type links struct{ parser.InlineParser }

func (l links) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	g := guardOf(pc)
	line, _ := block.PeekLine()
	target := bytes.HasPrefix(line, []byte("]("))
	if target && g.badTargets > maxBadTargets {
		return nil
	}
	n := l.InlineParser.Parse(parent, quickReader{block}, pc)
	if target && n == nil {
		if i := bytes.IndexAny(line, " \t\r\n"); i >= 0 {
			g.badTargets += i
		} else {
			g.badTargets += len(line)
		}
	}
	return n
}

// CloseBlock keeps an optional method of the wrapped parser visible.
func (l links) CloseBlock(parent ast.Node, block text.Reader, pc parser.Context) {
	if c, ok := l.InlineParser.(parser.CloseBlocker); ok {
		c.CloseBlock(parent, block, pc)
	}
}

// quickReader looks up text in constant time. Goldmark's own reader goes
// through all lines of the block on every call.
type quickReader struct{ text.Reader }

func (r quickReader) Value(seg text.Segment) []byte {
	if seg.Padding == 0 && seg.Start <= seg.Stop {
		// Without a line break inside, the text is one piece of the source.
		if v := r.Source()[seg.Start:seg.Stop:seg.Stop]; bytes.IndexByte(v, '\n') < 0 {
			return v
		}
	}
	return r.Reader.Value(seg)
}

// counted only applies the limit that all inline parsers share.
func counted(p parser.InlineParser) parser.InlineParser {
	return limited{p, func(*guard) bool { return true }, func(*guard, bool) {}}
}

func limitDelims(p parser.InlineParser) parser.InlineParser {
	return limited{p,
		func(g *guard) bool { return g.delims < maxDelims },
		func(g *guard, matched bool) {
			if matched {
				g.delims++
			}
		}}
}

// nested refuses to open another container block when nesting is too deep.
type nested struct{ parser.BlockParser }

func (n nested) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	open, g := len(pc.OpenedBlocks()), guardOf(pc)
	if open > maxOpenBlocks {
		return nil, parser.NoChildren
	}
	if open > keepBlocks && g.deepSteps > maxDeepSteps {
		return nil, parser.NoChildren
	}
	top := parent.Kind() == ast.KindDocument
	if !top && g.blocks > maxBlocks {
		return nil, parser.NoChildren
	}
	node, state := n.BlockParser.Open(parent, r, pc)
	if node != nil {
		if g.blocks++; top {
			g.fresh()
		}
	}
	return node, state
}

// fresh starts counting again. A part of the index can start only here, so both
// passes count the same.
func (g *guard) fresh() { g.blocks, g.blockLines = 0, 0 }

// Continue also cuts a very long block in two, since a part is parsed as a
// whole, and its tree takes hundreds of bytes for each line. It closes deep containers once passing through them has taken too
// long: goldmark asks every open block about every line, even a blank one.
func (n nested) Continue(node ast.Node, r text.Reader, pc parser.Context) parser.State {
	open, g := pc.OpenedBlocks(), guardOf(pc)
	if p := node.Parent(); p != nil && p.Kind() == ast.KindDocument {
		if g.blockLines++; g.blockLines > maxLines {
			return parser.Close
		}
	}
	if len(open) > deepBlocks {
		g.deepSteps++
	}
	if len(open) > keepBlocks && g.deepSteps > maxDeepSteps {
		i := 0
		for i < keepBlocks && open[i].Node != node {
			i++
		}
		if i == keepBlocks {
			return parser.Close
		}
	}
	return n.BlockParser.Continue(node, r, pc)
}

type footnoteBlocks struct{ parser.BlockParser }

func (f footnoteBlocks) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	g := guardOf(pc)
	_, seg := r.Position()
	if g.rec == nil {
		// The same definitions as in the index pass, in whatever part they are.
		if g.base+seg.Start >= g.ix.noteLimit {
			return nil, parser.NoChildren
		}
		return f.BlockParser.Open(parent, r, pc)
	}
	if g.footnotes >= maxFootnotes {
		g.rec.noteLimit = min(g.rec.noteLimit, seg.Start)
		return nil, parser.NoChildren
	}
	n, state := f.BlockParser.Open(parent, r, pc)
	if n != nil {
		g.footnotes++
	}
	return n, state
}

func (f footnoteBlocks) Close(n ast.Node, r text.Reader, pc parser.Context) {
	g := guardOf(pc)
	parent := n.Parent()
	if parent.Kind() == ast.KindDocument {
		mark := &noteMark{}
		mark.SetPos(n.Pos())
		parent.InsertBefore(parent, n, mark)
	}
	if g.noteList == nil {
		for g.root = parent; g.root.Parent() != nil; {
			g.root = g.root.Parent()
		}
	}
	f.BlockParser.Close(n, r, pc)
	// Goldmark puts the list of all notes where the first one was. There it
	// would change what is around it, so it waits for the end of the text.
	g.noteList = n.Parent()
	if p := g.noteList.Parent(); p != nil {
		p.RemoveChild(p, g.noteList)
	}
	if g.rec != nil {
		g.rec.noteClosed(n.(*east.Footnote))
	}
}

// attachNotes puts the footnotes back once all blocks are closed, so that the
// text in them is parsed too.
func (g *guard) attachNotes() {
	if g.rec == nil && g.noteList != nil && g.noteList.Parent() == nil {
		g.root.AppendChild(g.root, g.noteList)
	}
}

// noteMark stays where a footnote definition was, since goldmark moves them
// all to one list.
type noteMark struct{ ast.BaseBlock }

var kindNoteMark = ast.NewNodeKind("NoteMark")

func (*noteMark) Kind() ast.NodeKind           { return kindNoteMark }
func (*noteMark) IsRaw() bool                  { return true }
func (n *noteMark) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// listItems, descriptions, headings and codeLines tell the index pass what it needs from a
// block, and keep the block from taking memory.
type listItems struct{ parser.BlockParser }

func (l listItems) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	n, state := l.BlockParser.Open(parent, r, pc)
	if n != nil && parent.Parent() != nil && parent.Parent().Kind() == ast.KindDocument {
		guardOf(pc).fresh()
	}
	return n, state
}

func (l listItems) Close(n ast.Node, r text.Reader, pc parser.Context) {
	l.BlockParser.Close(n, r, pc)
	if g := guardOf(pc); g.rec != nil {
		g.rec.itemClosed(n)
	}
}

// definitions refuses a list after too many descriptions.
type definitions struct{ parser.BlockParser }

func (d definitions) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	if _, seg := r.Position(); guardOf(pc).pastTerms(seg.Start) {
		return nil, parser.NoChildren
	}
	return d.BlockParser.Open(parent, r, pc)
}

// pastTerms reports whether text at pos is after the last description. The full
// parse must stop at the same place as the index pass.
func (g *guard) pastTerms(pos int) bool {
	if g.rec == nil {
		return g.base+pos >= g.ix.termLimit
	}
	if g.terms >= maxTerms {
		g.rec.termLimit = min(g.rec.termLimit, pos)
	}
	return pos >= g.rec.termLimit
}

type descriptions struct{ parser.BlockParser }

func (d descriptions) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	g := guardOf(pc)
	if _, seg := r.Position(); g.pastTerms(seg.Start) {
		return nil, parser.NoChildren
	}
	n, state := d.BlockParser.Open(parent, r, pc)
	if n != nil {
		g.terms++
		if parent.Parent() != nil && parent.Parent().Kind() == ast.KindDocument {
			g.fresh()
		}
	}
	return n, state
}

func (d descriptions) Close(n ast.Node, r text.Reader, pc parser.Context) {
	d.BlockParser.Close(n, r, pc)
	if g := guardOf(pc); g.rec != nil {
		g.rec.definitionClosed(n)
	}
}

// newParagraphs cuts a very long paragraph in two by starting another one. A
// paragraph cannot just refuse a line: goldmark would leave that line out.
type newParagraphs struct{ parser.BlockParser }

func (p newParagraphs) CanInterruptParagraph() bool { return true }
func (p newParagraphs) CanAcceptIndentedLine() bool { return true }

func (p newParagraphs) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	last := pc.LastOpenedBlock().Node
	if last == nil || last.Kind() != ast.KindParagraph {
		return nil, parser.NoChildren
	}
	lines := last.Lines()
	k := lines.Len()
	if k < 2 || k < maxLines && lines.At(k-1).Stop-lines.At(0).Start <= maxParagraph {
		return nil, parser.NoChildren
	}
	if rule := lines.At(1); len(bytes.Trim(rule.Value(r.Source()), "|:- \t\r\n")) == 0 {
		return nil, parser.NoChildren // a table
	}
	_, seg := r.Position()
	n, state := p.BlockParser.Open(parent, r, pc)
	if g := guardOf(pc); n != nil && g.rec != nil && parent.Kind() == ast.KindDocument {
		g.rec.cutAt[bytes.LastIndexByte(r.Source()[:seg.Start], '\n')+1] = true
	}
	return n, state
}

type headings struct{ parser.BlockParser }

func (h headings) Close(n ast.Node, r text.Reader, pc parser.Context) {
	h.BlockParser.Close(n, r, pc)
	if g := guardOf(pc); g.rec != nil && n.Parent() != nil {
		g.rec.headingClosed(n.(*ast.Heading))
	}
}

type codeLines struct{ parser.BlockParser }

func (c codeLines) Continue(n ast.Node, r text.Reader, pc parser.Context) parser.State {
	state := c.BlockParser.Continue(n, r, pc)
	if guardOf(pc).rec != nil && n.Lines().Len() >= keepLines {
		n.Lines().Clear()
	}
	return state
}

// footnoteLinks handles [^x]. Goldmark's own parser goes through all
// definitions for every link. It also counts links for the way back from a
// note, which we do not show.
type footnoteLinks struct{}

func (footnoteLinks) Trigger() []byte { return []byte{'!', '['} }
func (footnoteLinks) Parse(parent ast.Node, block text.Reader, pc parser.Context) ast.Node {
	line, seg := block.PeekLine()
	open := bytes.IndexByte(line[:min(len(line), 2)], '[') + 2 // where the label starts
	if open < 2 || open >= len(line) || line[open-1] != '^' {
		return nil
	}
	// A definition's label ends at the first bracket that is not escaped.
	end := open
	for end < len(line) && end < open+maxNoteLabel && line[end] != ']' {
		if line[end] == '[' {
			return nil
		}
		if line[end] == '\\' && end+1 < len(line) && util.IsPunct(line[end+1]) {
			end++
		}
		end++
	}
	if end >= len(line) || line[end] != ']' {
		return nil
	}
	g := guardOf(pc)
	i, ok := g.ix.noteOf[string(line[open:end])]
	if !ok {
		return nil
	}
	number := g.ix.notes[i].number
	if g.numbering {
		g.ix.noteLink(i, parent, g.base) // also past the limit, or the note would be shown nowhere
	} else if number == 0 {
		return nil // no link was here when the notes were numbered
	}
	if g.inlines >= maxInlines {
		return nil
	}
	g.inlines++
	if line[0] == '!' {
		parent.AppendChild(parent, ast.NewTextSegment(text.NewSegment(seg.Start, seg.Start+1)))
	}
	block.Advance(end + 1)
	return east.NewFootnoteLink(int(number))
}

// references hands long paragraphs to goldmark's link definition parser in
// parts. Reading one definition costs it time in proportion to the lines of
// the whole paragraph, so a long list of them would take quadratic time.
type references struct{ parser.ParagraphTransformer }

func (t references) Transform(p *ast.Paragraph, r text.Reader, pc parser.Context) {
	lines := p.Lines()
	total := lines.Len()
	if total == 0 {
		return
	}
	first := lines.At(0)
	if !bytes.HasPrefix(util.TrimLeftSpace(first.Value(r.Source())), []byte("[")) {
		return
	}
	if total <= maxRefLines {
		t.ParagraphTransformer.Transform(p, r, pc)
		return
	}
	done := 0
	for done < total {
		guardOf(pc).check()
		// Cut before a line that can start a definition, so that a title on a
		// line of its own stays with its link.
		end := min(done+maxRefLines, total)
		for limit := min(end+maxRefLines, total); end < limit; end++ {
			seg := lines.At(end)
			if bytes.HasPrefix(bytes.TrimLeft(seg.Value(r.Source()), " "), []byte("[")) {
				break
			}
		}
		part := ast.NewParagraph()
		part.Lines().AppendAll(lines.Sliced(done, end))
		part.SetBlankPreviousLines(done == 0 && p.HasBlankPreviousLines())
		p.Parent().InsertBefore(p.Parent(), p, part)
		t.ParagraphTransformer.Transform(part, r, pc)
		left := part.Lines().Len() // definitions come first; the rest is left
		if part.Parent() != nil {
			part.Parent().RemoveChild(part.Parent(), part)
		}
		if left == end-done {
			break
		}
		// What is left may be a definition that the cut split, so try it again.
		done = end - left
	}
	if done == total {
		p.Parent().RemoveChild(p.Parent(), p)
		return
	}
	p.SetLines(segments(lines.Sliced(done, total)))
}

// tables limits the table cells of a document, before goldmark builds several
// nodes for each. The rows that do not fit are shown as source text. Goldmark
// also pads short rows, so every row counts with all columns.
type tables struct{ parser.ParagraphTransformer }

func (t tables) Transform(p *ast.Paragraph, r text.Reader, pc parser.Context) {
	lines, g := p.Lines(), guardOf(pc)
	// The line under the header, the last line that looks like it, and the
	// most columns.
	first, final, cols := 0, 0, 0
	for i := 1; i < lines.Len(); i++ {
		seg := lines.At(i)
		v := seg.Value(r.Source())
		if len(bytes.Trim(v, "|-: \t\r\n\v\f")) == 0 {
			final = i
			if first == 0 {
				first = i
			}
			if len(v) > cols {
				v = bytes.TrimSpace(v)
				v = bytes.TrimSuffix(bytes.TrimPrefix(v, []byte("|")), []byte("|"))
				cols = max(cols, bytes.Count(v, []byte("|"))+1)
			}
		}
	}
	if first == 0 || cols > g.maxCells {
		return
	}
	fits := (g.maxCells - g.cells) / cols // rows, header included
	stop := min(lines.Len(), first+max(fits, 1))
	all := lines.Sliced(0, lines.Len())
	if g.rec != nil {
		// Whether it is a table is all that matters now, so leave out the rows
		// that cannot change that.
		stop = min(stop, final+1)
		if (len(all)-first)*cols > heavyCells {
			g.rec.tables = append(g.rec.tables, int32(all[0].Start))
		}
	}
	if stop < len(all) {
		p.SetLines(segments(all[:stop]))
	}
	parent, next := p.Parent(), p.NextSibling()
	t.ParagraphTransformer.Transform(p, r, pc)
	last := parent.LastChild()
	if next != nil {
		last = next.PreviousSibling()
	}
	table, ok := last.(*east.Table)
	if !ok {
		if stop < len(all) {
			p.SetLines(segments(all))
		}
		return
	}
	if g.rec != nil {
		return
	}
	if fits > 0 {
		g.cells += table.ChildCount() * len(table.Alignments)
		if stop == len(all) {
			return
		}
	} else {
		stop = 0 // not even the header fits
		if p.Parent() != nil {
			stop = p.Lines().Len() // text above the table
		}
	}
	rest := &sourceBlock{}
	rest.SetLines(segments(all[stop:]))
	rest.SetPos(all[stop].Start)
	parent.InsertAfter(parent, table, rest)
	if fits == 0 {
		parent.RemoveChild(parent, table)
	}
}

func segments(s []text.Segment) *text.Segments {
	out := text.NewSegments()
	out.AppendAll(s)
	return out
}

// --- our own inline nodes ---

type markNode struct{ ast.BaseInline }

var kindMark = ast.NewNodeKind("Mark")

func (*markNode) Kind() ast.NodeKind           { return kindMark }
func (n *markNode) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// scriptNode is ^superscript^ or ~subscript~.
type scriptNode struct {
	ast.BaseInline
	sub bool
	seg text.Segment
}

var kindScript = ast.NewNodeKind("Script")

func (*scriptNode) Kind() ast.NodeKind           { return kindScript }
func (n *scriptNode) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// mathNode holds a formula, delimiters included.
type mathNode struct {
	ast.BaseInline
	seg   text.Segment
	delim int // 1 for $, 2 for $$
}

var kindMath = ast.NewNodeKind("Math")

func (*mathNode) Kind() ast.NodeKind           { return kindMath }
func (n *mathNode) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

type mathBlock struct {
	ast.BaseBlock
	done bool
}

var kindMathBlock = ast.NewNodeKind("MathBlock")

func (*mathBlock) Kind() ast.NodeKind           { return kindMathBlock }
func (*mathBlock) IsRaw() bool                  { return true }
func (n *mathBlock) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// sourceBlock holds lines that are shown as they are, because a limit was
// reached.
type sourceBlock struct{ ast.BaseBlock }

var kindSource = ast.NewNodeKind("Source")

func (*sourceBlock) Kind() ast.NodeKind           { return kindSource }
func (*sourceBlock) IsRaw() bool                  { return true }
func (n *sourceBlock) Dump(src []byte, level int) { ast.DumpHelper(n, src, level, nil, nil) }

// pairs handles ==mark== and ~~strike~~, which need exactly two characters.
type pairs struct {
	char byte
	node func() ast.Node
}

func (p *pairs) IsDelimiter(b byte) bool { return b == p.char }
func (p *pairs) CanOpenCloser(opener, closer *parser.Delimiter) bool {
	return opener.Char == closer.Char
}
func (p *pairs) OnMatch(int) ast.Node { return p.node() }
func (p *pairs) Trigger() []byte      { return []byte{p.char} }
func (p *pairs) Parse(_ ast.Node, block text.Reader, pc parser.Context) ast.Node {
	before := block.PrecendingCharacter()
	line, seg := block.PeekLine()
	d := parser.ScanDelimiter(line, before, 2, p)
	if d == nil || d.OriginalLength != 2 || before == rune(p.char) {
		return nil
	}
	d.Segment = seg.WithStop(seg.Start + 2)
	block.Advance(2)
	pc.PushDelimiter(d)
	return d
}

// scripts handles ^x^ and ~x~. The content has no spaces, so "~5 to ~6" and
// "2^3 and 4^5" stay as they are.
type scripts struct{}

func (scripts) Trigger() []byte { return []byte{'^', '~'} }
func (scripts) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, seg := block.PeekLine()
	c := line[0]
	if seg.Padding > 0 || block.PrecendingCharacter() == rune(c) {
		return nil
	}
	for i := 1; i < len(line); i++ {
		switch b := line[i]; {
		case b == c:
			if i == 1 || i+1 < len(line) && line[i+1] == c {
				return nil
			}
			block.Advance(i + 1)
			return &scriptNode{sub: c == '~', seg: text.NewSegment(seg.Start+1, seg.Start+i)}
		case b == '^' || b == '~' || b == '[' || b == ']' || b == '`' || b == '$' || util.IsSpace(b):
			return nil
		}
	}
	return nil
}

type inlineMath struct{}

func (inlineMath) Trigger() []byte { return []byte{'$'} }
func (inlineMath) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	before := block.PrecendingCharacter()
	line, seg := block.PeekLine()
	if seg.Padding > 0 || before == '$' || unicode.IsLetter(before) || unicode.IsDigit(before) {
		return nil
	}
	n := 1
	if len(line) > 1 && line[1] == '$' {
		n = 2
	}
	if end := mathEnd(line, n); end > 0 {
		block.Advance(end)
		return &mathNode{seg: text.NewSegment(seg.Start, seg.Start+end), delim: n}
	}
	return nil
}

// mathEnd returns the offset just after the closing delimiter of n dollar
// signs, or 0. For a single $, the rules keep prices from becoming formulas.
func mathEnd(line []byte, n int) int {
	line = line[:min(len(line), maxInlineMath)]
	if len(line) < 2*n+1 || line[n] == '$' || n == 1 && util.IsSpace(line[1]) {
		return 0
	}
	for i := n; i < len(line); i++ {
		switch line[i] {
		case '\\':
			i++
		case '$':
			if n == 2 {
				if i+1 < len(line) && line[i+1] == '$' {
					return i + 2
				}
				return 0
			}
			if util.IsSpace(line[i-1]) {
				continue
			}
			if i+1 < len(line) {
				r, _ := utf8.DecodeRune(line[i+1:])
				if r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) {
					continue
				}
			}
			return i + 1
		}
	}
	return 0
}

// mathBlocks handles $$ ... $$ on lines of its own. A block that is never
// closed before the next blank line, or before the quote or list around it
// ends, is ordinary text.
type mathBlocks struct{}

var dollars = []byte("$$")

func (mathBlocks) Trigger() []byte { return []byte{'$'} }
func (mathBlocks) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	line, seg := r.PeekLine()
	pos := pc.BlockOffset()
	if pos < 0 || !bytes.HasPrefix(line[pos:], dollars) {
		return nil, parser.NoChildren
	}
	rest := bytes.TrimSpace(line[pos+2:])
	n := &mathBlock{}
	switch i := bytes.Index(rest, dollars); {
	case i > 0 && i == len(rest)-2:
		n.done = true
	case i >= 0 || !mathCloses(parent, r.Source(), seg.Stop, guardOf(pc)):
		return nil, parser.NoChildren
	}
	n.Lines().Append(seg)
	return n, parser.NoChildren
}

func (mathBlocks) Continue(node ast.Node, r text.Reader, _ parser.Context) parser.State {
	n := node.(*mathBlock)
	line, seg := r.PeekLine()
	if n.done || util.IsBlank(line) {
		return parser.Close
	}
	n.Lines().Append(seg)
	n.done = bytes.HasSuffix(bytes.TrimSpace(line), dollars)
	r.AdvanceToEOL()
	return parser.Continue | parser.NoChildren
}

func (mathBlocks) Close(ast.Node, text.Reader, parser.Context) {}
func (mathBlocks) CanInterruptParagraph() bool                 { return true }
func (mathBlocks) CanAcceptIndentedLine() bool                 { return false }

func mathCloses(parent ast.Node, src []byte, pos int, g *guard) bool {
	if pos < g.noMathUntil {
		return false
	}
	var around []ast.Node // containers, innermost first
	for n := parent; n != nil; n = n.Parent() {
		switch n.(type) {
		case *ast.Blockquote, *ast.ListItem, *east.DefinitionList, *east.Footnote:
			around = append(around, n)
		}
	}
	for pos < len(src) {
		end := len(src)
		if i := bytes.IndexByte(src[pos:], '\n'); i >= 0 {
			end = pos + i + 1
		}
		line, inside := within(around, src[pos:end])
		line = bytes.TrimSpace(line)
		if !inside || len(line) == 0 {
			break
		}
		if bytes.HasSuffix(line, dollars) {
			return true
		}
		pos = end
	}
	g.noMathUntil = pos
	return false
}

// within removes the quote marks and the indentation that a line needs to be
// inside all the given containers, and reports whether it has them.
func within(around []ast.Node, line []byte) ([]byte, bool) {
	col := 0
	for i := len(around) - 1; i >= 0; i-- {
		indent := 4
		switch n := around[i].(type) {
		case *ast.Blockquote:
			w, pos := util.IndentWidth(line, col)
			if w > 3 || pos >= len(line) || line[pos] != '>' {
				return nil, false
			}
			line, col = line[pos+1:], col+w+1
			if len(line) > 0 && line[0] == ' ' {
				line, col = line[1:], col+1
			}
			continue
		case *ast.ListItem:
			indent = n.Offset
		case *east.DefinitionList:
			indent = n.Offset
		}
		pos, _ := util.IndentPosition(line, col, indent)
		if pos < 0 {
			return nil, false
		}
		line, col = line[pos:], col+indent
	}
	return line, true
}

func blockParsers() parser.Option {
	p := util.Prioritized
	return parser.WithBlockParsers(
		p(headings{parser.NewSetextHeadingParser()}, 100),
		p(nested{definitions{extension.NewDefinitionListParser()}}, 101),
		p(descriptions{extension.NewDefinitionDescriptionParser()}, 102),
		p(parser.NewThematicBreakParser(), 200),
		p(nested{parser.NewListParser()}, 300),
		p(listItems{parser.NewListItemParser()}, 400),
		p(codeLines{parser.NewCodeBlockParser()}, 500),
		p(headings{parser.NewATXHeadingParser()}, 600),
		p(codeLines{parser.NewFencedCodeBlockParser()}, 700),
		p(mathBlocks{}, 750),
		p(nested{parser.NewBlockquoteParser()}, 800),
		p(parser.NewHTMLBlockParser(), 900),
		p(nested{footnoteBlocks{extension.NewFootnoteBlockParser()}}, 999),
		p(newParagraphs{parser.NewParagraphParser()}, 1000),
		p(parser.NewParagraphParser(), 1001),
	)
}

func paragraphTransformers() parser.Option {
	return parser.WithParagraphTransformers(
		util.Prioritized(references{parser.LinkReferenceParagraphTransformer}, 100),
		util.Prioritized(tables{extension.NewTableParagraphTransformer()}, 200),
	)
}

// indexParser finds the blocks, but does not look inside their text.
var indexParser = sync.OnceValue(func() parser.Parser {
	return parser.NewParser(blockParsers(), paragraphTransformers())
})

// markdown is the full parser. Like indexParser, it is safe for concurrent use.
var markdown = sync.OnceValue(func() parser.Parser {
	p := util.Prioritized
	quotes := extension.WithTypographicSubstitutions(map[extension.TypographicPunctuation][]byte{
		extension.LeftSingleQuote:  []byte("‘"),
		extension.RightSingleQuote: []byte("’"),
		extension.LeftDoubleQuote:  []byte("“"),
		extension.RightDoubleQuote: []byte("”"),
		extension.EnDash:           []byte("–"),
		extension.EmDash:           []byte("—"),
		extension.Ellipsis:         []byte("…"),
		extension.Apostrophe:       []byte("’"),
		extension.LeftAngleQuote:   nil,
		extension.RightAngleQuote:  nil,
	})
	return parser.NewParser(
		blockParsers(),
		parser.WithInlineParsers(
			p(inlineGuard{}, -1),
			p(extension.NewTaskCheckBoxParser(), 0),
			p(counted(parser.NewCodeSpanParser()), 100),
			p(footnoteLinks{}, 101),
			p(counted(inlineMath{}), 150),
			p(limited{links{parser.NewLinkParser()},
				func(g *guard) bool { return g.brackets < maxDelims },
				func(g *guard, _ bool) { g.brackets++ }}, 200),
			p(counted(parser.NewAutoLinkParser()), 300),
			p(limited{parser.NewRawHTMLParser(),
				func(g *guard) bool { return g.htmlFails < maxHTMLFails },
				func(g *guard, matched bool) {
					if !matched {
						g.htmlFails++
					}
				}}, 400),
			p(counted(scripts{}), 450),
			p(limitDelims(parser.NewEmphasisParser()), 500),
			p(limitDelims(&pairs{'~', func() ast.Node { return east.NewStrikethrough() }}), 500),
			p(limitDelims(&pairs{'=', func() ast.Node { return &markNode{} }}), 500),
			p(counted(extension.NewLinkifyParser()), 999),
			p(limited{extension.NewTypographerParser(quotes),
				func(*guard) bool { return true }, func(*guard, bool) {}}, 9999),
		),
		paragraphTransformers(),
		parser.WithASTTransformers(p(extension.NewTableASTTransformer(), 0)),
	)
})

// splitFront returns where the frontmatter starts and ends. start == end
// means there is none. A byte order mark is skipped.
func splitFront(src string) (start, end int) {
	if len(src) >= 3 && src[:3] == "\ufeff" {
		start = 3
	}
	pos, first := start, true
	for pos < len(src) {
		next := len(src)
		for i := pos; i < len(src); i++ {
			if src[i] == '\n' {
				next = i + 1
				break
			}
		}
		line := src[pos:next]
		for len(line) > 0 && (line[len(line)-1] == '\n' || line[len(line)-1] == '\r' ||
			line[len(line)-1] == ' ' || line[len(line)-1] == '\t') {
			line = line[:len(line)-1]
		}
		if first && line != "---" {
			break
		}
		if !first && (line == "---" || line == "...") {
			return start, next
		}
		pos, first = next, false
	}
	return start, start
}

// lineIndex turns byte offsets into line numbers.
type lineIndex struct {
	src   []byte
	marks []int32 // newlines before each multiple of lineStride
}

const lineStride = 512

func newLineIndex(src []byte) *lineIndex {
	x := &lineIndex{src: src, marks: make([]int32, 0, len(src)/lineStride+1)}
	n := 0
	for i := 0; i <= len(src); i += lineStride {
		x.marks = append(x.marks, int32(n))
		n += bytes.Count(src[i:min(i+lineStride, len(src))], []byte{'\n'})
	}
	return x
}

func (x *lineIndex) at(pos int) int {
	pos = min(max(pos, 0), len(x.src))
	m := pos / lineStride
	return int(x.marks[m]) + bytes.Count(x.src[m*lineStride:pos], []byte{'\n'})
}

// start returns the offset of the first byte of the line that holds pos.
func (x *lineIndex) start(pos int) int {
	return bytes.LastIndexByte(x.src[:min(pos, len(x.src))], '\n') + 1
}

// nodeStart returns the offset where a block node begins, or -1.
func nodeStart(n ast.Node) int {
	pos := n.Pos()
	if n.Kind() == east.KindDefinitionList && n.FirstChild() != nil {
		return nodeStart(n.FirstChild()) // it reports its first ":" instead
	}
	if n.Type() == ast.TypeBlock && n.Lines() != nil && n.Lines().Len() > 0 {
		// A setext heading reports its underline, so the text comes first.
		if s := n.Lines().At(0).Start; pos < 0 || s < pos {
			pos = s
		}
	}
	if pos < 0 && n.Type() == ast.TypeBlock {
		if c := n.FirstChild(); c != nil && c.Type() == ast.TypeBlock {
			return nodeStart(c)
		}
	}
	return pos
}

// unescape resolves backslash escapes and character references.
func unescape(b []byte) []byte {
	if bytes.IndexByte(b, '\\') < 0 && bytes.IndexByte(b, '&') < 0 {
		return b
	}
	out := make([]byte, 0, len(b))
	for i := 0; i < len(b); i++ {
		switch {
		case b[i] == '\\' && i+1 < len(b) && util.IsPunct(b[i+1]):
			i++
			out = append(out, b[i])
			continue
		case b[i] == '&':
			if n := bytes.IndexByte(b[i:min(i+40, len(b))], ';'); n > 1 {
				ref := b[i : i+n+1]
				if ref[1] == '#' {
					ref = util.ResolveNumericReferences(ref)
				} else {
					ref = util.ResolveEntityNames(ref)
				}
				if !bytes.Equal(ref, b[i:i+n+1]) {
					out = append(out, ref...)
					i += n
					continue
				}
			}
		}
		out = append(out, b[i])
	}
	return out
}
