package editor

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// slowFind finds all matches the plain way: line by line, with the clusters of
// each whole line.
func slowFind(src string, q Query) []span {
	want := []rune(q.Text)
	var out []span
	off := 0
	for _, line := range strings.SplitAfter(src, "\n") {
		content := strings.TrimSuffix(line, "\n")
		if len(content) < len(line) {
			content = strings.TrimSuffix(content, "\r")
		}
		ends := map[int]bool{0: true}
		for _, c := range term.Clusters(content, 0) {
			ends[c.End] = true
		}
		for i := 0; i < len(content); {
			j := i
			ok := ends[i]
			for _, w := range want {
				r, n := utf8.DecodeRuneInString(content[j:])
				if n == 0 || r == utf8.RuneError && n == 1 || r != w && (q.MatchCase || foldRune(r) != foldRune(w)) {
					ok = false
					break
				}
				j += n
			}
			if ok && ends[j] {
				out = append(out, span{off + i, off + j})
				i = j
				continue
			}
			_, n := utf8.DecodeRuneInString(content[i:])
			i += n
		}
		off += len(line)
	}
	return out
}

func allMatches(e *Editor) (out []span) {
	e.m.eachMatch(0, e.m.buf.size, func(s span) bool { out = append(out, s); return true })
	return out
}

func TestFoldRune(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		f := foldRune(r)
		if f != foldRune(f) || foldRune(unicode.ToLower(r)) != f {
			t.Fatalf("%U folds to %U, then %U; its lower case to %U", r, f, foldRune(f), foldRune(unicode.ToLower(r)))
		}
		// The ways a match can start must include every rune with this fold.
		if f != r {
			if starts := newFinder(Query{Text: string(f)}).starts; !slices.Contains(starts, string(r)) && utf8.ValidRune(r) {
				t.Fatalf("a search for %q does not look for %q", f, r)
			}
		}
	}
}

// The quick check must agree with real clusters, whatever is around.
func TestSplitsMatchesClusters(t *testing.T) {
	t.Parallel()
	partners := []rune("a \t7-é世か가👍👩\u0301\u20e3\u0600\u200d\ufe0f🇺\u1100\u1161\u11a8\U0001f3fb\u0e33\u0903\u093f\u094d\u0915\r")
	check := func(a, b rune) {
		s := string(a) + string(b)
		yes, sure := splits(s, len(string(a)))
		if !sure {
			return
		}
		got := false
		for _, c := range term.Clusters(s, 0) {
			got = got || c.Start == len(string(a))
		}
		if got != yes {
			t.Errorf("between %U and %U: %v, want %v", a, b, yes, got)
		}
	}
	for r := rune(0); r < 0x20000 && !t.Failed(); r++ {
		// A sample of Chinese characters and Hangul syllables is enough.
		if !utf8.ValidRune(r) || r > 0x3400 && r < 0xd7a0 && (r < 0xa000 || r > 0xac00) && r%16 > 0 {
			continue
		}
		for _, p := range partners {
			check(r, p)
			check(p, r)
		}
	}
}

func TestFindMatchesPlainSearch(t *testing.T) {
	t.Parallel()
	for seed := range int64(8) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewSource(seed))
			units := append([]string{"A", "aa", "Word", "İ", "ı", "ß", "ẞ", "ſ", "K", "k", "s", "ss", "\n", "\r\n", "🇸", "क", "क्", "क्ष"}, nasty...)
			for range 400 {
				var sb strings.Builder
				for range rng.Intn(60) {
					sb.WriteString(units[rng.Intn(len(units))])
				}
				e := open(sb.String(), 20, 5)
				q := Query{MatchCase: rng.Intn(2) == 0}
				for range 1 + rng.Intn(2) {
					q.Text += units[rng.Intn(len(units))]
				}
				if !utf8.ValidString(q.Text) || strings.ContainsAny(q.Text, "\r\n") {
					continue
				}
				e.SetQuery(q)
				got, want := allMatches(e), slowFind(e.Text(), q)
				if !slices.Equal(got, want) {
					t.Fatalf("%+v in %q:\n got %v\nwant %v", q, e.Text(), got, want)
				}
				checkSteps(t, e, want)
			}
		})
	}
}

// checkSteps goes through all matches in both directions, from where the caret
// is.
func checkSteps(t *testing.T, e *Editor, all []span) {
	t.Helper()
	press(e, "ctrl+home")
	if n, total := e.Matches(); n != 0 || total != len(all) {
		t.Fatalf("%d of %d, want 0 of %d", n, total, len(all))
	}
	if len(all) == 0 {
		if e.FindNext(true) || e.FindNext(false) || e.FindFrom(0, 0) || e.Replace("x") {
			t.Fatal("found something")
		}
		return
	}
	step := func(forward bool, want int) {
		if !e.FindNext(forward) {
			t.Fatal("nothing found")
		}
		lo, hi := e.m.sel.bounds()
		if (span{lo, hi}) != all[want] || e.m.snap(lo) != lo || e.m.snap(hi) != hi {
			t.Fatalf("match %d is at %d-%d, want %v", want+1, lo, hi, all[want])
		}
		if n, total := e.Matches(); n != want+1 || total != len(all) {
			t.Fatalf("%d of %d, want %d of %d", n, total, want+1, len(all))
		}
	}
	for i := range all {
		step(true, i)
	}
	step(true, 0)
	step(false, len(all)-1)
	for i := len(all) - 2; i >= 0; i-- {
		step(false, i)
	}
}

func TestFindBasics(t *testing.T) {
	e := open("one two\nTwo İstanbul\ntwo straße", 40, 5)
	if e.FindNext(true) {
		t.Error("found something without a query")
	}
	e.SetQuery(Query{Text: "two"})
	if !e.FindFrom(0, 5) || e.SelectedText() != "Two" {
		t.Errorf("FindFrom selected %q", e.SelectedText())
	}
	if !e.FindFrom(2, 1) || e.m.sel.anchor != 4 {
		t.Errorf("FindFrom did not wrap round: %+v", e.m.sel)
	}
	if n, total := e.Matches(); n != 1 || total != 3 {
		t.Errorf("%d of %d", n, total)
	}
	e.SetQuery(Query{Text: "two", MatchCase: true})
	if _, total := e.Matches(); total != 2 {
		t.Errorf("%d with matching case", total)
	}
	for query, want := range map[string]string{"istanbul": "İstanbul", "STRAẞE": "straße", "strasse": "", "two\nT": "", "o\r": ""} {
		press(e, "ctrl+home")
		e.SetQuery(Query{Text: query})
		if e.FindNext(true); e.SelectedText() != want {
			t.Errorf("%q selected %q, want %q", query, e.SelectedText(), want)
		}
	}
	e.SetQuery(Query{})
	if n, total := e.Matches(); n != 0 || total != 0 || e.FindNext(true) || e.ReplaceAll("x") != 0 || e.Dirty() {
		t.Error("an empty query found something")
	}
	// Part of a cluster is not a match: the first e has an accent.
	e = open("e\u0301e 👩‍💻👩", 40, 5)
	e.SetQuery(Query{Text: "e"})
	if _, total := e.Matches(); total != 1 {
		t.Errorf("%d matches of e", total)
	}
	e.SetQuery(Query{Text: "👩"})
	if _, total := e.Matches(); total != 1 {
		t.Errorf("%d matches of an emoji", total)
	}
}

func TestMatchesAreDrawn(t *testing.T) {
	e := open("# a cat\ncat cat "+strings.Repeat("x", 30)+"cat", 21, 5)
	e.SetQuery(Query{Text: "cat"})
	press(e, "down")
	e.FindNext(true)
	match, sel := e.theme.Match.Render("cat"), e.theme.Selection.Render("cat")
	if match = e.brush(inkMatch).open + "cat" + e.brush(inkMatch).close; strings.Count(e.View(), match) != 3 {
		t.Errorf("matches not marked: %q", e.View())
	}
	if strings.Count(e.View(), sel) != 1 {
		t.Errorf("selected match not marked: %q", e.View())
	}
	checkView(t, e)
	e.SetQuery(Query{})
	if strings.Contains(e.View(), match) {
		t.Error("matches still marked")
	}

	// A match that is split over two rows.
	e = open("aaaaaaaaaabbbbbbbbbb", 11, 3)
	e.SetQuery(Query{Text: "aabb"})
	b := e.brush(inkMatch)
	if v := e.View(); !strings.Contains(v, b.open+"aa"+b.close) || !strings.Contains(v, b.open+"bb"+b.close) {
		t.Errorf("split match: %q", v)
	}
}

func TestReplace(t *testing.T) {
	e := open("cat Cat\r\ncat", 40, 5)
	e.SetQuery(Query{Text: "cat"})
	if !e.Replace("dog") || e.Dirty() {
		t.Fatal("the first call must only select")
	}
	if !e.Replace("a cat") { // holds the query, but is not searched again
		t.Fatal("no next match")
	}
	wantText(t, e, "a cat Cat\r\ncat")
	if n, total := e.Matches(); n != 2 || total != 3 || e.SelectedText() != "Cat" {
		t.Fatalf("%d of %d, %q", n, total, e.SelectedText())
	}
	e.Replace("")
	e.Replace("$1")
	wantText(t, e, "a cat \r\n$1")
	if n, total := e.Matches(); n != 1 || total != 1 {
		t.Fatalf("%d of %d", n, total)
	}
	if e.Replace("x") {
		t.Error("a match is left")
	}
	press(e, "ctrl+z")
	wantText(t, e, "a cat \r\n$1")
	press(e, "ctrl+z", "ctrl+z", "ctrl+z")
	if e.Dirty() {
		t.Error("each replacement must be one undo step")
	}
}

func TestReplaceAll(t *testing.T) {
	for _, count := range []int{1, 5, fewMatches, fewMatches + 1, 3000} {
		src := strings.Repeat("a cat\r\n", count) + "end"
		e := openNumbered(src, 40, 5)
		e.SetQuery(Query{Text: "CAT"})
		e.Matches()
		press(e, "ctrl+end", "left")
		at := e.Position()
		if n := e.ReplaceAll("cat cat"); n != count {
			t.Fatalf("%d replaced, want %d", n, count)
		}
		wantText(t, e, strings.Repeat("a cat cat\r\n", count)+"end")
		if e.Position() != at {
			t.Errorf("caret moved to %+v", e.Position())
		}
		if _, total := e.Matches(); total != 2*count {
			t.Errorf("%d matches, want %d", total, 2*count)
		}
		checkView(t, e)
		press(e, "ctrl+z")
		wantText(t, e, src)
		if e.Dirty() || e.Position() != at {
			t.Errorf("%d: undo is not one step, or lost the caret: %+v", count, e.Position())
		}
		press(e, "ctrl+y")
		wantText(t, e, strings.Repeat("a cat cat\r\n", count)+"end")
		if e.Position() != at {
			t.Errorf("caret after redo %+v", e.Position())
		}
	}

	// Line breaks take the file's ending, and the column of numbers follows.
	e := openNumbered(strings.Repeat("x\r\n", 600), 40, 5)
	e.SetQuery(Query{Text: "x"})
	e.ReplaceAll("1\n2")
	wantText(t, e, strings.Repeat("1\r\n2\r\n", 600))
	if e.gutter != 6 {
		t.Errorf("column %d", e.gutter)
	}

	// The caret inside a match goes behind the replacement.
	e = open("a cat b", 40, 5)
	press(e, "right", "right", "right")
	e.SetQuery(Query{Text: "cat"})
	e.ReplaceAll("mouse")
	wantPos(t, e, 0, 7)

	// Replacing with the same text changes nothing.
	e = open("cat cat", 40, 5)
	e.SetQuery(Query{Text: "cat"})
	if n := e.ReplaceAll("cat"); n != 2 || e.Dirty() {
		t.Errorf("%d replaced, dirty %v", n, e.Dirty())
	}

	// A result that would fill the memory is refused.
	src := strings.Repeat("a", 1<<20)
	e = open(src, 40, 5)
	e.SetQuery(Query{Text: "a"})
	if n := e.ReplaceAll(strings.Repeat("b", 1000)); n != 0 || e.Text() != src {
		t.Errorf("%d replaced", n)
	}
}

// The counts are kept up to date by each edit instead of counting again.
func TestMatchCountFollowsEdits(t *testing.T) {
	t.Parallel()
	for seed := range int64(8) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			rng := rand.New(rand.NewSource(seed))
			units := []string{"a", "aa", "b", "ab ", "\n", "\r\n", "é", "a\u0301", "\u0301", "👩‍💻", "\r"}
			some := func(n int) string {
				var sb strings.Builder
				for range rng.Intn(n + 1) {
					sb.WriteString(units[rng.Intn(len(units))])
				}
				return sb.String()
			}
			for _, query := range []string{"a", "aa", "ab", "É", "👩‍💻"} {
				e := open(some(300), 30, 6)
				q := Query{Text: query}
				e.SetQuery(q)
				for range 120 {
					switch rng.Intn(8) {
					case 0, 1:
						e.FindNext(rng.Intn(2) == 0)
					case 2:
						e.Replace(some(2))
					case 3:
						press(e, "ctrl+z")
					case 4:
						press(e, "ctrl+y")
					case 5:
						e.m.setCaret(e.m.snap(rng.Intn(e.m.buf.size+1)), rng.Intn(2) == 0)
						e.DeleteSelection()
					case 6:
						e.m.setCaret(e.m.snap(rng.Intn(e.m.buf.size+1)), false)
						e.Insert(some(4))
					case 7:
						if rng.Intn(10) == 0 {
							e.ReplaceAll(some(2))
						}
					}
					all := slowFind(e.Text(), q)
					lo, hi := e.m.sel.bounds()
					want := slices.Index(all, span{lo, hi}) + 1
					if n, total := e.Matches(); n != want || total != len(all) {
						t.Fatalf("%q in %q: %d of %d, want %d of %d", query, e.Text(), n, total, want, len(all))
					}
				}
			}
		})
	}
}

func TestFindInLongLine(t *testing.T) {
	t.Parallel()
	for _, unit := range []string{"some words ", "世界 é ", "a"} {
		half := strings.Repeat(unit, 150<<10/len(unit))
		src := half + "needle" + half
		e := open(src, 80, 10)
		first, _ := utf8.DecodeRuneInString(unit)
		for _, text := range []string{"NEEDLE", string(first), strings.TrimSpace(unit)} {
			q := Query{Text: text}
			e.SetQuery(q)
			all := slowFind(src, q)
			for _, forward := range []bool{true, false} {
				e.m.setCaret(e.m.snap(len(src)*3/4), false)
				e.FindNext(forward)
				lo, hi := e.m.sel.bounds()
				n := slices.Index(all, span{lo, hi}) + 1
				if got, total := e.Matches(); n == 0 || got != n || total != len(all) {
					t.Fatalf("%q: %d of %d, want %d of %d", text, got, total, n, len(all))
				}
				if !strings.Contains(e.View(), e.brush(inkSelected).open) {
					t.Errorf("%q: selected match not drawn", text)
				}
			}
			e.Replace("x")
			if _, total := e.Matches(); total != len(all)-1 {
				t.Errorf("%q: %d matches after replacing one of %d", text, total, len(all))
			}
			press(e, "ctrl+z")
		}
	}
}

func TestGoTo(t *testing.T) {
	e := open(strings.Repeat("line\n", 100), 20, 12)
	press(e, "ctrl+a")
	for _, tt := range [][3]int{{50, 50, 47}, {0, 0, 0}, {2, 2, 0}, {-4, 0, 0}, {999, 100, 89}} {
		e.GoTo(tt[0])
		wantPos(t, e, tt[1], 0)
		if e.TopLine() != tt[2] || e.SelectedText() != "" {
			t.Errorf("GoTo(%d): top %d, want %d", tt[0], e.TopLine(), tt[2])
		}
		if _, _, ok := e.Cursor(); !ok {
			t.Errorf("GoTo(%d): caret not visible", tt[0])
		}
	}
	e.SetSize(20, 1)
	e.GoTo(50)
	wantCursor(t, e, 0, 0)
	early := New("a\nb\nc", term.NewTheme())
	early.GoTo(2) // before the first SetSize
	wantPos(t, early, 2, 0)
}

func benchFind(b *testing.B, src, query string, step func(e *Editor)) {
	e := openNumbered(src, 120, 50)
	for b.Loop() {
		e.SetQuery(Query{})
		e.SetQuery(Query{Text: query})
		step(e)
	}
}

// One more letter in the find bar: count all, go to the first, draw.
func countAndShow(e *Editor) {
	e.FindFrom(0, 0)
	e.Matches()
	e.View()
}

func Benchmark10MBFindCommon(b *testing.B) { benchFind(b, realistic(10<<20), "e", countAndShow) }
func Benchmark10MBFindWord(b *testing.B)   { benchFind(b, realistic(10<<20), "text", countAndShow) }
func Benchmark10MBFindNothing(b *testing.B) {
	benchFind(b, realistic(10<<20), "zebra", countAndShow)
}
func Benchmark100KBFindCommon(b *testing.B) { benchFind(b, realistic(100<<10), "e", countAndShow) }
func Benchmark10MBFindFlags(b *testing.B) {
	benchFind(b, strings.Repeat(strings.Repeat("🇺🇸", 100)+"\n", 10<<20/801), "🇺🇸", countAndShow)
}

func Benchmark10MBFindNext(b *testing.B) {
	e := openNumbered(realistic(10<<20), 120, 50)
	e.SetQuery(Query{Text: "text"})
	e.Matches()
	for b.Loop() {
		e.FindNext(true)
		e.Matches()
		e.View()
	}
}

func Benchmark10MBReplaceOne(b *testing.B) {
	e := openNumbered(realistic(10<<20), 120, 50)
	e.SetQuery(Query{Text: "text"})
	e.Matches()
	for b.Loop() {
		e.Replace("word")
		e.Matches()
		e.View()
	}
}

func Benchmark10MBReplaceAll(b *testing.B) {
	e := openNumbered(realistic(10<<20), 120, 50)
	e.SetQuery(Query{Text: "e"})
	b.ReportAllocs()
	for b.Loop() {
		e.ReplaceAll("EE")
		press(e, "ctrl+z")
	}
}
