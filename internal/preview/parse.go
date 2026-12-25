package preview

import (
	"bytes"
	"context"
	"crypto/sha256"
	"sort"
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
	maxPadCells   = 1000000 // empty table cells added to short rows, per document
	maxInlineMath = 1000    // bytes between two dollar signs
)

// canceled is the panic value that carries a context error out of goldmark,
// which has no way to stop early. Render recovers it.
type canceled struct{ err error }

// guard is the per-parse state shared by the wrappers below.
type guard struct {
	ctx         context.Context
	calls       int
	delims      int
	brackets    int
	htmlFails   int
	footnotes   int
	padCells    int
	noMathUntil int // no closing "$$" line exists before this offset
}

var guardKey = parser.NewContextKey()

func (g *guard) tick() {
	g.calls++
	if g.calls&255 == 0 {
		if err := g.ctx.Err(); err != nil {
			panic(canceled{err})
		}
	}
}

func guardOf(pc parser.Context) *guard { return pc.Get(guardKey).(*guard) }

// guardReader lets the block phase of the parser be canceled.
type guardReader struct {
	text.Reader
	g *guard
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
	if !l.allow(g) {
		return nil
	}
	n := l.InlineParser.Parse(parent, block, pc)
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
	if len(pc.OpenedBlocks()) > maxOpenBlocks {
		return nil, parser.NoChildren
	}
	return n.BlockParser.Open(parent, r, pc)
}

type footnoteBlocks struct{ parser.BlockParser }

func (f footnoteBlocks) Open(parent ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
	g := guardOf(pc)
	if g.footnotes >= maxFootnotes {
		return nil, parser.NoChildren
	}
	n, state := f.BlockParser.Open(parent, r, pc)
	if n != nil {
		g.footnotes++
	}
	return n, state
}

// tables skips tables whose short rows would be padded to a huge cell count.
type tables struct{ parser.ParagraphTransformer }

func (t tables) Transform(p *ast.Paragraph, r text.Reader, pc parser.Context) {
	lines := p.Lines()
	cols, size := 0, 0
	for i := range lines.Len() {
		seg := lines.At(i)
		size += seg.Len()
		if seg.Len() <= cols {
			continue
		}
		v := seg.Value(r.Source())
		if len(bytes.Trim(v, "|-: \t\r\n")) == 0 {
			cols = max(cols, bytes.Count(v, []byte("|"))+1)
		}
	}
	if extra := cols*lines.Len() - size; extra > 0 {
		g := guardOf(pc)
		if g.padCells+extra > maxPadCells {
			return
		}
		g.padCells += extra
	}
	t.ParagraphTransformer.Transform(p, r, pc)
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
// closed before the next blank line is ordinary text.
type mathBlocks struct{}

var dollars = []byte("$$")

func (mathBlocks) Trigger() []byte { return []byte{'$'} }
func (mathBlocks) Open(_ ast.Node, r text.Reader, pc parser.Context) (ast.Node, parser.State) {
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
	case i >= 0 || !mathCloses(r.Source(), seg.Stop, guardOf(pc)):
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

func mathCloses(src []byte, pos int, g *guard) bool {
	if pos < g.noMathUntil {
		return false
	}
	for pos < len(src) {
		end := len(src)
		if i := bytes.IndexByte(src[pos:], '\n'); i >= 0 {
			end = pos + i + 1
		}
		line := bytes.TrimSpace(src[pos:end])
		if len(bytes.TrimLeft(line, "> \t")) == 0 {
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

// markdown is the parser. It is safe for concurrent use.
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
	always := func(*guard) bool { return true }
	ignore := func(*guard, bool) {}
	return parser.NewParser(
		parser.WithBlockParsers(
			p(parser.NewSetextHeadingParser(), 100),
			p(nested{extension.NewDefinitionListParser()}, 101),
			p(extension.NewDefinitionDescriptionParser(), 102),
			p(parser.NewThematicBreakParser(), 200),
			p(nested{parser.NewListParser()}, 300),
			p(parser.NewListItemParser(), 400),
			p(parser.NewCodeBlockParser(), 500),
			p(parser.NewATXHeadingParser(), 600),
			p(parser.NewFencedCodeBlockParser(), 700),
			p(mathBlocks{}, 750),
			p(nested{parser.NewBlockquoteParser()}, 800),
			p(parser.NewHTMLBlockParser(), 900),
			p(nested{footnoteBlocks{extension.NewFootnoteBlockParser()}}, 999),
			p(parser.NewParagraphParser(), 1000),
		),
		parser.WithInlineParsers(
			p(inlineGuard{}, -1),
			p(extension.NewTaskCheckBoxParser(), 0),
			p(parser.NewCodeSpanParser(), 100),
			p(extension.NewFootnoteParser(), 101),
			p(inlineMath{}, 150),
			p(limited{parser.NewLinkParser(),
				func(g *guard) bool { return g.brackets < maxDelims },
				func(g *guard, _ bool) { g.brackets++ }}, 200),
			p(parser.NewAutoLinkParser(), 300),
			p(limited{parser.NewRawHTMLParser(),
				func(g *guard) bool { return g.htmlFails < maxHTMLFails },
				func(g *guard, matched bool) {
					if !matched {
						g.htmlFails++
					}
				}}, 400),
			p(scripts{}, 450),
			p(limitDelims(parser.NewEmphasisParser()), 500),
			p(limitDelims(&pairs{'~', func() ast.Node { return east.NewStrikethrough() }}), 500),
			p(limitDelims(&pairs{'=', func() ast.Node { return &markNode{} }}), 500),
			p(extension.NewLinkifyParser(), 999),
			p(limited{extension.NewTypographerParser(quotes), always, ignore}, 9999),
		),
		parser.WithParagraphTransformers(
			p(parser.LinkReferenceParagraphTransformer, 100),
			p(tables{extension.NewTableParagraphTransformer()}, 200),
		),
		parser.WithASTTransformers(
			p(extension.NewTableASTTransformer(), 0),
			p(extension.NewFootnoteASTTransformer(), 999),
		),
	)
})

// parse returns the tree of body and the parser context with its references.
func parse(ctx context.Context, body []byte) (ast.Node, parser.Context) {
	g := &guard{ctx: ctx}
	pc := parser.NewContext()
	pc.Set(guardKey, g)
	root := markdown().Parse(&guardReader{text.NewReader(body), g}, parser.WithContext(pc))
	return root, pc
}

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

// refsKey sums up everything outside a block that can change how it looks:
// link definitions and footnote numbers. It is a short hash, because it goes
// into the cache key of every block.
func refsKey(root ast.Node, pc parser.Context) string {
	var all []string
	for _, r := range pc.References() {
		all = append(all, string(r.Label())+"\x00"+string(r.Destination()))
	}
	sort.Strings(all)
	var b bytes.Buffer
	for _, s := range all {
		b.WriteString(s)
		b.WriteByte(1)
	}
	if list, ok := root.LastChild().(*east.FootnoteList); ok {
		for f := list.FirstChild(); f != nil; f = f.NextSibling() {
			b.WriteByte(2)
			b.Write(f.(*east.Footnote).Ref)
		}
	}
	sum := sha256.Sum256(b.Bytes())
	return string(sum[:])
}
