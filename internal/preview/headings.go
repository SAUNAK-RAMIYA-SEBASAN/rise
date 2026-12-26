package preview

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
)

// Heading is one heading of a document, for an outline.
type Heading struct {
	Level int    // 1 to 6
	Text  string // plain and sanitized
	Line  int    // 0-based source line
}

// Headings returns the headings that Preview shows, in source order. It stops
// soon after ctx ends, returning its error.
func Headings(ctx context.Context, src string) (out []Heading, err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	defer func() {
		switch p := recover().(type) {
		case nil:
		case canceled:
			out, err = nil, p.err
		default:
			out, err = nil, fmt.Errorf("headings failed: %v", p)
		}
	}()
	ix := buildIndex(ctx, src, partTarget)
	shown := map[int32]bool{} // positions of the footnotes that are
	for _, i := range ix.order {
		shown[ix.notes[i].pos] = true
	}
	g := newGuard(ctx, len(ix.src))
	var batch []byte
	var in []inBatch
	flush := func() {
		g.check()
		ix.headingTexts(g, batch, out, in)
		batch, in = batch[:0], in[:0]
	}
	for i, h := range ix.headings {
		if i&1023 == 0 {
			g.check()
		}
		if h.note > 0 && !shown[h.note-1] {
			continue
		}
		raw := ix.body[h.start:h.end]
		if h.joined != "" {
			raw = []byte(h.joined)
		}
		raw = bytes.TrimSpace(raw)
		plain := string(raw)
		if h.breaks {
			plain = strings.ReplaceAll(plain, breakMark, `\`)
		}
		safe, _ := safeText(plain)
		out = append(out, Heading{Level: int(h.level), Text: safe, Line: ix.lineAt(int(h.start))})
		if h.breaks || bytes.ContainsFunc(raw, func(r rune) bool {
			return r != ' ' && r != ',' && r < 0x80 && (r|0x20 < 'a' || r|0x20 > 'z') && (r < '0' || r > '9')
		}) {
			batch = append(append(append(batch, "# "...), raw...), " #\n"...)
			if in = append(in, inBatch{len(out) - 1, h.breaks}); len(batch) > partTarget {
				flush()
			}
		}
	}
	if len(in) > 0 {
		flush()
	}
	return out, nil
}

// inBatch is a heading whose markup is to be removed.
type inBatch struct {
	at     int  // in the result
	breaks bool // it has a breakMark
}

// headingTexts parses headings, one per line of src, and sets their text in
// out without the markup.
func (ix *index) headingTexts(g *guard, src []byte, out []Heading, in []inBatch) {
	g.ix, g.base, g.noMathUntil, g.noteList = ix, 0, 0, nil
	pc := pieceContext{parser.NewContext(), ix.refs}
	pc.Set(guardKey, g)
	src = src[:len(src):len(src)]
	n := markdown().Parse(&guardReader{text.NewReader(src), g, pc}, parser.WithContext(pc)).FirstChild()
	for _, h := range in {
		if n == nil || n.Kind() != ast.KindHeading {
			return // the text with markup will do
		}
		var b strings.Builder
		plainInline(&b, n, src, h.breaks)
		whole := b.String()
		if h.breaks {
			whole = strings.ReplaceAll(whole, breakMark, `\`) // in code, where it is no break
		}
		if s, _ := safeText(strings.Join(strings.Fields(whole), " ")); s != "" {
			out[h.at].Text = s
		}
		n = n.NextSibling()
	}
}

// plainInline writes the text in n: no markers, and no link targets. With
// breaks, a breakMark in text is a line break.
func plainInline(b *strings.Builder, n ast.Node, src []byte, breaks bool) {
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		switch c := c.(type) {
		case *ast.Text:
			v := c.Segment.Value(src)
			if !c.IsRaw() && n.Kind() != ast.KindCodeSpan {
				v = unescape(v)
				if breaks {
					v = bytes.ReplaceAll(v, []byte(breakMark), nil)
				}
			}
			b.Write(v)
			if c.SoftLineBreak() || c.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(c.Value)
		case *ast.AutoLink:
			b.Write(c.Label(src))
		case *ast.RawHTML:
			for i := range c.Segments.Len() {
				seg := c.Segments.At(i)
				b.Write(seg.Value(src))
			}
		case *scriptNode:
			b.WriteString(script(string(unescape(c.seg.Value(src))), c.sub))
		case *mathNode:
			raw := c.seg.Value(src)
			if s, ok := mathText(string(raw[c.delim : len(raw)-c.delim])); ok && s != "" {
				b.WriteString(s)
			} else {
				b.Write(raw)
			}
		case *east.FootnoteLink:
			b.WriteString("[" + strconv.Itoa(c.Index) + "]")
		default:
			plainInline(b, c, src, breaks)
		}
	}
}
