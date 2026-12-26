package preview

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

// peakHeap runs f and returns the most heap in use meanwhile, in MB. Garbage
// that was not collected yet counts too.
func peakHeap(f func()) int {
	runtime.GC()
	stop, peak := make(chan bool), make(chan uint64)
	go func() {
		var most uint64
		for {
			var m runtime.MemStats
			runtime.ReadMemStats(&m)
			most = max(most, m.HeapAlloc)
			select {
			case <-stop:
				peak <- most
				return
			case <-time.After(2 * time.Millisecond):
			}
		}
	}()
	f()
	stop <- true
	return int(<-peak >> 20)
}

func lastText(d *flatDoc) string {
	var s []string
	for _, r := range d.blocks[len(d.blocks)-1].rows {
		s = append(s, r.text())
	}
	return strings.Join(s, " ")
}

// TestOutputBudget has small files that ask for gigabytes of output.
func TestOutputBudget(t *testing.T) {
	const size = 256 << 10
	fill := func(s string, n int) string { return strings.Repeat(s, n/len(s)) }
	target := "[a]: " + fill("u", size/2) + "\n\n"
	// Two at a time, but no other test meanwhile: a peak then counts both, which
	// can only make the check stricter.
	running := make(chan bool, 2)
	for name, src := range map[string]string{
		"long target":              target + fill("[a]\n\n", size/2),
		"long target, one block":   target + fill("[a] ", size/2),
		"long wide target":         "[a]: " + fill("é", size/2) + "\n\n" + fill("[a] ", size/2),
		"long target in a table":   target + "|a|b|\n|-|-|\n" + fill("|[a]|[a]|\n", size/2),
		"long header":              "|" + fill("h", size/2) + strings.Repeat("|h", 30) + "\n" + strings.Repeat("|-", 31) + "\n" + fill("|a|\n", size/2),
		"long header, full rows":   "|" + fill("h", size/2) + strings.Repeat("|h", 30) + "\n" + strings.Repeat("|-", 31) + "\n" + fill(strings.Repeat("|a", 31)+"\n", size/2),
		"nested code blanks":       strings.Repeat("- ", 31) + "```\n" + fill("\n", size),
		"long target in footnotes": target + "x[^n]\n\n[^n]: " + fill("[a] ", size/2),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			running <- true
			defer func() { <-running }()
			widths := []int{78}
			if name == "long target" || name == "long header" {
				widths = append(widths, 1)
			}
			for _, width := range widths {
				var d *flatDoc
				peak := peakHeap(func() { d = mustRender(t, src, width, nil) })
				t.Logf("width %d: peak %d MB, %d rows", width, peak, d.rows)
				if peak > 500 {
					t.Errorf("width %d: peak of %d MB", width, peak)
				}
				// The parser itself limits deeply nested blocks.
				if name != "nested code blanks" && !strings.Contains(strings.ReplaceAll(lastText(d), " ", ""), "Previewstopshere") {
					t.Errorf("no note at the end: %.80q", lastText(d))
				}
				if d.rows < 100 {
					t.Error("nothing is shown before the note")
				}
				for y := 1; y < d.rows; y += 1 + d.rows/1000 {
					if name != "long target in footnotes" && d.lineAt(y) < d.lineAt(y-1) {
						t.Fatalf("row %d goes back from line %d to %d", y, d.lineAt(y-1), d.lineAt(y))
					}
				}
				d.doc.placeFor(1 << 30)
			}
		})
	}
}

// TestBudgetWithCache checks that the cache does not change where a preview stops.
func TestBudgetWithCache(t *testing.T) {
	t.Parallel()
	src := "[a]: " + strings.Repeat("u", 64<<10) + "\n\n" + strings.Repeat("[a] 1\n\n[a] 2\n\n", 2000)
	c := NewCache()
	mustRender(t, "[a]: "+strings.Repeat("u", 64<<10)+"\n\n[a] 1\n\n[a] 2", 78, c)
	want := mustRender(t, src, 78, nil)
	for range 2 {
		if got := mustRender(t, src, 78, c); got.rows != want.rows || len(got.blocks) != len(want.blocks) || got.links != want.links {
			t.Errorf("%d rows and %d blocks with a cache, %d and %d without", got.rows, len(got.blocks), want.rows, len(want.blocks))
		}
	}
	if !strings.Contains(lastText(want), "Preview stops here") {
		t.Error("the budget was not reached")
	}
}

// TestBudgetIsGenerous measures dense ordinary text. The budget grows with the
// file by budgetPerByte, so staying below that means no size can reach it.
func TestBudgetIsGenerous(t *testing.T) {
	t.Parallel()
	for name, part := range map[string]string{
		"one letter paragraphs": "a\n\n",
		"short lines":           "short line\n\n",
		"list":                  "- a\n",
		"loose list":            "- a\n\n",
		"nested list":           "- a\n  - b\n    - c\n",
		"tasks":                 "- [ ] a\n",
		"quotes":                "> a\n\n",
		"headings":              "# a\n",
		"rules":                 "---\n",
		"code":                  "```\n" + strings.Repeat("a\n", 500) + "```\n",
		"blank code":            "```\n" + strings.Repeat("\n", 500) + "```\n",
		"umlauts":               "ä a ö b ü c\n\n",
		"umlaut code":           "```\n" + strings.Repeat("ä\n", 500) + "```\n",
		"Chinese":               "中文字符中文字符\n\n",
		"emphasis":              "*a* **b** `c` ",
		"small table":           "|a|b|\n|-|-|\n|c|d|\n\n",
		"long table":            "|a|b|\n|-|-|\n" + strings.Repeat("|c|d|\n", 500) + "\n",
		"umlaut table":          "|ä|ö|\n|-|-|\n" + strings.Repeat("|ü|ß|\n", 500) + "\n",
		"quoted table":          "|a|b|c|\n|-|-|-|\n" + strings.Repeat("|\"ab\"|\"cd\"|\"ef\"|\n", 500) + "\n",
		"wide table":            strings.Repeat("|a", 20) + "\n" + strings.Repeat("|-", 20) + "\n" + strings.Repeat(strings.Repeat("|a", 20)+"\n", 50) + "\n",
		"very wide table":       strings.Repeat("|name", 200) + "\n" + strings.Repeat("|-", 200) + "\n" + strings.Repeat(strings.Repeat("|a", 200)+"\n", 20) + "\n",
		"links":                 "[a](b) ",
		"math":                  "$x$ ",
		"definitions":           "a\n: b\n\n",
	} {
		src := strings.Repeat(part, max(1, rounds(10, 40)<<10/len(part)))
		for _, width := range []int{10, 20, 78, 200} {
			d := mustRender(t, src, width, nil)
			most := 0
			for _, b := range d.blocks {
				most += b.peak
			}
			if got := float64(most) / float64(len(src)); got > budgetPerByte*0.95 {
				t.Errorf("%s at %d: costs %.1f per byte, the budget is %d", name, width, got, budgetPerByte)
			} else if got > 60 {
				t.Logf("%s at %d: %.1f per byte", name, width, got)
			}
		}
	}
}

func TestMathInsideContainers(t *testing.T) {
	c := NewCache()
	for _, tt := range []struct{ src, want string }{
		{"> $$\n> x^2\n# foo $$", "▌ $$ x^2\n\nfoo $$\n══════"},
		{"> $$\n> x^2\n# foo", "▌ $$ x^2\n\nfoo\n═══"},
		{"- $$\n  x^2\n\ny $$", "• $$ x^2\n\ny $$"},
		{"- $$\n  x^2\n# y $$", "• $$ x^2\n\ny $$\n════"},
		{"> $$\n> x^2\n> $$", "▌     x²"},
		{">$$\n>x^2\n>$$", "▌     x²"},
		{"> > $$\n> > x^2\n> > $$", "▌ ▌     x²"},
		{"> > $$\n> x^2\n> $$", "▌ ▌ $$ x^2 $$"},
		{"- $$\n  x^2\n  $$", "•     x²"},
		{"- > $$\n  > x^2\n  > $$", "• ▌     x²"},
		{"1. a\n\n   $$\n   x^2\n   $$", "1. a\n\n       x²"},
		{"-\t$$\n\tx^2\n\t$$", "•     x²"},
	} {
		check(t, Plain(tt.src, 40), tt.want)
		fresh, cached := dump(mustRender(t, tt.src, 40, nil)), dump(mustRender(t, tt.src, 40, c))
		check(t, cached, fresh)
	}
}

// TestDenseTable has a table with a cell for every two bytes. Its first rows
// are a table, and the rest must still be there as text.
func TestDenseTable(t *testing.T) {
	row := "|" + strings.Repeat("a|", 31) + "\n"
	head := row + strings.Repeat("|-", 31) + "\n"
	src := head + strings.Repeat(row, 2<<20/len(row)) + "\nend"
	var d *flatDoc
	peak := peakHeap(func() { d = mustRender(t, src, 78, nil) })
	t.Logf("peak %d MB, %d rows", peak, d.rows)
	if peak > 400 {
		t.Errorf("peak of %d MB", peak)
	}
	if len(d.blocks) != 3 || lastText(d) != "end" {
		t.Fatalf("%d blocks, the last is %.80q", len(d.blocks), lastText(d))
	}
	rest := d.blocks[1]
	if got := rest.rows[len(rest.rows)-1].text() + "\n"; got != row {
		t.Errorf("the rest ends with %q", got)
	}
	if got, want := len(rest.rows)+rest.line, strings.Count(src, "\n")-1; got != want {
		t.Errorf("the source ends at line %d, want %d", got, want)
	}
}

// TestTablesOverLimit has several tables after the limit, in containers and
// with text above them.
func TestTablesOverLimit(t *testing.T) {
	full := strings.Repeat("|a", 500) + "\n" + strings.Repeat("|-", 500) + "\n" + strings.Repeat("|a\n", fewCells/500) + "\n"
	d := mustRender(t, full+"text\n|a|`b\\|c`|\n|-|-|\n|c|d|\n\n> |a|\n> |-|\n> |b|\n\nnot\n|a|b\n|-|\n\nend", 40, nil)
	var got []string
	for _, b := range d.blocks[1:] {
		for _, r := range b.rows {
			got = append(got, strings.TrimRight(r.text(), " "))
		}
	}
	// The first table leaves out one row, because its header counts too.
	check(t, strings.Join(got, "\n"), lines("|a", "text", "|a|`b\\|c`|", "|-|-|", "|c|d|", "▌ |a|", "▌ |-|", "▌ |b|", "not |a|b |-|", "end"))
}

// TestLargeTables must not lose a row, or show any as source.
func TestLargeTables(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		row        string
		cols, rows int
	}{
		"200,000 cells":       {"| cell | 12 | x | long words |\n", 4, 50000},
		"3 MB of quoted text": {"|\"ab\"|\"cd\"|\"ef\"|\n", 3, 3 << 20 / 17},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			src := strings.Repeat("|h", tt.cols) + "\n" + strings.Repeat("|-", tt.cols) + "\n" + strings.Repeat(tt.row, tt.rows)
			d := mustRender(t, src, 78, nil)
			if len(d.blocks) != 1 || d.rows != tt.rows+2 || d.lineAt(d.rows-1) != tt.rows+1 {
				t.Errorf("%d blocks and %d rows, want 1 and %d", len(d.blocks), d.rows, tt.rows+2)
			}
		})
	}
}

// TestAfterLimit has a block that reaches a limit. What follows in other parts
// of the file must look as it does alone, and past the limit for footnotes,
// a definition must still be there as text.
func TestAfterLimit(t *testing.T) {
	t.Parallel()
	deep := ""
	for i := range 60 {
		deep += strings.Repeat("  ", i) + "- a\n"
	}
	notes := ""
	for i := range maxFootnotes {
		notes += "[^" + strings.Repeat("a", i%70+1) + strings.Repeat("b", i/70) + "]: x\n\n"
	}
	table := "|a|b|\n|-|-|\n|c|d|\n"
	list := "- 1\n  - 2\n    - 3\n      - 4\n        - 5\n          - 6\n"
	for name, tt := range map[string]struct{ before, after string }{
		"nesting":   {deep + strings.Repeat(strings.Repeat(" ", 120)+"w\n\n", 40000), list},
		"cells":     {strings.Repeat("|a", 500) + "\n" + strings.Repeat("|-", 500) + "\n" + strings.Repeat("|a\n", fewCells/500), table},
		"footnotes": {notes, "[^z]: y z"},
	} {
		want := tt.after
		if name != "footnotes" {
			want = Plain(tt.after, 60)
		}
		over := mustRender(t, tt.before+"\n# x\n\n"+strings.Repeat("filler ", partTarget/7+2)+"\n\n"+tt.after, 60, nil)
		var got []string
		for _, r := range over.blocks[over.main-1].rows {
			got = append(got, r.text())
		}
		check(t, strings.Join(got, "\n"), want)
	}
}
