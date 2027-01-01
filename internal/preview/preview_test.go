package preview

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

func newView(t testing.TB, src string, width, height int) *Preview {
	t.Helper()
	p := New(term.NewTheme())
	p.SetSize(width, height)
	p.SetDocument(renderDoc(t, src, p.ContentWidth(), nil))
	return p
}

// topRow returns the first visible row, counted from the start of the document.
func topRow(p *Preview) int {
	flat(p.doc) // makes all counts exact
	above, _ := p.doc.extent(p.top)
	return above
}

func press(p *Preview, keys ...string) tea.Cmd {
	codes := map[string]tea.KeyPressMsg{
		"up": {Code: tea.KeyUp}, "down": {Code: tea.KeyDown}, "pgup": {Code: tea.KeyPgUp},
		"pgdown": {Code: tea.KeyPgDown}, "home": {Code: tea.KeyHome}, "end": {Code: tea.KeyEnd},
		"space": {Code: tea.KeySpace, Text: " "}, "tab": {Code: tea.KeyTab},
		"shift+tab": {Code: tea.KeyTab, Mod: tea.ModShift}, "enter": {Code: tea.KeyEnter},
	}
	var cmd tea.Cmd
	for _, k := range keys {
		cmd = finish(p, p.Update(codes[k]))
	}
	return cmd
}

// finish delivers SeekMsg like the app does, until a search is over.
func finish(p *Preview, cmd tea.Cmd) tea.Cmd {
	for cmd != nil {
		msg, ok := cmd().(SeekMsg)
		if !ok {
			break
		}
		cmd = p.Update(msg)
	}
	return cmd
}

func opened(cmd tea.Cmd) string {
	if cmd == nil {
		return ""
	}
	switch msg := cmd().(type) {
	case OpenLinkMsg:
		return msg.URL
	case CopyMsg:
		return "copy"
	default:
		panic(msg)
	}
}

func checkSize(t *testing.T, p *Preview, width, height int) {
	t.Helper()
	view := p.View()
	if height == 0 {
		if view != "" {
			t.Errorf("height 0 drew %q", view)
		}
		return
	}
	rows := strings.Split(view, "\n")
	if len(rows) != height {
		t.Fatalf("%dx%d: %d rows", width, height, len(rows))
	}
	for i, r := range rows {
		if w := ansi.StringWidth(r); w != width {
			t.Errorf("%dx%d: row %d is %d cells: %q", width, height, i, w, r)
		}
	}
}

const mixed = "# Títle 中文\n\nSome *text* with [a link](http://x.y) and 👩‍💻 e\u0301.\n\n" +
	"- one\n- two\n\n> quote\n\n| a | b |\n|---|---|\n| c | d |\n\n```go\n\tcode()\n```\n"

func TestViewSize(t *testing.T) {
	t.Parallel()
	sources := map[string]string{
		"empty": "", "mixed": mixed, "hostile": hostile, "wide": "中", "long": strings.Repeat("x", 1<<20),
	}
	for name, src := range sources {
		for _, width := range []int{0, 1, 2, 3, 5, 19, 20, 21, 40, 80, 200} {
			if name == "long" && width < 20 {
				continue // a million rows each; covered by the others
			}
			for _, height := range []int{0, 1, 2, 24} {
				p := newView(t, src, width, height)
				checkSize(t, p, width, height)
				press(p, "tab", "end")
				checkSize(t, p, width, height)
			}
		}
	}
}

func TestViewWithoutDocument(t *testing.T) {
	p := New(term.NewTheme())
	if p.View() != "" || p.TopLine() != 0 || p.ContentWidth() != 0 || press(p, "down", "tab", "enter") != nil {
		t.Error("an empty view does something")
	}
	p.SetSize(-1, -1)
	p.SetSize(10, 3)
	checkSize(t, p, 10, 3)
	p.ScrollToLine(7)
	if p.TopLine() != 7 {
		t.Errorf("TopLine = %d", p.TopLine())
	}
}

// TestStaleDocument draws a document laid out for another size, as happens
// between a resize and the end of the next Render.
func TestStaleDocument(t *testing.T) {
	p := newView(t, mixed, 80, 5)
	press(p, "end")
	for _, w := range []int{200, 30, 3, 2, 1, 0, 50} {
		for _, h := range []int{40, 2, 1, 0, 7} {
			p.SetSize(w, h)
			checkSize(t, p, w, h)
			p.linkUnder(w/2, h/2)
		}
	}
}

func TestNothingRawReachesTheView(t *testing.T) {
	p := newView(t, hostile, 60, 400)
	for _, width := range []int{60, 7, 2} {
		p.SetSize(width, 400)
		p.SetDocument(renderDoc(t, hostile, p.ContentWidth(), nil))
		for {
			// Only our own styling may remain: SGR sequences and newlines.
			rest := p.View()
			for {
				i := strings.Index(rest, "\x1b[")
				if i < 0 {
					break
				}
				end := i + 2
				for end < len(rest) && (rest[end] >= '0' && rest[end] <= '9' || rest[end] == ';' || rest[end] == ':') {
					end++
				}
				if rest[end] != 'm' {
					t.Fatalf("escape sequence %q", rest[i:end+1])
				}
				rest = rest[:i] + rest[end+1:]
			}
			for _, r := range rest {
				if r != '\n' && (r == '\t' || term.SafeRune(r) != r) {
					t.Fatalf("width %d: %U reached the view", width, r)
				}
			}
			before := p.top
			if press(p, "pgdown"); p.top == before {
				break
			}
		}
	}
}

func TestColorsAreANSI(t *testing.T) {
	view := newView(t, mixed, 80, 60).View()
	for _, bad := range []string{"38;2", "38;5", "48;2", "48;5", "38:", "48:"} {
		if strings.Contains(view, bad) {
			t.Errorf("view contains %s", bad)
		}
	}
	if !strings.Contains(view, "\x1b[") {
		t.Error("view has no styles")
	}
}

func numbered(n int) string {
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, "p%d\n\n", i)
	}
	return b.String()
}

func TestScrolling(t *testing.T) {
	p := newView(t, numbered(50), 40, 10) // 99 rows
	for _, step := range []struct {
		key string
		top int
	}{
		{"up", 0}, {"down", 1}, {"pgdown", 10}, {"space", 19}, {"pgup", 10}, {"end", 89}, {"down", 89}, {"home", 0},
	} {
		if press(p, step.key); topRow(p) != step.top {
			t.Errorf("%s: top = %d, want %d", step.key, topRow(p), step.top)
		}
	}
	p.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if topRow(p) != 3 {
		t.Errorf("wheel: top = %d", topRow(p))
	}
	p.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if topRow(p) != 0 {
		t.Errorf("wheel: top = %d", topRow(p))
	}
}

func TestScrollToLine(t *testing.T) {
	p := newView(t, numbered(50), 40, 10)
	for _, tt := range []struct{ line, want int }{
		{0, 0}, {20, 20}, {21, 20}, {-5, 0}, {60, 60}, {1000, 90},
	} {
		if p.ScrollToLine(tt.line); p.TopLine() != tt.want {
			t.Errorf("ScrollToLine(%d): TopLine = %d, want %d", tt.line, p.TopLine(), tt.want)
		}
	}
	// The place asked for survives a document that was too short for it.
	p.ScrollToLine(60)
	p.SetDocument(renderDoc(t, "a", p.ContentWidth(), nil))
	p.SetDocument(renderDoc(t, numbered(50), p.ContentWidth(), nil))
	if p.TopLine() != 60 {
		t.Errorf("TopLine = %d, want 60", p.TopLine())
	}
	// Before the first document arrives.
	q := New(term.NewTheme())
	q.SetSize(40, 10)
	q.ScrollToLine(30)
	q.SetDocument(renderDoc(t, numbered(50), q.ContentWidth(), nil))
	if q.TopLine() != 30 {
		t.Errorf("TopLine = %d, want 30", q.TopLine())
	}
}

func TestSetDocumentKeepsPlace(t *testing.T) {
	src := numbered(20) + strings.Repeat("word ", 400) + "\n\n" + numbered(20)
	p := newView(t, src, 60, 8)
	p.ScrollToLine(40)
	press(p, "pgdown", "pgdown") // inside the long line
	if p.TopLine() != 40 {
		t.Fatalf("TopLine = %d, want 40", p.TopLine())
	}
	top := topRow(p)
	p.SetDocument(renderDoc(t, src, p.ContentWidth(), nil))
	if topRow(p) != top {
		t.Errorf("same document moved from row %d to %d", top, topRow(p))
	}
	for _, w := range []int{100, 25, 60} {
		p.SetSize(w, 8)
		p.SetDocument(renderDoc(t, src, p.ContentWidth(), nil))
		if p.TopLine() != 40 {
			t.Errorf("width %d: TopLine = %d, want 40", w, p.TopLine())
		}
	}
	if now := topRow(p); now < top-3 || now > top+3 {
		t.Errorf("resizing back moved from row %d to %d", top, now)
	}
	press(p, "end")
	for _, w := range []int{30, 200, 2, 1, 0, 60} {
		p.SetSize(w, 8)
		p.SetDocument(renderDoc(t, src, p.ContentWidth(), nil))
		checkSize(t, p, w, 8)
	}
}

func TestLinkKeys(t *testing.T) {
	src := "[a](/1) and [b](/2)\n\n" + numbered(30) + "[c](/3)"
	p := newView(t, src, 40, 6)
	if press(p, "enter") != nil {
		t.Error("enter without a focused link opened something")
	}
	for i, want := range []string{"/1", "/2", "/3", "/1"} {
		if got := opened(press(p, "tab", "enter")); got != want {
			t.Errorf("tab %d opens %q, want %q", i, got, want)
		}
	}
	if got := opened(press(p, "shift+tab", "enter")); got != "/3" {
		t.Errorf("shift+tab opens %q, want /3", got)
	}
	press(p, "home") // the focused link is now out of sight
	if press(p, "enter") != nil {
		t.Error("enter opened a link that is not visible")
	}
	if got := opened(press(p, "tab", "enter")); got != "/1" {
		t.Errorf("tab starts at %q, want /1", got)
	}
	p.SetDocument(renderDoc(t, src, p.ContentWidth(), nil))
	if got := opened(press(p, "enter")); got != "/1" {
		t.Errorf("focus lost after a new document: %q", got)
	}
	p.SetDocument(renderDoc(t, "[z](/9)", p.ContentWidth(), nil))
	if press(p, "enter") != nil {
		t.Error("focus moved to an unrelated link")
	}
	if !strings.Contains(newView(t, "none", 40, 3).View(), "none") || press(newView(t, "none", 40, 3), "tab", "enter") != nil {
		t.Error("tab without links failed")
	}
}

func TestLinkClick(t *testing.T) {
	for _, width := range []int{15, 40, 200} {
		p := newView(t, "ab [link](/1) 中 [x](/2)\n\n> [q](/3)", width, 10)
		clicks := map[string]bool{}
		for y := range 10 {
			row := ansi.Strip(strings.Split(p.View(), "\n")[y])
			for x := range width {
				got := opened(p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}))
				clicks[got] = true
				if c := ansi.Cut(row, x, x+1); c == "l" && got != "/1" || c == "q" && got != "/3" || c == "a" && got != "" {
					t.Errorf("width %d: click on %q opens %q", width, c, got)
				}
			}
		}
		if !clicks["/1"] || !clicks["/2"] || !clicks["/3"] {
			t.Errorf("width %d: reached %v", width, clicks)
		}
		if p.Update(tea.MouseClickMsg{X: 5, Y: 0, Button: tea.MouseRight}) != nil {
			t.Error("a right click opened a link")
		}
		for _, at := range [][2]int{{-1, 0}, {0, -1}, {width, 0}, {0, 99}} {
			if p.Update(tea.MouseClickMsg{X: at[0], Y: at[1], Button: tea.MouseLeft}) != nil {
				t.Error("a click outside opened a link")
			}
		}
	}
}

// screen returns the view without styles and trailing spaces.
func screen(p *Preview) string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(p.View()), "\n") {
		out = append(out, strings.TrimRight(l, " "))
	}
	return strings.Join(out, "\n")
}

// TestSnapshots shows whole screens at the three widths the plan names,
// without line numbers. TestLineNumbers has them.
func TestSnapshots(t *testing.T) {
	newView := func(t testing.TB, src string, width, height int) *Preview {
		p := New(term.NewTheme())
		p.SetLineNumbers(false)
		p.SetSize(width, height)
		p.SetDocument(renderDoc(t, src, p.ContentWidth(), nil))
		return p
	}
	src := "# Title\n\nSome text that wraps on a narrow screen, with a [link](http://x.y).\n\n- [x] done\n- [ ] open"
	for width, want := range map[int]string{
		40: " Title\n ═════\n\n Some text that wraps on a narrow\n screen, with a link (http://x.y).\n\n [x] done\n [ ] open",
		80: " Title\n ═════\n\n Some text that wraps on a narrow screen, with a link (http://x.y).\n\n [x] done\n [ ] open\n", // 7 rows in a view of 8
	} {
		check(t, screen(newView(t, src, width, 8)), want)
	}
	first := strings.Split(ansi.Strip(newView(t, src, 200, 8).View()), "\n")[0]
	if i := strings.Index(first, "Title"); i != 49 {
		t.Errorf("at 200 columns the text starts at %d, want 49", i)
	}
}

func sample(size int) string {
	part := mixed + "\nA longer paragraph with **bold**, `code`, a [link](https://example.com/page) and\n" +
		"enough words to wrap over more than one row on most screens, as real files have.\n\n"
	return strings.Repeat(part, size/len(part)+1)[:size]
}

// everyday makes text of all kinds in which no paragraph repeats.
func everyday(size int) string {
	var b strings.Builder
	for i := 0; b.Len() < size; i++ {
		fmt.Fprintf(&b, "## Part %d\n\nSome *text* %d with [a link](http://x.y/%d) and `code %d`.\n"+
			"Enough words follow to wrap over more than one row, as they do in real files,\nand **bold** ones too.\n\n"+
			"- one %d\n- two\n  - three\n\n> quote %d\n\n| a | b |\n|---|---|\n| %d | d |\n\n```go\nfunc f%d() int { return %d }\n```\n\n",
			i, i, i, i, i, i, i, i, i)
	}
	return b.String()[:size]
}

func denseList(size int) string { return strings.Repeat("- item\n", size/7) }

// BenchmarkRender has the files the contract names. None of them uses a cache.
func BenchmarkRender(b *testing.B) {
	for _, tt := range []struct{ name, src string }{
		{"ordinary100KB", everyday(100 << 10)}, {"ordinary10MB", everyday(10 << 20)}, {"dense10MB", denseList(10 << 20)},
	} {
		b.Run(tt.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				p := New(term.NewTheme())
				p.SetSize(80, 50)
				var before, m runtime.MemStats
				b.StopTimer()
				runtime.GC()
				runtime.ReadMemStats(&before)
				b.StartTimer()
				peak := peakHeap(func() { p.SetDocument(renderDoc(b, tt.src, p.ContentWidth(), nil)) })
				p.View()
				b.StopTimer()
				runtime.GC()
				runtime.ReadMemStats(&m)
				b.ReportMetric(float64(peak), "MB-peak")
				b.ReportMetric(float64(m.HeapAlloc-before.HeapAlloc)/(1<<20), "MB-kept")
				runtime.KeepAlive(p)
				b.StartTimer()
			}
		})
	}
}

// BenchmarkView10MB scrolls through parts that were not laid out before.
func BenchmarkView10MB(b *testing.B) {
	p := New(term.NewTheme())
	p.SetSize(80, 50)
	p.SetDocument(renderDoc(b, everyday(10<<20), p.ContentWidth(), nil))
	for _, key := range []string{"down", "pgdown", "tab"} {
		b.Run(key, func(b *testing.B) {
			p.ScrollToLine(100000)
			for b.Loop() {
				press(p, key)
				p.View()
			}
		})
	}
}
