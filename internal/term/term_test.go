package term

import (
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"

	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
)

func TestSafeRemovesEveryControl(t *testing.T) {
	for r := rune(0); r <= 0x2069; r++ {
		if r == '\n' || r == '\t' {
			continue
		}
		for _, g := range Safe("a" + string(r) + "b") {
			if g < 0x20 || g >= 0x7f && g <= 0x9f || g >= 0x202a && g <= 0x202e {
				t.Fatalf("%U left %U", r, g)
			}
		}
	}
	if got := Safe("\x1b]52;c;x\x07\x9b\xff"); strings.ContainsAny(got, "\x1b\x07") || !utf8.ValidString(got) {
		t.Fatalf("got %q", got)
	}
	if got := Safe("a\tb\nc漢"); got != "a\tb\nc漢" {
		t.Fatalf("changed safe text: %q", got)
	}
}

// TestInvisible hides nothing in names and copied code, but keeps the flags that
// are made of invisible characters.
func TestInvisible(t *testing.T) {
	for _, r := range []rune{0x200b, 0x200e, 0x200f, 0x61c, 0x2060, 0x2064, 0xe0001, 0xe0041} {
		in := "a" + string(r) + "b"
		if got := Safe(in); got != "a\ufffdb" {
			t.Errorf("%U: Safe gives %q", r, got)
		}
		if got := Strip(in); got != "ab" {
			t.Errorf("%U: Strip gives %q", r, got)
		}
	}
	scotland := "\U0001f3f4\U000e0067\U000e0062\U000e0073\U000e0063\U000e0074\U000e007f"
	if Safe(scotland) != scotland || Strip("👩‍💻"+scotland) != "👩‍💻"+scotland {
		t.Error("an emoji was damaged")
	}
}

// TestPlain compares the shortcut for plain characters with the library.
func TestPlain(t *testing.T) {
	var some []string
	for r := rune(1); r < 0xd7ff; r++ {
		n, width := plain(string(r))
		if n == 0 {
			continue
		}
		if w := ansi.StringWidth(Safe(string(r))); w != width && r != '\t' {
			t.Fatalf("%U is %d wide, not %d", r, w, width)
		}
		if r < 0x80 || r%97 == 0 {
			some = append(some, string(r))
		}
	}
	for _, a := range some {
		for _, b := range some {
			if a+b == "\r\n" {
				continue
			}
			if got, _, _, _ := uniseg.FirstGraphemeClusterInString(a+b, -1); got != a {
				t.Fatalf("%q and %q are one cluster", a, b)
			}
		}
	}
	for in, want := range map[string]int{"e\u0301": 1, "漢\ufe00": 1, "が\u3099x": 2, "é\u0301é": 2, "\r\n": 1, "한\u11a8": 1} {
		if got := len(Clusters(in, 0)); got != want {
			t.Errorf("%q has %d clusters, not %d", in, got, want)
		}
	}
}

func TestClusters(t *testing.T) {
	cases := []struct {
		in     string
		start  int
		widths []int
	}{
		{"", 0, nil},
		{"ab", 0, []int{1, 1}},
		{"a\tb", 0, []int{1, 3, 1}},
		{"\t", 3, []int{1}},
		{"漢a", 0, []int{2, 1}},
		{"👩‍💻x", 0, []int{2, 1}},
		{"e\u0301x", 0, []int{1, 1}},
		{"\u200b", 0, []int{1}},
		{"\x1b[", 0, []int{1, 1}},
		{"\xff\xfe", 0, []int{1, 1}},
	}
	for _, c := range cases {
		got := Clusters(c.in, c.start)
		if len(got) != len(c.widths) {
			t.Errorf("%q: %d clusters, want %d: %+v", c.in, len(got), len(c.widths), got)
			continue
		}
		pos := 0
		for i, g := range got {
			if g.Width != c.widths[i] || g.Start != pos || lipgloss.Width(g.Text) != g.Width {
				t.Errorf("%q[%d] = %+v, want width %d at %d", c.in, i, g, c.widths[i], pos)
			}
			pos = g.End
		}
		if pos != len(c.in) {
			t.Errorf("%q: covered %d of %d bytes", c.in, pos, len(c.in))
		}
	}
}

func TestClusterSizeIsBounded(t *testing.T) {
	s := "a" + strings.Repeat("\u0301", 1<<19)
	start := time.Now()
	pos := 0
	for _, c := range Clusters(s, 0) {
		if c.Start != pos || c.End-c.Start > maxCluster || !utf8.ValidString(s[c.Start:c.End]) {
			t.Fatalf("bad cluster %d-%d", c.Start, c.End)
		}
		pos = c.End
	}
	if pos != len(s) {
		t.Fatalf("covered %d of %d", pos, len(s))
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestClean(t *testing.T) {
	if got := Clean("a\x00b\xed\xa0\xbdc漢"); got != "a\ufffdb\ufffdc漢" {
		t.Fatalf("%q", got)
	}
}

func TestFit(t *testing.T) {
	for _, s := range []string{"", "abc", "漢字漢字", lipgloss.NewStyle().Bold(true).Render("hello world")} {
		for w := 0; w < 9; w++ {
			if got := lipgloss.Width(Fit(s, w)); got != w {
				t.Errorf("Fit(%q,%d) is %d wide", s, w, got)
			}
		}
	}
}

func TestGutter(t *testing.T) {
	th := NewTheme()
	for _, lines := range []int{0, 1, 999, 1000, 5_000_000} {
		for _, view := range []int{0, 1, 24, 25, 80} {
			w := GutterWidth(lines, view)
			if w > 0 && view-w < 20 {
				t.Errorf("%d lines leave %d of %d cells", lines, view-w, view)
			}
			for _, line := range []int{-1, 0, lines - 1} {
				for _, current := range []bool{false, true} {
					if got := lipgloss.Width(Gutter(th, w, line, current)); got != w {
						t.Errorf("gutter for line %d is %d wide, want %d", line, got, w)
					}
				}
			}
		}
	}
}

func TestScrollbar(t *testing.T) {
	th := NewTheme()
	bottom := Scrollbar(th, 10, 1000, 990)
	if !strings.Contains(bottom[9], "┃") {
		t.Error("grip is not at the end")
	}
	if !strings.Contains(Scrollbar(th, 10, 1000, 0)[0], "┃") {
		t.Error("grip is not at the start")
	}
	Scrollbar(th, 0, 5, 0)
	Scrollbar(th, 3, 100, 9999)
}
