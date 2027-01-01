package preview

import (
	"math/rand"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

// mixture has enough of everything for many parts, some of them heavy.
func mixture() string {
	return "---\ntitle: x\n---\n" + everyday(30<<10) + "\n" + strings.Repeat("- [item](/i) text\n\n", 1000) +
		"\ntext[^1]\n\n" + strings.Repeat("1. plain item\n", 3000) + "\n```\n" + strings.Repeat("code line\n", 3000) + "```\n\n" +
		strings.Repeat("long paragraph with words ", 1000) + "\n\n[^1]: a [note](/n)\n\n" + everyday(30<<10) + "\n\nend [last](/z)\n"
}

// TestScrollingMatchesWhole walks around in a document that is laid out on
// demand and compares each screen with the same rows of the whole.
func TestScrollingMatchesWhole(t *testing.T) {
	t.Parallel()
	const width, height = 70, 20
	src := mixture()
	whole := newView(t, src, width, 1)
	all := flat(whole.doc)
	var want []string
	for y := range all.rows {
		b, r := all.row(y)
		want = append(want, strings.TrimRight(ansi.Strip(whole.row(-1, b, r, whole.gutter(), nil)), " "))
	}
	p := newView(t, src, width, height)
	rnd := rand.New(rand.NewSource(1))
	keys := []string{"up", "down", "pgup", "pgdown", "space", "pgdown", "pgdown"}
	top, end := 0, all.rows-height
	for i := range rounds(1000, 20000) {
		key := keys[rnd.Intn(len(keys))]
		switch i % 500 {
		case 300:
			key = "end"
		case 499:
			key = "home"
		}
		press(p, key)
		top += map[string]int{"up": -1, "down": 1, "pgup": 1 - height, "pgdown": height - 1, "space": height - 1,
			"end": all.rows, "home": -all.rows}[key]
		top = min(max(top, 0), end)
		rows := strings.Split(ansi.Strip(p.View()), "\n")
		for y, row := range rows {
			body, bar := strings.TrimRight(ansi.Truncate(row, width-1, ""), " "), ansi.Cut(row, width-1, width)
			if body != want[top+y] {
				t.Fatalf("step %d, %s, row %d+%d: %q, want %q", i, key, top, y, body, want[top+y])
			}
			if y == 0 && top == 0 && bar != "┃" || y == height-1 && top == end && bar != "┃" {
				t.Fatalf("step %d, %s: the scrollbar does not touch the end", i, key)
			}
		}
		if line := p.TopLine(); line != all.lineAt(top) {
			t.Fatalf("step %d: TopLine = %d, want %d", i, line, all.lineAt(top))
		}
	}
	if n := len(p.doc.live); n > keepParts+20 {
		t.Errorf("%d parts are still laid out", n)
	}
}

// TestTabVisitsEveryLink goes through all links in both directions.
func TestTabVisitsEveryLink(t *testing.T) {
	t.Parallel()
	src := mixture()
	all := mustRender(t, src, 60, nil)
	var want []string
	for _, b := range all.blocks {
		for _, l := range b.links {
			if l.act == actCopy {
				l.url = "copy"
			}
			want = append(want, l.url)
		}
	}
	if len(want) != all.links || len(want) < 1000 || want[len(want)-1] != "/n" {
		t.Fatalf("%d links, the last is %q", len(want), want[len(want)-1])
	}
	p := newView(t, src, 66, 20)
	for i := range len(want) + 2 {
		if got := opened(press(p, "tab", "enter")); got != want[i%len(want)] {
			t.Fatalf("tab %d opens %q, want %q", i, got, want[i%len(want)])
		}
	}
	for i := len(want); i >= -1; i-- {
		if got := opened(press(p, "shift+tab", "enter")); got != want[(i+len(want))%len(want)] {
			t.Fatalf("back to %d opens %q, want %q", i, got, want[(i+len(want))%len(want)])
		}
	}
	// Without a link on the screen, going back wraps around to the last one.
	q := newView(t, strings.Repeat("plain\n\n", 30)+src, 66, 20)
	if got := opened(press(q, "shift+tab", "enter")); got != "/n" {
		t.Errorf("shift+tab at the start opens %q, want the last link", got)
	}
}

// TestScrollToEveryLine compares places in the lazy document with the whole.
func TestScrollToEveryLine(t *testing.T) {
	t.Parallel()
	src := mixture()
	p := newView(t, src, 70, 10)
	n := strings.Count(src, "\n")
	last := 0
	note := strings.Count(src[:strings.Index(src, "[^1]: ")], "\n")
	for line := 0; line < n-20; line += 7 {
		p.ScrollToLine(line)
		if line == note || line == note+1 {
			continue // it is shown at the end of the document
		}
		got := p.TopLine()
		if got > line || got < last {
			t.Fatalf("ScrollToLine(%d): TopLine = %d after %d", line, got, last)
		}
		last = got
		// A resize keeps the line.
		if line%385 == 0 {
			p.SetDocument(renderDoc(t, src, 40, nil))
			if again := p.TopLine(); again != got {
				t.Fatalf("line %d: another width moved from %d to %d", line, got, again)
			}
			p.SetDocument(renderDoc(t, src, p.ContentWidth(), nil))
		}
	}
}

func TestLineNumbers(t *testing.T) {
	src := lines(
		"---", "t: 1", "---", "# Head", "", // 1 to 5
		"a paragraph that is long enough", "to wrap", "", // 6
		"- item", "  - inner", "", // 9
		"| a | b |", "|---|---|", "| cell that wraps here | d |", "", // 12
		"```", "code", "", "more code that does not fit", "```", "", // 16
		"***", "> q", "", // 22
		"[^1]: note", "", "end[^1]") // 25, 27
	p := New(term.NewTheme())
	p.SetSourceLines(27)
	p.SetSize(27, 40)
	if w := p.ContentWidth(); w != 20 {
		t.Fatalf("ContentWidth = %d, want 20", w)
	}
	p.SetDocument(renderDoc(t, src, p.ContentWidth(), nil))
	want := lines(
		"   1 ---", "   2 t: 1", "   3 ---", "",
		"   4 Head", "     ════", "",
		"   6 a paragraph that is", "     long enough to wrap", "",
		"   9 • item", "  10   ◦ inner", "",
		"  12 a                │ b", "     ─────────────────┼──", "  14 cell that wraps  │ d", "     here             │", "",
		"     ╭─ [copy]", "  17 │ code", "  18 │", "  19 │ more code that doe", "     ┊ s not fit", "     ╰─", "",
		"  22 ────────────────────", "",
		"  23 ▌ q", "",
		"  27 end[1]", "",
		"     ────────────────────", "",
		"     [1] note") // 25 would go back
	got := strings.Split(ansi.Strip(p.View()), "\n")
	for i := range got {
		got[i] = strings.TrimRight(ansi.Truncate(got[i], 26, ""), " ") // without the scrollbar
	}
	check(t, strings.TrimRight(strings.Join(got, "\n"), "\n"), want)

	p.SetSourceLines(12345) // two more digits
	if w := p.ContentWidth(); w != 18 {
		t.Errorf("with 12,345 lines, ContentWidth = %d, want 18", w)
	}
	p.SetLineNumbers(false)
	if w := p.ContentWidth(); w != 24 {
		t.Errorf("without numbers, ContentWidth = %d, want 24", w)
	}
	if strings.Contains(p.View(), " 27 ") {
		t.Error("the numbers are still there")
	}
	p.SetLineNumbers(true)
	for _, w := range []int{0, 1, 2, 7, 24, 25, 26, 40, 200} {
		p.SetSize(w, 12)
		p.SetDocument(renderDoc(t, src, p.ContentWidth(), nil))
		checkSize(t, p, w, 12)
	}
	// Links are where they are drawn.
	q := newView(t, "[a](/a) b", 40, 3)
	row, _, _ := strings.Cut(ansi.Strip(q.View()), "\n")
	from, to := strings.Index(row, "a"), strings.Index(row, " b")
	if from != 5 || to <= from {
		t.Fatalf("the link is drawn from %d to %d: %q", from, to, row)
	}
	for x := range 14 {
		got := opened(q.Update(tea.MouseClickMsg{X: x, Button: tea.MouseLeft}))
		if in := x >= from && x < to; (got == "/a") != in {
			t.Errorf("a click at %d opens %q", x, got)
		}
	}
}

func TestMaxText(t *testing.T) {
	src := strings.Repeat("word ", 100)
	for limit, want := range map[int]int{0: 99, 40: 39, 150: 149, 1000: 199} {
		d, err := Render(t.Context(), src, Options{Width: 200, MaxText: limit}, nil)
		if err != nil {
			t.Fatal(err)
		}
		b := flat(d).blocks[0]
		if got := int(b.rows[0].w); got != want {
			t.Errorf("MaxText %d: the first row takes %d cells, want %d", limit, got, want)
		}
		if limit == 40 && b.left != 80 {
			t.Errorf("the text starts at %d, want 80", b.left)
		}
	}
}

// TestRendererBug makes the renderer panic while scrolling. The source must
// be shown instead, since the panic would end the program.
func TestRendererBug(t *testing.T) {
	d := renderWith(t, "first\n\nsecond [a]\x1b[2J\n\n[a]: b", 40, 1)
	d.ix.refs = nil
	check(t, dump(flat(d)), lines("0: first", "2:", "2: second [a]␛[2J"))
}

// TestTargets has the numbers from the contract, with room for slow machines.
func TestTargets(t *testing.T) {
	for _, tt := range []struct {
		name, src string
		limit     time.Duration
		peak      int
	}{
		{"100 KB", everyday(100 << 10), 50 * time.Millisecond, 100},
		{"10 MB", everyday(10 << 20), 2 * time.Second, 300},
		{"10 MB of short items", denseList(10 << 20), 5 * time.Second, 700},
		{"2.5 MB of nested items", strings.Repeat("- a\n  - b\n", 1<<18), 1250 * time.Millisecond, 200},
	} {
		var p *Preview
		start := time.Now()
		peak := peakHeap(func() { p = colorView(t, tt.src, 80, 50) })
		took := time.Since(start)
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Logf("%s: %v, peak %d MB, %d MB kept", tt.name, took.Round(time.Millisecond), peak, m.HeapAlloc>>20)
		if took > testspeed.Slower*5*tt.limit || peak > tt.peak {
			t.Errorf("%s took %v and %d MB", tt.name, took, peak)
		}
		if p.doc.main > 10 && len(p.doc.live) > keepParts {
			t.Errorf("%d parts are laid out", len(p.doc.live))
		}
		var total, worst time.Duration
		keys := strings.Fields(strings.Repeat("pgdown ", rounds(100, 300)) + strings.Repeat("tab ", 50) + strings.Repeat("end pgup home down ", 20))
		for _, key := range keys {
			start = time.Now()
			press(p, key)
			p.View()
			took := time.Since(start)
			total, worst = total+took, max(worst, took)
		}
		mean := total / time.Duration(len(keys))
		t.Logf("%s: a key press takes %v, at most %v", tt.name, mean, worst)
		if mean > testspeed.Slower*16*time.Millisecond {
			t.Errorf("%s: a key press takes %v", tt.name, mean)
		}
		runtime.KeepAlive(p)
	}
}

// TestHostileScrolling looks for the slowest key press on input made to be
// slow. No part may be too small for Render and still take long.
func TestHostileScrolling(t *testing.T) {
	t.Parallel()
	fill := func(s string, n int) string { return strings.Repeat(s, n/len(s)) }
	const size = heavyPart - partTarget - 100
	for name, part := range map[string]string{
		"nested links": fill("[a](b", size),
		"brackets":     fill("[", size),
		"images":       fill("![", size/2) + fill("](x)", size/2),
		"emphasis":     fill("_a ", size/2) + fill("b* ", size/2),
		"quotes":       fill("\"'", size),
		"tags":         fill("<a ", size),
		"tables":       fill("|a", 300) + "\n" + fill("|-", 300) + "\n" + fill("a\n", 40),
		"references":   fill("[r]", size),
		"deep":         fill("> ", 400) + fill("b\n", size-400),
		"deep lists":   fill("- ", 400) + "a\n" + fill("\n", size-400) + "b",
		"accents":      "a" + fill("\u0301", size),
	} {
		src := strings.Repeat(part+"\n\nx\n\n", 6) + "[r]: /" + strings.Repeat("u", longDest-1)
		p := newView(t, src, 80, 50)
		worst := time.Duration(0)
		for i := range rounds(30, 300) {
			key := "pgdown"
			if i%3 == 0 {
				key = "tab"
			}
			start := time.Now()
			press(p, key)
			p.View()
			worst = max(worst, time.Since(start))
		}
		t.Logf("%s: %v", name, worst.Round(time.Millisecond))
		if worst > testspeed.Slower*2*time.Second {
			t.Errorf("%s: a key press took %v", name, worst)
		}
	}
}
