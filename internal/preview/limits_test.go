package preview

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

// TestCutKeepsText cuts blocks that are too long, and looks for every line.
func TestCutKeepsText(t *testing.T) {
	const n = 2*maxLines + 5000
	for _, start := range []string{"", "> ", "- x\n  ", "[^n]: x\n    ", "x\n: "} {
		var b strings.Builder
		if strings.HasPrefix(start, "[^") {
			b.WriteString("[^n]\n\n")
		}
		b.WriteString(start)
		rest := map[string]string{"> ": "> ", "- x\n  ": "  ", "[^n]: x\n    ": "    ", "x\n: ": "  "}[start]
		for i := range n {
			if i > 0 {
				b.WriteString(rest)
			}
			fmt.Fprintf(&b, "w%dw\n", i)
		}
		// What is cut off a footnote moves to the main text, so only count.
		seen := map[string]bool{}
		for _, w := range strings.Fields(Plain(b.String(), 80)) {
			seen[w] = true
		}
		for i := range n {
			if !seen[fmt.Sprintf("w%dw", i)] {
				t.Errorf("%q: line %d is missing", start, i)
				break
			}
		}
	}
	long := strings.Repeat("漢字かな", 50) + "\n"
	text := strings.Repeat(long, 3*maxParagraph/len(long))
	got := Plain(text, 80)
	if a, b := strings.Count(got, "漢"), strings.Count(text, "漢"); a != b {
		t.Errorf("%d of %d characters are shown", a, b)
	}
}

// TestNoteAfterLimit has a link to a note where links are not made any more.
func TestNoteAfterLimit(t *testing.T) {
	got := Plain(strings.Repeat("`a` ", maxInlines+10)+"[^1] ![^1]\n\n[^1]: IMPORTANT\n", 80)
	if strings.Count(got, "IMPORTANT") != 1 {
		t.Error("the note is not shown once")
	}
}

// TestHostileMemory looks at files that are one huge block. Not parallel, so
// that nothing else is counted.
func TestHostileMemory(t *testing.T) {
	if testspeed.Slower > 1 {
		t.Skip("the race detector takes memory too")
	}
	const size = 2 << 20
	for _, unit := range []string{"\"'", ": b\n", "> ", "a\n", "a\n: b\n", "`a` ", "$a$ ", "> *a*\n>\n", "> - a\n", "> # a\n", "<b>", "|a|b|\n", "http://a.bc ", "[^x] "} {
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		mustRender(t, strings.Repeat(unit, size/len(unit))+"\n\n[^x]: note\n", 80, nil)
		runtime.ReadMemStats(&after)
		// The system memory never shrinks, so a later one can only look too good.
		got := int64(after.Sys-before.Sys) >> 20
		t.Logf("%q: %d MB more", unit, got)
		if got > 300 {
			t.Errorf("%q takes %d MB", unit, got)
		}
	}
}
