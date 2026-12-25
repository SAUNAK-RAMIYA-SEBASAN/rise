package term

import (
	"strings"
	"testing"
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

func TestFit(t *testing.T) {
	for _, s := range []string{"", "abc", "漢字漢字", lipgloss.NewStyle().Bold(true).Render("hello world")} {
		for w := 0; w < 9; w++ {
			if got := lipgloss.Width(Fit(s, w)); got != w {
				t.Errorf("Fit(%q,%d) is %d wide", s, w, got)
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
