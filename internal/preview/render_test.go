package preview

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

func renderDoc(t testing.TB, src string, width int, c *Cache) *Document {
	t.Helper()
	d, err := Render(context.Background(), src, Options{Width: width, Theme: term.NewTheme()}, c)
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	return d
}

// flatDoc is a document with every part laid out, as one list of blocks.
type flatDoc struct {
	laid
	doc  *Document
	main int // blocks[:main] are not footnotes
}

func (f *flatDoc) lineAt(y int) int { return f.doc.lineAt(f.doc.move(place{}, y)) }

func flat(d *Document) *flatDoc {
	f := &flatDoc{doc: d}
	for i := range d.sections {
		l := d.lay(i)
		for _, b := range l.blocks {
			b.top += f.rows
			b.firstLink += f.links
			f.blocks = append(f.blocks, b)
		}
		f.rows += l.rows
		f.links += l.links
		if i < d.main {
			f.main = len(f.blocks)
		}
	}
	return f
}

// mustRender renders all of src.
func mustRender(t testing.TB, src string, width int, c *Cache) *flatDoc {
	t.Helper()
	return flat(renderDoc(t, src, width, c))
}

// dump returns every row as "line: text".
func dump(d *flatDoc) string {
	var out []string
	for y := range d.rows {
		s := ""
		if _, r := d.row(y); r != nil {
			s = r.text()
		}
		out = append(out, strings.TrimRight(fmt.Sprintf("%d: %s", d.lineAt(y), s), " "))
	}
	return strings.Join(out, "\n")
}

func check(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// lines joins its arguments, to keep expected screens readable.
func lines(s ...string) string { return strings.Join(s, "\n") }

func TestPlain(t *testing.T) {
	tests := []struct {
		name, src string
		width     int
		want      string
	}{
		{"empty", "", 40, ""},
		{"blank lines only", "\n\n\r\n", 40, ""},
		{"no final newline", "a", 40, "a"},
		{"headings", "# One\n\nTwo\n---\n### Three\n#### Four\n###### Six #", 40,
			lines("One", "═══", "", "Two", "───", "", "Three", "┄┄┄┄┄", "", "Four", "", "Six")},
		{"paragraph wraps at spaces", "aa bbb cc dddd", 6, lines("aa bbb", "cc", "dddd")},
		{"long word splits", "a bcdefghij", 4, lines("a", "bcde", "fghi", "j")},
		{"hard and soft breaks", "a  \nb\\\nc\nd", 40, lines("a", "b", "c d")},
		{"wide characters wrap anywhere", "中文字符", 5, lines("中文", "字符")},
		{"tight list", "- a\n- b\n  - c\n    - d\n", 40, lines("• a", "• b", "  ◦ c", "    • d")},
		{"loose list", "- a\n\n- b\n\n  more\n", 40, lines("• a", "", "• b", "", "  more")},
		{"hanging indent", "- aa bb cc dd ee ff gg hh", 12, lines("• aa bb cc", "  dd ee ff", "  gg hh")},
		{"ordered list aligns", "9. a\n10. b", 40, lines(" 9. a", "10. b")},
		{"ordered with paren", "3) a", 40, "3) a"},
		{"empty item", "- \n- b", 40, lines("•", "• b")},
		{"task list", "- [ ] a\n- [x] b\n- c [x]", 40, lines("[ ] a", "[x] b", "• c [x]")},
		{"ordered task", "1. [x] a", 40, "1. [x] a"},
		{"quote", "> a\n> > b\n>\n> c", 40, lines("▌ a", "▌", "▌ ▌ b", "▌", "▌ c")},
		{"empty quote", ">", 40, "▌"},
		{"strike and mark", "~~a~~ ==b== a == b", 40, "~~a~~ ==b== a == b"},
		{"emphasis", "*a* **b** ***c*** snake_case_name", 40, "a b c snake_case_name"},
		{"scripts", "x^2^ H~2~O x^a?^ y~Q~", 40, "x² H₂O x^(a?) y_(Q)"},
		{"not scripts", "~5 to ~6, 2^3 and 4^5", 40, "~5 to ~6, 2^3 and 4^5"},
		{"quotes and dashes", `"a" 'b' it's -- c --- d...`, 40, "“a” ‘b’ it’s – c — d…"},
		{"guillemets are left alone", "a << b >> c", 40, "a << b >> c"},
		{"escapes", `\*a\* &amp; &lt; &#65; &nope; \&amp;`, 40, "*a* & < A &nope; &amp;"},
		{"code span", "a `b  *c* -- $x$ \"q\"` d", 40, "a `b  *c* -- $x$ \"q\"` d"},
		{"fenced code", "```go\nif a {\n\tb  \"c\" -- $x$ ==y==\n}\n```", 40,
			lines("╭─ go", "│ if a {", "│     b  \"c\" -- $x$ ==y==", "│ }", "╰─")},
		{"indented code", "    a\n\n    b", 40, lines("╭─", "│ a", "│", "│ b", "╰─")},
		{"unclosed fence", "```\na", 40, lines("╭─", "│ a", "╰─")},
		{"mermaid", "```mermaid\ngraph TD\n```", 40, lines("╭─ mermaid", "│ graph TD", "╰─", "Not drawn: it is empty")},
		{"long code line", "```\nabcdefghijklmnopqrstu\n```", 12,
			lines("╭─", "│ abcdefghij", "┊ klmnopqrst", "┊ u", "╰─")},
		{"rule", "***", 5, "─────"},
		{"html block", "<div onclick=\"x\">\n  <b>hi</b>\n</div>", 40, lines("<div onclick=\"x\">", "  <b>hi</b>", "</div>")},
		{"html comment", "<!-- a\nb -->", 40, lines("<!-- a", "b -->")},
		{"inline html", "a <b class='x'>c</b> <script>d</script>", 60, "a <b class='x'>c</b> <script>d</script>"},
		{"image", "![alt *text*](pic.png)", 40, "[image: alt text] (pic.png)"},
		{"definition list", "Term\n: One\n: Two\n\nNext\n: Three", 40,
			lines("Term", ": One", ": Two", "", "Next", ": Three")},
		{"footnote", "a[^x] b[^x]\n\n[^x]: Note\n\nc", 40,
			lines("a[1] b[1]", "", "c", "", "────────────────────", "", "[1] Note")},
		{"undefined footnote", "a[^nope] [^x][^y]", 40, "a[^nope] [^x][^y]"},
		{"unused footnote", "a\n\n[^x]: Note", 40, "a"},
		{"footnotes are numbered by use", "[^b] [^a]\n\n[^a]: A\n[^b]: B", 40,
			lines("[1] [2]", "", "────────────────────", "", "[1] B", "", "[2] A")},
		{"footnote that refers to itself", "a[^x]\n\n[^x]: see [^x]", 40,
			lines("a[1]", "", "────────────────────", "", "[1] see [1]")},
		{"footnote defined twice", "a[^x]\n\n[^x]: One\n\n[^x]: Two", 40,
			lines("a[1]", "", "────────────────────", "", "[1] One")},
		{"footnote after an exclamation mark", "a![^x] ![^y] !\n\n[^x]: Note", 40,
			lines("a![1] ![^y] !", "", "────────────────────", "", "[1] Note")},
		{"broken footnote links", "[^x [^] [^ ![ [^x\\] [^x\n]\n\n[^x]: Note", 40, "[^x [^] [^ ![ [^x] [^x ]"},
		{"frontmatter", "---\ntitle: x\n---\n# H", 40, lines("---", "title: x", "---", "", "H", "═")},
		{"frontmatter crlf", "---\r\na: 1\r\n---\r\nb", 40, lines("---", "a: 1", "---", "", "b")},
		{"unclosed frontmatter", "---\ntitle: x\n", 10, lines("──────────", "", "title: x")},
		{"frontmatter not first", "\n---\na\n---\n", 10, lines("──────────", "", "a", "─")},
		{"crlf", "a\r\nb\r\n\r\n- c\r\n", 40, lines("a b", "", "• c")},
		{"mixed endings", "a\nb\r\n\nc\n\r\nd", 40, lines("a b", "", "c", "", "d")},
		{"lone cr", "a\rb", 40, "a␍b"},
		{"tab in text", "a\tb", 40, "a b"},
		{"byte order mark", "\ufeff# H", 40, lines("H", "═")},
		{"inline math", `$\alpha \le \beta$, $\sqrt{x}$, $\frac{a}{b}$`, 40, "α ≤ β, √x, a/b"},
		{"money is not math", "$5 and $10, $5-$10, US$5 or 6$", 60, "$5 and $10, $5-$10, US$5 or 6$"},
		{"unclosed math", "a $x + *y*", 40, "a $x + y"},
		{"unsupported math", `$\foo{a}*b*c$`, 40, `$\foo{a}*b*c$`},
		{"block math", "$$\nE = mc^2\n$$", 40, "    E = mc²"},
		{"one-line block math", "$$x_1$$", 40, "    x₁"},
		{"unsupported block math", "$$\n\\begin{x} a * b * c\n$$", 40, lines("$$", "\\begin{x} a * b * c", "$$")},
		{"unclosed block math", "$$\na\n\nb", 40, lines("$$ a", "", "b")},
		{"block math after text", "text\n$$\nx\n$$\nmore", 40, lines("text", "", "    x", "", "more")},
		{"open quote does not leak", "\"a\n\nb\" c", 40, lines("“a", "", "b\" c")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { check(t, Plain(tt.src, tt.width), tt.want) })
	}
}

func TestLinks(t *testing.T) {
	tests := []struct{ name, src, want, url string }{
		{"differs", "[a](http://b.c)", "a (http://b.c)", "http://b.c"},
		{"same", "[http://b.c](http://b.c)", "http://b.c", "http://b.c"},
		{"looks alike", "[http://good.com](http://evil.com)", "http://good.com (http://evil.com)", "http://evil.com"},
		{"reference", "[a][r]\n\n[r]: /x 'title'", "a (/x)", "/x"},
		{"autolink", "<http://b.c>", "http://b.c", "http://b.c"},
		{"bare url", "see https://b.c/d.", "see https://b.c/d.", "https://b.c/d"},
		{"www", "www.b.com", "www.b.com", "http://www.b.com"},
		{"mail", "<me@b.com>", "me@b.com", "mailto:me@b.com"},
		{"script target", "[a](javascript:alert)", "a (javascript:alert)", "javascript:alert"},
		{"empty text", "[](/x)", " (/x)", "/x"},
		{"empty target", "[a]()", "a ()", ""},
		{"escaped target", `[a](b\_c&amp;d)`, "a (b_c&d)", "b_c&d"},
		{"control in target", "[a](<x\x1b]0;t\x07y>)", "a (x␛]0;t␇y)", "x\x1b]0;t\x07y"},
		{"escape by entity", `[a&#27;\[31m](x&#x202e;y)`, "a␛[31m (x\ufffdy)", "x\u202ey"},
		{"inner bracket is the link", "[a&#27;[31m](x&#x202e;y)", "[a␛31m (x\ufffdy)", "x\u202ey"},
		{"image in link", "[![i](p.png)](/x)", "[image: i] (p.png) (/x)", "/x"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := mustRender(t, tt.src, 80, nil)
			got := ""
			for _, r := range d.blocks[0].rows {
				got += r.text()
			}
			check(t, got, strings.TrimLeft(tt.want, " "))
			if tt.url == "" {
				if d.links != 0 {
					t.Error("a link without a target is clickable")
				}
				return
			}
			if d.links != 1 || d.blocks[0].links[0].url != tt.url {
				t.Errorf("links = %+v, want %q", d.blocks[0].links, tt.url)
			}
		})
	}
}

// TestManyReferences has more definitions in one paragraph than are parsed at
// a time. Titles fall on both sides of each cut.
func TestManyReferences(t *testing.T) {
	for _, tt := range []struct{ name, def string }{
		{"one line", "[r%d]: /%d\n"},
		{"title below", "[r%d]: /%d\n  'title'\n"},
		{"three lines", "[r%d]:\n/%d\n'title'\n"},
		{"long title", "[r%d]: /%d 'a\nb\nc\nd\ne\nf'\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const n = 3 * maxRefLines
			var src strings.Builder
			for i := range n {
				fmt.Fprintf(&src, tt.def, i, i)
			}
			src.WriteString("tail [r0]\n\n")
			for i := range n {
				fmt.Fprintf(&src, "[r%d]\n\n", i)
			}
			d := mustRender(t, src.String(), 80, nil)
			if len(d.blocks) != n+1 {
				t.Fatalf("%d blocks, want %d", len(d.blocks), n+1)
			}
			check(t, d.blocks[0].rows[0].text(), "tail r0 (/0)")
			if want := strings.Count(tt.def, "\n") * n; d.blocks[0].line != want {
				t.Errorf("text after the definitions is at line %d, want %d", d.blocks[0].line, want)
			}
			for i := range n {
				check(t, d.blocks[i+1].rows[0].text(), fmt.Sprintf("r%d (/%d)", i, i))
			}
		})
	}
	// Without definitions, or after the last one, nothing is lost.
	text := strings.Repeat("[x] y\n", 3*maxRefLines)
	for _, src := range []string{text, "[a]: b\n" + text} {
		if got := strings.Count(Plain(src, 80), "[x] y"); got != 3*maxRefLines {
			t.Errorf("%d lines of text left, want %d", got, 3*maxRefLines)
		}
	}
}

func TestSourceLines(t *testing.T) {
	src := lines(
		"---", // 0
		"t: 1",
		"---",
		"# Head", // 3
		"",
		"para one", // 5
		"para two",
		"",
		"- item", // 8
		"- next",
		"",
		"  loose", // 11
		"",
		"```", // 13
		"code",
		"more",
		"```",
		"",
		"[^n]: Note", // 18
		"",
		"| a | b |", // 20
		"|---|---|",
		"| c | d |",
		"",
		"Set",
		"===", // 25
		"",
		"> q[^n]", // 27
		">",
		"> r",
	)
	want := lines(
		"0: ---", "1: t: 1", "2: ---", "3:",
		"3: Head", "3: ════", "5:",
		"5: para one", "6: para two", "8:",
		"8: • item", "9:", "9: • next", "11:", "11:   loose", "13:",
		"13: ╭─ [copy]", "14: │ code", "15: │ more", "15: ╰─", "20:",
		"20: a │ b", "21: ──┼──", "22: c │ d", "24:",
		"24: Set", "24: ═══", "27:",
		"27: ▌ q[1]", "29: ▌", "29: ▌ r", "18:",
		"18: ──────────", "18:", "18: [1] Note",
	)
	check(t, dump(mustRender(t, src, 10, nil)), want)
	crlf := mustRender(t, strings.ReplaceAll(src, "\n", "\r\n"), 10, nil)
	check(t, dump(crlf), want)
}

func TestTables(t *testing.T) {
	src := "| L | Center | R |\n|:--|:-:|--:|\n| a | b | c |\n| long cell | x \\| y | `q` |\n| short |"
	check(t, Plain(src, 60), lines(
		"L         │ Center │   R",
		"──────────┼────────┼────",
		"a         │   b    │   c",
		"long cell │ x | y  │ `q`",
		"short     │        │"))

	src = "| Name | Text |\n|---|---|\n| a | one two three four five |"
	check(t, Plain(src, 18), lines(
		"Name │ Text",
		"─────┼────────────", // 18 cells
		"a    │ one two",
		"     │ three four",
		"     │ five"))

	src = "| A | B | C |\n|---|---|---|\n| aaaa | bbbb | cccc |\n| 1 | [2](/x) | |"
	check(t, Plain(src, 12), lines("A: aaaa", "B: bbbb", "C: cccc", "", "A: 1", "B: 2 (/x)", "C:"))
	check(t, Plain("| Aaaa | Bbbb |\n|---|---|", 6), lines("Aaaa", "Bbbb"))
}

func TestTableNeverTooWide(t *testing.T) {
	src := "| 名前 | b | ccccccccccccc |\n|---|---|---|\n| 中文字符中文 | 👩‍💻👩‍💻 | c c c c c c c |"
	for width := 1; width < 60; width++ {
		for _, b := range mustRender(t, src, width, nil).blocks {
			for _, r := range b.rows {
				if int(r.w) > max(width, 2) {
					t.Fatalf("width %d: row %q takes %d cells", width, r.text(), r.w)
				}
			}
		}
	}
}

func TestShrink(t *testing.T) {
	w := []int{2, 50, 10}
	if !shrink(w, 30) || w[0] != 2 || w[1] != 18 || w[2] != 10 {
		t.Errorf("widths = %v", w)
	}
	if shrink([]int{5, 5}, 5) {
		t.Error("columns below the minimum were accepted")
	}
}

func TestWideContentIsCentered(t *testing.T) {
	d := mustRender(t, "text\n\n```\nshort\n```\n\n```\n"+strings.Repeat("x", 148)+"\n```\n\n    "+strings.Repeat("y", 500), 200, nil)
	for i, want := range []int32{50, 50, 25, 0} {
		if got := d.blocks[i].left; got != want {
			t.Errorf("block %d starts at %d, want %d", i, got, want)
		}
	}
	for _, r := range mustRender(t, strings.Repeat("word ", 100), 200, nil).blocks[0].rows {
		if r.w > maxTextWidth {
			t.Errorf("text row takes %d cells", r.w)
		}
	}
}

// TestCache checks that only the index is reused: for the same text at any
// width, and never for another text.
func TestCache(t *testing.T) {
	c := NewCache()
	src := "first\n\nsecond [a]\n\nthird"
	a := renderDoc(t, src, 40, c)
	if same := renderDoc(t, strings.Clone(src), 5, c); same.ix != a.ix {
		t.Error("the same text was indexed again")
	} else if got := flat(same).blocks[1].rows[0].text(); got != "secon" {
		t.Errorf("the layout has another width: %q", got)
	}
	if b := renderDoc(t, "new\n\n"+src, 40, c); b.ix == a.ix {
		t.Error("another text got the old index")
	}
	// A definition elsewhere changes what the same text means.
	d := mustRender(t, src+"\n\n[a]: /x", 40, c)
	if got := d.blocks[1].rows[0].text(); got != "second a (/x)" {
		t.Errorf("stale block: %q", got)
	}
	e := mustRender(t, src+"\n\n[a]: /y", 40, c)
	if got := e.blocks[1].rows[0].text(); got != "second a (/y)" {
		t.Errorf("stale block: %q", got)
	}
}

func TestCacheFootnoteNumbers(t *testing.T) {
	c := NewCache()
	notes := "\n\n[^a]: A\n\n[^b]: B"
	mustRender(t, "x[^a]\n\ny[^b]"+notes, 40, c)
	d := mustRender(t, "z[^b]\n\nx[^a]\n\ny[^b]"+notes, 40, c)
	if got := d.blocks[1].rows[0].text(); got != "x[2]" {
		t.Errorf("stale number: %q", got)
	}
}

func TestCacheConcurrent(t *testing.T) {
	c := NewCache()
	done := make(chan error)
	for g := range 8 {
		go func() {
			var err error
			for i := range 50 {
				// Half of them share a text, so that they lay out one index.
				src := fmt.Sprintf("a %d[^1]\n\n[b](/%d) [c]\n\n| x |\n|---|\n| %d |\n\n[c]: d\n\n[^1]: e", i%7, i, g/4)
				d, e := Render(context.Background(), src, Options{Width: 40}, c)
				if e != nil {
					err = e
				} else if got := flat(d).blocks[1].rows[0].text(); got != fmt.Sprintf("b (/%d) c (d)", i) {
					err = errors.New("wrong text: " + got)
				}
			}
			done <- err
		}()
	}
	for range 8 {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}
}

func TestCancel(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if d, err := Render(ctx, "a", Options{Width: 40}, nil); d != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, %v", d, err)
	}
	for name, src := range map[string]string{
		"open links":    strings.Repeat("[a](b", 1000000),
		"definitions":   strings.Repeat("[a]: b\n", 400000),
		"many blocks":   strings.Repeat("some *text* here\n\n", 400000),
		"one paragraph": strings.Repeat("some *text* here ", 400000),
	} {
		for _, after := range []time.Duration{20 * time.Millisecond, 400 * time.Millisecond} {
			ctx, cancel := context.WithTimeout(context.Background(), after)
			start := time.Now()
			_, err := Render(ctx, src, Options{Width: 80}, nil)
			took := time.Since(start)
			cancel()
			if err != nil && !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("%s: %v", name, err)
			}
			if err != nil && took > after+testspeed.Slower*2*time.Second {
				t.Errorf("%s: stopped %v after the deadline", name, took-after)
			}
		}
	}
}

func TestDeepNesting(t *testing.T) {
	t.Parallel()
	list := ""
	for i := range 100 {
		list += strings.Repeat("  ", i) + "- x\n"
	}
	for name, src := range map[string]string{
		"quotes":     strings.Repeat("> ", 100) + "deep words here",
		"lists":      list + strings.Repeat("  ", 100) + "- deep words here",
		"one line":   strings.Repeat("- ", 100) + "deep words here",
		"mixed":      strings.Repeat("> - ", 50) + "deep words here",
		"many":       strings.Repeat(">", 200000) + " deep words here",
		"many lists": strings.Repeat("- ", 100000) + "deep words here",
		"footnotes":  "[^a]\n\n" + strings.Repeat("[^a]: ", 5000) + "deep words here",
	} {
		for _, width := range []int{1, 2, 10, 40, 200} {
			d := mustRender(t, src, width, nil)
			for _, b := range d.blocks {
				for _, r := range b.rows {
					if int(r.w) > width {
						t.Fatalf("%s at %d: row takes %d cells", name, width, r.w)
					}
				}
			}
			if width == 40 && name != "footnotes" {
				b := d.blocks[0]
				last := b.rows[len(b.rows)-1].text()
				if strings.HasPrefix(name, "many") {
					// Markers past the nesting limit are text in front of the
					// words, which moves the point where they wrap.
					before := b.rows[len(b.rows)-2].text()
					last = strings.TrimRight(before, " ") + " " + strings.TrimLeft(last, "▌ ")
				}
				if !strings.Contains(last, "words here") {
					t.Errorf("%s: no room left for text: %q", name, last)
				}
			}
		}
	}
}

// TestHostileSpeed runs input made to be slow. The limit is generous; without
// the guards in parse.go these take minutes or run out of memory.
func TestHostileSpeed(t *testing.T) {
	t.Parallel()
	running := make(chan bool, 8) // a few at a time, so the times still mean something
	const size = 1 << 20
	fill := func(s string) string { return strings.Repeat(s, size/len(s)) }
	wide := strings.Repeat("|a", 2000)
	notes := ""
	for i := range maxFootnotes {
		notes += fmt.Sprintf("[^%d]: b\n\n", i)
	}
	deep := ""
	for i := range 100 {
		deep += strings.Repeat("  ", i) + "- x\n"
	}
	for name, src := range map[string]string{
		"openers and closers": fill("_a ") + fill("b* "),
		"brackets":            fill("["),
		"nested links":        fill("[a](b"),
		"images":              fill("![") + fill("](x)"),
		"comments":            fill("<!-- "),
		"tags":                fill("<a "),
		"dollars":             fill("$a "),
		"dollar lines":        fill("$$a\n"),
		"backticks":           fill("`a``b```c "),
		"carets":              fill("^a~"),
		"equals":              fill("==a "),
		"entities":            fill("&a"),
		"quotes":              fill("\"'"),
		"table padding":       wide + "\n" + strings.Repeat("|-", 2000) + "\n" + fill("a\n"),
		"footnotes":           fill("[^a]: b\n"),
		"footnote links":      notes + fill("[^4999]\n"),
		"unknown footnotes":   notes + fill("[^x]\n"),
		"link lines":          fill("[a](b)\n"),
		"definitions":         fill("a\n: b\n"),
		"references":          fill("[a]: b\n"),
		"urls":                fill("http://a.b/( "),
		"mail":                fill("a@"),
		"one word":            fill("x"),
		"deep blank lines":    deep + fill("\n"),
		"deep code":           strings.Repeat("- ", 60) + "```\n" + fill("\n"),
		"deep lazy lines":     strings.Repeat("> ", 200) + "a\n" + fill("b\n"),
		"deep list, text":     deep + fill("b\n"),
		"spaces":              fill(" ") + "x",
		"tabs in code":        "```\n" + fill("\t") + "\n```",
		"combining accents":   "a" + fill("\u0301"),
		"joiners":             fill("👩\u200d"),
		"invalid":             fill("\xff\xc3 "),
		"diagrams":            fill("```mermaid\ngraph TD\na-->b & c & d\n```\n"),
		"diagrams in a list":  "- x\n" + fill("  ```mermaid\n  graph LR\n"+strings.Repeat("  a-->a\n", 300)+"  ```\n"),
		"one diagram":         "```mermaid\n" + fill("a-->b\n") + "```\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			running <- true
			defer func() { <-running }()
			start := time.Now()
			mustRender(t, src, 80, nil)
			took := time.Since(start)
			t.Logf("%v", took.Round(time.Millisecond))
			if took > testspeed.Slower*20*time.Second {
				t.Errorf("took %v", took)
			}
		})
	}
}

func TestPlainHasNoControls(t *testing.T) {
	for _, width := range []int{-1, 0, 1, 2, 40} {
		for i, r := range Plain(hostile, width) {
			if r != '\n' && term.SafeRune(r) != r || r == '\t' {
				t.Fatalf("width %d: %U at %d", width, r, i)
			}
		}
	}
}

// hostile holds every C0, C1 and bidirectional control in every construct.
var hostile = func() string {
	var c strings.Builder
	for r := rune(0); r < 0xa0; r++ {
		if r != '\n' && (r < 0x20 || r >= 0x7f) {
			c.WriteRune(r)
		}
	}
	c.WriteString("\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069\u2028\u2029\ufeff\xff\xc3")
	x := "x" + c.String() + "\x1b[2J\x1b]0;t\x07\u009b31my"
	return strings.ReplaceAll(lines(
		"---", "a: @", "---",
		"# @", "", "@ *@* `@` ~~@~~ ==@== ^@^ $@$ <b @> [@](<@>) ![@](<@>) <http://@> &#27;[31m &#x9b;1m",
		"", "- @", "- [ ] @", "", "> @", "", "```@", "@", "```", "", "    @", "",
		"| @ | @ |", "|---|---|", "| @ | @ |", "", "@", ": @", "",
		"<div @>", "@", "</div>", "", "$$", "@", "$$", "", "[r@]", "", "[r@]: <@>", "", "a[^@]", "", "[^@]: @", "",
	), "@", x)
}()

func TestWidthsMatchTerminal(t *testing.T) {
	src := "a é e\u0301 👩‍💻 🇮🇳🇮🇳 中 [👩‍💻 x](y) **👩‍💻**\u0301 ｆ ½ \u200b \u00ad"
	for width := 1; width < 30; width++ {
		for _, b := range mustRender(t, src, width, nil).blocks {
			for _, r := range b.rows {
				if got := ansi.StringWidth(r.text()); got != int(r.w) {
					t.Errorf("width %d: %q measures %d, recorded %d", width, r.text(), got, r.w)
				}
			}
		}
	}
}

func TestInlineCode(t *testing.T) {
	const src = "a `b  c` d\n\n# h `x`\n\n| `t` |\n|---|\n\n- [`l`](u)\n\nlone ` tick\n\nblank ` ` and ``a`b``\n"
	for _, noColor := range []bool{false, true} {
		d, err := Render(context.Background(), src, Options{Width: 60, Theme: term.NewTheme(), NoColor: noColor}, nil)
		if err != nil {
			t.Fatal(err)
		}
		got := dump(flat(d))
		want := []string{"a b  c d", "h x", "lone ` tick", "blank ` ` and a`b", "l (u)"}
		if noColor {
			want = []string{"a `b  c` d", "h `x`", "`t`", "lone ` tick", "blank ` ` and `a`b`", "`l` (u)"}
		}
		for _, w := range want {
			if !strings.Contains(got, w) {
				t.Errorf("no color %v: %q is missing in\n%s", noColor, w, got)
			}
		}
	}
}

func TestColored(t *testing.T) {
	th := term.NewTheme()
	src := "# A\n\n#### B\n\n`x` ~~old~~ \x1b[31m \x9b31m\x07 [l](u)\n\n```go\nfunc main() {}\n```\n\n- [ ] task\n"
	got := Colored(src, 60, th, true)
	for _, want := range []string{"\x1b[3;32mx\x1b[m", "␛[31m", "[ ]"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is missing in\n%q", want, got)
		}
	}
	if strings.Contains(got, "~~") || strings.Contains(got, "[copy]") {
		t.Errorf("not as it should be: %q", got)
	}
	// Only the styles of the theme may bring escape codes.
	if s := ansi.Strip(got); strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 && r != '\n' || r >= 0x7f && r < 0xa0 }) {
		t.Errorf("control characters are left in %q", s)
	}
	for _, code := range regexp.MustCompile("\x1b.[0-9;:?]*.").FindAllString(got, -1) {
		if !regexp.MustCompile("^\x1b\\[[0-9;]*m$").MatchString(code) || strings.Contains(code, "8;") {
			t.Errorf("escape code %q", code)
		}
	}
	if strings.Contains(Plain(src, 60), "\x1b") {
		t.Error("escape codes in plain text")
	}
}

// Code must look different from emphasis wherever it stands.
func TestCodeLook(t *testing.T) {
	th := term.NewTheme()
	for _, c := range [][2]string{
		{"[`x`](u)", "[*x*](u)"}, {"`x`", "*x*"}, {"# `x`", "# *x*"}, {"**`x`**", "***x***"}, {"==`x`==", "==*x*=="}, {"~~`x`~~", "~~*x*~~"},
	} {
		if a, b := Colored(c[0], 80, th, true), Colored(c[1], 80, th, true); a == b {
			t.Errorf("%s and %s look the same: %q", c[0], c[1], a)
		}
	}
}
