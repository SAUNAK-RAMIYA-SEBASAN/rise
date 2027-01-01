package editor

import (
	"math/rand"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// slowLayout wraps with clusters only, the plain way.
func slowLayout(b *buffer, start, end, width int) *layout {
	l := &layout{rows: make([]row, 1)}
	l.prefix, l.hang = hanging(b, start, end, width)
	for {
		i := len(l.rows) - 1
		cs, next := l.row(b, start, end, width, i)
		l.total = l.rows[i].col + len(cs)
		if next >= end {
			return l
		}
		l.rows = append(l.rows, row{next - start, l.total})
	}
}

func TestASCIIRowsMatchClusters(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(3))
	plain := []string{"a", "word", " ", "  ", "- ", "> ", "1. ", "longer-word", "    "}
	for i := range 20000 {
		var sb strings.Builder
		if i%50 == 0 { // longer than one piece of lookahead
			sb.WriteString(strings.Repeat("some words ", rng.Intn(500)))
		}
		for range rng.Intn(40) {
			if rng.Intn(15) == 0 {
				sb.WriteString(nasty[rng.Intn(len(nasty))])
			} else {
				sb.WriteString(plain[rng.Intn(len(plain))])
			}
		}
		text, width := sb.String(), 1+rng.Intn(30)
		b := newBuffer("x\n" + text)
		got, want := newLayout(b, 2, b.size, width), slowLayout(b, 2, b.size, width)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("width %d, %q:\n got %+v\nwant %+v", width, text, got, want)
		}
	}
}

// slowSkip is skip, one cluster at a time.
func slowSkip(m *model, off int, forward bool, run class) int {
	start, end := m.buf.lineBounds(m.buf.lineOf(off))
	for {
		to := off
		if forward && off < end {
			to = m.next(off)
		} else if !forward && off > start {
			to = m.prev(off)
		}
		if to == off || classOf(m.buf.slice(min(off, to), max(off, to))) != run {
			return off
		}
		off = to
	}
}

func TestSkipMatchesClusters(t *testing.T) {
	t.Parallel()
	for seed := range int64(6) {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			checkSkip(t, rand.New(rand.NewSource(seed)))
		})
	}
}

func checkSkip(t *testing.T, rng *rand.Rand) {
	for i := range 500 {
		text := randomText(rng, 30)
		if i%50 == 0 { // longer than one piece, with characters across its edge
			text = strings.Repeat([]string{"x", "世", "é", " ", "e\u0301", "\xff", "!"}[rng.Intn(7)], 100+rng.Intn(400)) + text
		}
		m := newModel("x\n" + text + "\ny")
		m.width = 1 + rng.Intn(30)
		start, end := m.buf.lineBounds(1)
		for off, n := start, 0; n < 8; off, n = m.next(off), n+1 {
			for _, run := range []class{classSpace, classWord, classOther} {
				for _, forward := range []bool{true, false} {
					if got, want := m.skip(off, forward, run), slowSkip(&m, off, forward, run); got != want {
						t.Fatalf("width %d, %q from %d, forward %v, class %d: %d, want %d", m.width, text, off, forward, run, got, want)
					}
				}
			}
			if off += rng.Intn(1 + len(text)/4); off < end {
				off = m.snap(off)
			}
			if off >= end {
				break
			}
		}
	}
}

func TestTabInLongLine(t *testing.T) {
	// Below the limit the column is exact, tabs and wide characters included.
	text := strings.Repeat("世a\t", 1000) + "bc"
	e := open(text, 40, 5)
	press(e, "ctrl+end", "tab")
	wantText(t, e, text+"  ")

	for _, size := range []int{tabLookBack - 1, tabLookBack, tabLookBack + 5, 3*tabLookBack + 2} {
		text := strings.Repeat("x", size)
		for _, width := range []int{40, 81} { // the width must not matter
			e := open(text, width, 5)
			press(e, "ctrl+end", "tab", "tab")
			wantText(t, e, text+strings.Repeat(" ", term.TabStop-size%term.TabStop+term.TabStop))
			press(e, "ctrl+z", "ctrl+z")
			wantText(t, e, text)
		}
	}

	// The limit can fall inside a character.
	text = strings.Repeat("世", tabLookBack)
	e = open(text, 40, 5)
	press(e, "ctrl+end", "tab")
	if n := len(e.Text()) - len(text); n < 1 || n > term.TabStop || !strings.HasPrefix(e.Text(), text) {
		t.Errorf("tab added %d bytes", n)
	}
	press(e, "ctrl+z")
	wantText(t, e, text)
}

// allocated returns the MB f allocates. That tells whether f builds clusters
// for a whole line, without depending on the speed of the computer. The tests
// that use it do not run in parallel, so nothing else allocates meanwhile.
func allocated(f func()) float64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return float64(after.TotalAlloc-before.TotalAlloc) / (1 << 20)
}

func TestLongLineKeysAreCheap(t *testing.T) {
	const size = 2 << 20
	for name, text := range map[string]string{
		"word": strings.Repeat("x", size), "wide word": strings.Repeat("世", size/3),
	} {
		e := open(text, 80, 24)
		for key, limit := range map[string]float64{"tab": 10, "ctrl+left": 10, "ctrl+right": 10} {
			press(e, "ctrl+end")
			if key == "ctrl+right" {
				press(e, "ctrl+home")
			}
			if got := allocated(func() { press(e, key) }); got > limit {
				t.Errorf("%s in a 2 MB %s allocated %.0f MB, limit %.0f", key, name, got, limit)
			}
			for e.Text() != text {
				press(e, "ctrl+z")
			}
		}
		press(e, "ctrl+home")
		if got := allocated(func() { click(e, 3, 1, 0); click(e, 3, 1, 0) }); got > 20 {
			t.Errorf("double click in a 2 MB %s allocated %.0f MB", name, got)
		}
		if e.SelectedText() != text {
			t.Errorf("double click did not select the whole %s", name)
		}
	}
}

func TestResizeLongLineIsCheap(t *testing.T) {
	text := strings.Repeat("some words ", 5<<20/11)
	e := open(text, 80, 24)
	if got := allocated(func() { e.SetSize(100, 24); e.View() }); got > 30 {
		t.Errorf("resize with a 5 MB line allocated %.0f MB", got)
	}
	wantText(t, e, text)
}

// A run of accents was one cluster of any length, measured again several times
// for every key.
func TestLongAccentRun(t *testing.T) {
	text := "a" + strings.Repeat("\u0301", 1<<18)
	e := open(text, 80, 24)
	press(e, "ctrl+end")
	// Half a megabyte is on the screen at once, so drawing it takes some.
	if got := allocated(func() { typeText(e, "b"); checkView(t, e) }); got > 60 {
		t.Errorf("a key after the accents allocated %.0f MB", got)
	}
	press(e, "ctrl+home", "right")
	// Here the rest of the run is divided anew, so this takes more, but once
	// and not on every lookup.
	if got := allocated(func() { typeText(e, "b"); checkView(t, e) }); got > 120 {
		t.Errorf("a key inside the accents allocated %.0f MB", got)
	}
	press(e, "ctrl+right", "ctrl+left", "ctrl+end", "backspace")
	for range 6 {
		press(e, "ctrl+z")
	}
	if e.Text() != text {
		t.Error("undo did not restore the text")
	}
}

func benchResize(b *testing.B, text string) {
	e := open(text, 120, 50)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		e.SetSize(100+i%2, 50)
		e.View()
	}
}

func Benchmark25MBLineResize(b *testing.B) { benchResize(b, strings.Repeat("word ", 25<<20/5)) }
func Benchmark25MBWideLineResize(b *testing.B) {
	benchResize(b, strings.Repeat("世", 25<<20/3))
}

func benchLongWord(b *testing.B, key string) {
	e := open(strings.Repeat("x", 25<<20), 120, 50)
	b.ReportAllocs()
	for b.Loop() {
		press(e, "ctrl+end", key)
	}
}

func Benchmark25MBLineTab(b *testing.B)      { benchLongWord(b, "tab") }
func Benchmark25MBWordCtrlLeft(b *testing.B) { benchLongWord(b, "ctrl+left") }

func benchAccents(b *testing.B, keys ...string) {
	e := open("a"+strings.Repeat("\u0301", 1<<19), 120, 50)
	press(e, keys...)
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		typeOne(e, i)
		e.View()
	}
}

func Benchmark1MBAccentsTypeAfter(b *testing.B)  { benchAccents(b, "ctrl+end") }
func Benchmark1MBAccentsTypeInside(b *testing.B) { benchAccents(b, "right") }
