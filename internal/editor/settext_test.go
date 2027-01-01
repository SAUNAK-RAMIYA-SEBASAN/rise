package editor

import (
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

func TestSetText(t *testing.T) {
	rng := rand.New(rand.NewPCG(7, 7))
	parts := []string{"a", "b", "\n", "\r\n", "\r", "漢", "👩\u200d💻", "e\u0301", "\u200d", "- x\n", "```\n"}
	random := func() string {
		var b strings.Builder
		for range rng.IntN(12) {
			b.WriteString(parts[rng.IntN(len(parts))])
		}
		return b.String()
	}
	for range 3000 {
		a := random()
		b := random()
		if rng.IntN(2) == 0 { // mostly the same
			b = a + b
		}
		e := New(a, term.NewTheme())
		e.SetSize(20, 5)
		e.GoTo(rng.IntN(6))
		v := e.Version()
		e.SetText(b)
		if e.Text() != b || (e.Version() == v) != (a == b) || e.Dirty() != (a != b) {
			t.Fatalf("%q to %q gave %q", a, b, e.Text())
		}
		e.View()
		if a != b {
			e.m.undo()
			if e.Text() != a || e.Dirty() {
				t.Fatalf("undo from %q gave %q, not %q", b, e.Text(), a)
			}
			e.m.redo()
			if e.Text() != b {
				t.Fatalf("redo gave %q, not %q", e.Text(), b)
			}
		}
	}
}

func TestSetTextKeepsPlace(t *testing.T) {
	lines := strings.Repeat("line\n", 100)
	e := New(lines, term.NewTheme())
	e.SetSize(40, 10)
	e.GoTo(60)
	top := e.TopLine()
	e.SetText("new\nnew\n" + lines)
	if e.Position().Line != 62 || e.TopLine() != top+2 {
		t.Fatalf("caret on line %d, top %d (was %d)", e.Position().Line, e.TopLine(), top)
	}
	e.SetText("")
	if e.Position().Line != 0 || e.Text() != "" {
		t.Fatal("cannot empty the text")
	}
}
