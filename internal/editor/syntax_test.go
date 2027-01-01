package editor

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

// inkMap writes the ink of a text as letters, one for each byte.
func inkMap(src string) string {
	var p painter
	var s state
	b := newBuffer(src)
	var c blockCache
	c.at(b, 0)
	var out []string
	line := 0
	b.eachLine(0, func(text string) bool {
		s = p.line(text, s, line <= c.front)
		var sb strings.Builder
		for i := range len(text) {
			k := p.at(i)
			ch := byte('.')
			for _, x := range []struct {
				bit ink
				ch  byte
			}{
				{inkHeading, 'h'}, {inkStrong, 'b'}, {inkEmphasis, 'i'}, {inkStrike, 's'}, {inkMark, 'm'}, {inkLink, 'l'},
				{inkCode, 'c'}, {inkMath, 'x'}, {inkQuote, 'q'}, {inkMarker, '-'}, {inkComment, 'o'}, {inkMuted, 'f'},
			} {
				if k&x.bit != 0 {
					ch = x.ch
				}
			}
			if k&inkStrong != 0 && k&inkEmphasis != 0 {
				ch = 'B'
			}
			sb.WriteByte(ch)
		}
		out = append(out, sb.String())
		line++
		return true
	})
	return strings.Join(out, "\n")
}

func TestHighlight(t *testing.T) {
	t.Parallel()
	for _, tt := range [][2]string{
		{"# Title", "hhhhhhh"},
		{"#Title", "......"},
		{"####### x", "........."},
		{"Title\n===", ".....\nhhh"},
		{"Title\n\n---", ".....\n\nfff"},
		{"* * *", "fffff"},
		{"a **b** c", "..bbbbb.."},
		{"a *b* _c_", "..iii.iii"},
		{"***ab***", "iBBBBBBi"},
		{"**a *b* c**", "bbbbBBBbbbb"},
		{"snake_case_name", "..............."},
		{"2 * 3 * 4", "........."},
		{"~~a~~ ==b==", "sssss.mmmmm"},
		{"~a~ =b=", "......."},
		{`\*a\* *b*`, "......iii"},
		{"`a *b*` *c*", "ccccccc.iii"},
		{"``a`b`` `", "ccccccc.."},
		{"[a](b) c", "llllll.."},
		{"[a](b (c) d) e", ".............."},
		{"[a](b(c) \"d e\") e", "lllllllllllllll.."},
		{"[a](<b c>) d", "llllllllll.."},
		{"![a](b)", "lllllll"},
		{"[a][b] [c] [^1]", "llllll.....llll"},
		{"[a]: http://b", "lllllllllllll"},
		{"<https://a.b> <b>", "lllllllllllll...."},
		{"see https://a.b/c_d_e. Yes", "....lllllllllllllllll....."},
		{"(www.a.b) www.", ".lllllll......"},
		{"$x_1$ $5 and $10", "xxxxx..........."},
		{"$$a$$ b", "xxxxx.."},
		{"$$\na\n$$\nb", "xx\nx\nxx\n."},
		{"$$\na\n\n*b*", "xx\nx\n\niii"},
		{"- a\n12. b", "--.\n----."},
		{"- [ ] a", "------."},
		{"> a\n> > b", "qq.\nqqqq."},
		{"> # a\nb", "qqhhh\n."},
		{"```go\n# a\n```\n# a", "ccccc\nccc\nccc\nhhh"},
		{"~~~\n```\n~~~~\na", "ccc\nccc\ncccc\n."},
		{"> ```\n> a\nb", "qqccc\nqqc\n."},
		{"- ```\n  a\n  ```\n  b", "--ccc\nccc\nccccc\n..."},
		{"a\n\n    b", ".\n\nccccc"},
		{"a\n    b", ".\n....."},
		{"---\na: *b*\n---\n*b*", "fff\nffffff\nfff\niii"},
		{"---\na: *b*", "fff\n...iii"},
		{"\ufeff---\na\n...\n# b", "ffffff\nf\nfff\nhhh"},
		{"\ufeff# a", "hhhhhh"},
		{"<!-- a\n*b*\n--> c\n*b*", "oooooo\nooo\nooooo\niii"},
		{"<pre>\n```\n</pre>\n*b*", "ooooo\nooo\noooooo\niii"},
		{"世 **界** *é*", "....bbbbbbb.iiii"},
		{"[^1]:\n    ```\n    a", ".....\nccccccc\nccccc"},
	} {
		if got := inkMap(tt[0]); got != tt[1] {
			t.Errorf("%q\n got %q\nwant %q", tt[0], got, tt[1])
		}
	}
}

// randomBlocks returns lines that open, continue and close blocks at random.
func randomBlocks(rng *rand.Rand, n int, tabs bool) []string {
	starts := []string{"", "", "", " ", "  ", "   ", "    ", "      ", "> ", ">", "- ", "1. ", "2. ", "10) ", "* "}
	if tabs {
		starts = append(starts, "\t", "-\t", ">\t")
	}
	bodies := []string{
		"", "", "text", "text", "```", "```", "~~~", "````", "```go", "``` a`b", "# h", "---", "===", "***", "-", "* a",
		"<!-- x", "-->", "<!-- y -->", "<pre>", "</pre> z", "<script>", "+", "1.", "$ x",
	}
	lines := make([]string, n)
	for i := range lines {
		for range rng.Intn(4) {
			lines[i] += starts[rng.Intn(len(starts))]
		}
		lines[i] += bodies[rng.Intn(len(bodies))]
	}
	return lines
}

// TestBlocksMatchGoldmark compares which lines are code with the parser that
// Preview uses.
func TestBlocksMatchGoldmark(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(1))
	parser := goldmark.DefaultParser()
	const rounds = 20000
	different, example := 0, ""
	for range rounds {
		lines := randomBlocks(rng, 1+rng.Intn(8), false)
		src := strings.Join(lines, "\n") + "\n"
		want := map[int]bool{}
		ast.Walk(parser.Parse(text.NewReader([]byte(src))), func(n ast.Node, enter bool) (ast.WalkStatus, error) {
			if k := n.Kind(); enter && (k == ast.KindFencedCodeBlock || k == ast.KindCodeBlock) {
				for i := range n.Lines().Len() {
					want[strings.Count(src[:n.Lines().At(i).Start], "\n")] = true
				}
			}
			return ast.WalkContinue, nil
		})
		var s state
		for i, line := range lines {
			var marks []marker
			next, kind, body := s.next(line, &marks)
			item := slices.ContainsFunc(marks, func(m marker) bool { return !m.quote })
			opens := next.kind == fenceBlock && (next != s || item)
			fence := opens || kind == lineCode && s.kind == fenceBlock && next.kind == noBlock && !item &&
				strings.Trim(line[body:], " "+string(rune(s.char))) == ""
			quick := s
			if quick.step(line); quick != next {
				t.Fatalf("step and next differ after %q in %q", line, src)
			}
			if strings.TrimSpace(line[body:]) != "" && !fence && (kind == lineCode) != want[i] {
				if different++; example == "" || len(src) < len(example) {
					example = src
				}
				break
			}
			s = next
		}
	}
	// Goldmark ends both items of "1. 1." at a blank line; by the specification
	// only the inner one ends there. That leaves 6 texts.
	if different > 6 {
		t.Errorf("%d of %d texts differ, such as:\n%s", different, rounds, example)
	}
}

func TestBlockStateIsSmall(t *testing.T) {
	var s state
	s, _, _ = s.next(strings.Repeat("> ", 100)+strings.Repeat("- ", 100)+"x", nil)
	if int(s.depth) != maxDepth {
		t.Errorf("depth %d", s.depth)
	}
	s, _, _ = s.next("", nil)
	if s != (state{}) {
		t.Errorf("state %+v after a blank line", s)
	}
}

// TestBlockCache compares the cached states with reading the text from the
// start, after random edits.
func TestBlockCache(t *testing.T) {
	t.Parallel()
	for seed := range int64(12) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewSource(seed))
			some := func(n int) string { return strings.Join(randomBlocks(rng, n, true), "\n") }
			src := some(rng.Intn(3000))
			if seed%2 == 0 {
				src = "---\n" + src
			}
			m := newModel(src)
			for range 60 {
				for range 1 + rng.Intn(3) {
					lo := rng.Intn(m.buf.size + 1)
					if rng.Intn(3) == 0 {
						lo = rng.Intn(min(m.buf.size, 30) + 1)
					}
					n := rng.Intn(8)
					if rng.Intn(10) == 0 {
						n = rng.Intn(20000)
					}
					ins := ""
					switch rng.Intn(8) {
					case 0:
						ins = some(rng.Intn(1000))
					case 1, 2, 3:
						ins = some(2)
					case 4:
						ins = "\n---\n"
					case 5:
						ins = "\n```\n"
					}
					old := m.buf.slice(lo, min(lo+n, m.buf.size))
					m.splice(lo, old, ins)
				}
				for range 1 + rng.Intn(3) {
					checkStates(t, &m, rng.Intn(m.buf.lineCount()))
				}
			}
			checkStates(t, &m, m.buf.lineCount()-1)
		})
	}
}

func checkStates(t *testing.T, m *model, line int) {
	t.Helper()
	got, front := m.blocks.at(m.buf, line)
	var fresh blockCache
	_, end := frontmatter(m.buf)
	want := advance(m.buf, state{}, end+1, line)
	if front != (line <= end) || !front && got != want {
		t.Fatalf("line %d: %+v %v, want %+v %v", line, got, front, want, line <= end)
	}
	if again, _ := fresh.at(m.buf, line); again != got {
		t.Fatalf("line %d: a new cache says %+v, not %+v", line, again, got)
	}
}

// An edit must not lead to reading the whole file again.
func TestEditKeepsBlockCache(t *testing.T) {
	src := strings.Repeat("some text\n", 100000)
	m := newModel(src)
	m.blocks.at(m.buf, 100000)
	marks := len(m.blocks.marks)
	m.splice(500, "", "a\nb\n")
	m.blocks.at(m.buf, 100002)
	stale := 0
	for _, k := range m.blocks.marks {
		if k.stale {
			stale++
		}
	}
	if stale > 0 || len(m.blocks.marks) != marks || m.blocks.marks[marks-1].line != (marks-1)*markEvery+2 {
		t.Errorf("%d marks, %d stale", len(m.blocks.marks), stale)
	}
}

func TestHighlightOnlyColors(t *testing.T) {
	src := "---\ntitle: x\n---\n# Heading **b**\n\n- [ ] `code` [a](b) *i*\n> $x$ https://a.b\n\n```go\nfunc\n```\n" + hostile + allControls()
	e := openNumbered(src, 60, 60)
	colored, styled := checkView(t, e), e.View()
	e.SetHighlight(false)
	if plain := checkView(t, e); plain != colored {
		t.Errorf("text differs:\n%s\n%s", colored, plain)
	}
	if strings.Count(styled, "\x1b[") <= strings.Count(e.View(), "\x1b[") {
		t.Error("highlighting made no difference")
	}
	for _, want := range []string{
		e.theme.Code.Render("`code`"), e.theme.Math.Render("$x$"), e.brush(inkLink).open + "[a](b)", e.theme.Accent.Render("- [ ] "),
	} {
		if !strings.Contains(styled, want) {
			t.Errorf("%q is missing", want)
		}
	}
	for k := range e.brushes {
		if strings.Contains(e.brushes[k].open, "8;") { // 38;5 and 38;2 are not the 16 colors
			t.Errorf("ink %b uses other colors: %q", k, e.brushes[k].open)
		}
	}
	if e.Dirty() || e.Text() != src {
		t.Error("highlighting changed the text")
	}
}

// Marking must follow a block that is opened or closed above the view.
func TestHighlightFollowsEdits(t *testing.T) {
	e := open(strings.Repeat("text\n", 2000), 40, 10)
	e.ScrollToLine(1500)
	code := e.theme.Code.Render("text")
	if strings.Contains(e.View(), code) {
		t.Fatal("text drawn as code")
	}
	e.Insert("```\n")
	e.ScrollToLine(1500)
	if strings.Count(e.View(), code) != 10 {
		t.Error("an opened block did not reach the view")
	}
	press(e, "ctrl+z")
	e.ScrollToLine(1500)
	if strings.Contains(e.View(), code) {
		t.Error("undo did not reach the view")
	}
}

// Text made to be slow must not be.
func TestInlineHostile(t *testing.T) {
	for _, unit := range []string{
		"[a](", "[", "]", "[a][", "`", "`a``b", "*", "*a ", "a* ", "**a*b_", "$a", "$a ", "<a", "<", "\\", "![", "http://", "www.a(", "~~a", "==",
		"[a](b \"", "[a](x[a](x ", "_a*b", "((((", "[a](b)", "<a:b>", "$$a", "](",
	} {
		line := strings.Repeat(unit, maxInline/len(unit))
		var p painter
		best := time.Hour // of several, since other programs run too
		for range 5 {
			start := time.Now()
			p.line(line, state{}, false)
			best = min(best, time.Since(start))
		}
		t.Logf("%-12q %v", unit, best)
		if best > testspeed.Slower*50*time.Millisecond {
			t.Errorf("%q takes %v", unit, best)
		}
	}
}

func TestEnterContinues(t *testing.T) {
	for _, tt := range []struct{ name, text, want string }{
		{"bullet", "- a|", "- a\n- |"},
		{"star and indent", "- x\n  * a|", "- x\n  * a\n  * |"},
		{"in the middle", "- a|b", "- a\n- |b"},
		{"right after the marker", "- |ab", "- \n- |ab"},
		{"number", "9. a|", "9. a\n10. |"},
		{"number with bracket", "3)  a|", "3)  a\n4)  |"},
		{"number with zeros", "09. a|", "09. a\n10. |"},
		{"number at the limit", "999999999. a|", "999999999. a\n999999999. |"},
		{"others are not renumbered", "1. a|\n2. b", "1. a\n2. |\n2. b"},
		{"task", "- [x] a|", "- [x] a\n- [ ] |"},
		{"open task", "1. [ ] a|", "1. [ ] a\n2. [ ] |"},
		{"quote", "> a|", "> a\n> |"},
		{"quote without a space", ">a|", ">a\n>|"},
		{"quotes", "> > a|", "> > a\n> > |"},
		{"list in a quote", "> - a|", "> - a\n> - |"},
		{"list in a list", "- 1. a|", "- 1. a\n  2. |"},
		{"tabs", "-\ta|", "-\ta\n-\t|"},
		{"tab before", "- x\n\t- a|", "- x\n\t- a\n\t- |"},
		{"CRLF", "- a|\r\n", "- a\r\n- |\r\n"},
		{"byte order mark", "\ufeff- a|", "\ufeff- a\n- |"},
		{"below text", "x\n2. a|", "x\n2. a\n3. |"},
		{"after a list with code", "- a\n  ```\n  b\n  ```\n- c|", "- a\n  ```\n  b\n  ```\n- c\n- |"},

		{"empty bullet", "- a\n- |", "- a\n|"},
		{"empty bullet below text", "a\n- |", "a\n|"},
		{"empty with indent", "- a\n  - |", "- a\n|"},
		{"empty task", "- [ ] |", "|"},
		{"empty task without a space", "- [ ]|", "|"},
		{"empty number", "1. a\n2. |\nb", "1. a\n|\nb"},
		{"empty quote", "> a\n> |", "> a\n|"},
		{"empty item in a quote", "> - |", "> |"},
		{"empty with spaces", "-    |", "|"},
		{"empty with byte order mark", "\ufeff- |\r\n", "\ufeff|\r\n"},

		{"no list", "a|", "a\n|"},
		{"before the marker", "|- a", "\n|- a"},
		{"inside the marker", "1|. a", "1\n|. a"},
		{"before the box ends", "- [|x] a", "- [\n|x] a"},
		{"no space", "-a|", "-a\n|"},
		{"rule", "- - -|", "- - -\n|"},
		{"fenced code", "```\n- a|", "```\n- a\n|"},
		{"code in a quote", "> ```\n> a|", "> ```\n> a\n|"},
		{"start of code", "- ```|", "- ```\n|"},
		{"indented code", "a\n\n    - b|", "a\n\n    - b\n|"},
		{"math", "$$\n- a|\n$$", "$$\n- a\n|\n$$"},
		{"frontmatter", "---\n- a|\n---", "---\n- a\n|\n---"},
	} {
		at := strings.Index(tt.text, "|")
		src := tt.text[:at] + tt.text[at+1:]
		e := open(src, 40, 10)
		e.m.setCaret(at, false)
		press(e, "enter")
		c := e.m.sel.caret
		if got := e.Text()[:c] + "|" + e.Text()[c:]; got != tt.want {
			t.Errorf("%s: %q gave %q, want %q", tt.name, tt.text, got, tt.want)
		}
		press(e, "ctrl+z") // one step, whatever it did
		if e.Text() != src || e.Dirty() || e.m.sel.caret != at {
			t.Errorf("%s: undo gave %q", tt.name, e.Text())
		}
	}

	e := open("- abc", 40, 5)
	press(e, "end", "shift+left")
	press(e, "enter")
	wantText(t, e, "- ab\n") // a selection is only replaced

	// Typing a whole list.
	e = open("", 40, 5)
	typeText(e, "1. a")
	press(e, "enter")
	typeText(e, "b")
	press(e, "enter", "enter")
	e.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	wantText(t, e, "1. a\n2. b\nc")
}

// realistic is a document with some of everything.
func realistic(size int) string {
	const part = "# A **heading** with `code`\n\nSome *Markdown* text with a [link](https://example.com), `code`, **bold** and https://example.com.\n\n" +
		"- item one\n- [ ] item *two*\n  1. nested\n\n> quoted $x^2$ text\n\n```go\nfunc main() {}\n```\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n"
	return strings.Repeat(part, size/len(part)+1)
}

func Benchmark10MBRealType(b *testing.B) { benchKeys(b, realistic(10<<20), typeOne) }

func Benchmark10MBRealPlainType(b *testing.B) {
	benchKeys(b, realistic(10<<20), func(e *Editor, i int) {
		e.SetHighlight(false)
		typeOne(e, i)
	})
}

func Benchmark10MBRealEnter(b *testing.B) {
	benchKeys(b, realistic(10<<20), func(e *Editor, _ int) { press(e, "enter") })
}

// The first view of the end has to read the whole file.
func benchFirstEnd(b *testing.B, src string) {
	for b.Loop() {
		e := openNumbered(src, 120, 50)
		press(e, "ctrl+end")
		e.View()
	}
}

func Benchmark10MBFirstEnd(b *testing.B) { benchFirstEnd(b, realistic(10<<20)) }
func Benchmark10MBNewlinesFirstEnd(b *testing.B) {
	benchFirstEnd(b, strings.Repeat("\n", 10<<20))
}

func benchScan(b *testing.B, src string) {
	buf := newBuffer(src)
	for b.Loop() {
		advance(buf, state{}, 0, buf.lineCount()-1)
	}
}

func BenchmarkStep(b *testing.B) {
	for _, line := range []string{"", "text", "# h", "- item", "> quote", "```"} {
		b.Run(line, func(b *testing.B) {
			var s state
			for b.Loop() {
				s.step(line)
			}
		})
	}
}

func Benchmark10MBScan(b *testing.B)         { benchScan(b, realistic(10<<20)) }
func Benchmark10MBNewlinesScan(b *testing.B) { benchScan(b, strings.Repeat("\n", 10<<20)) }

// A fence at the top changes everything below, but only the view is read again.
func Benchmark10MBFenceAtTop(b *testing.B) {
	e := openNumbered(realistic(10<<20), 120, 50)
	press(e, "ctrl+end")
	e.View()
	press(e, "ctrl+home")
	for i := 0; b.Loop(); i++ {
		if i%2 == 0 {
			e.Insert("```\n")
		} else {
			press(e, "ctrl+z")
		}
		e.View()
	}
}
