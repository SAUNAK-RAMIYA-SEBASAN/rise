package preview

import (
	"context"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// Tests run side by side, so the real limit would make them unreliable.
func init() { lexLimit = 20 * time.Second }

func colorView(t testing.TB, src string, width, height int) *Preview {
	t.Helper()
	p := New(term.NewTheme())
	p.SetSize(width, height)
	d, err := Render(context.Background(), src, Options{Width: p.ContentWidth(), Theme: term.NewTheme(), Highlight: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.SetDocument(d)
	return p
}

func TestCodeColors(t *testing.T) {
	th := term.NewTheme()
	code := "func f(a int) string {\n\treturn \"x\" // why\n}"
	view := colorView(t, "```go\n"+code+"\n```\n\n- in\n\n  > ```py\n  > x = 12\n  > ```", 60, 20).View()
	for _, want := range []string{
		th.Keyword.Render("func"), th.Function.Render("f"), th.Type.Render("int"), th.Keyword.Render("return"),
		th.String.Render(`"x"`), th.Comment.Render("// why"), th.Number.Render("12"),
	} {
		if !strings.Contains(view, want) {
			t.Errorf("%q is missing in\n%q", want, view)
		}
	}
	// These stay in one color.
	for _, src := range []string{
		"```\nx = 12\n```", "```nope\nx = 12\n```", "```mermaid\ngraph TD\n```", "    x = 12",
		"```go\n" + strings.Repeat("x = 12\n", maxLexed/7+1) + "```", "<b>12</b>", "$$\n12\n$$",
	} {
		if a, b := colorView(t, src, 60, 20).View(), newView(t, src, 60, 20).View(); a != b {
			t.Errorf("%.30q has colors", src)
		}
	}
	// Labels as they are written in real files.
	for label, want := range map[string]string{
		"go": "go", "Go": "go", "rust,ignore": "rust", "{.python}": "python", "yml": "yaml", "c++": "c++", "cs": "csharp",
		"": "", "mermaid": "", "Mermaid": "", "no such": "", "../x": "", "*": "",
	} {
		if got := language(label); got != want {
			t.Errorf("language(%q) = %q, want %q", label, got, want)
		}
	}
	for from, to := range otherNames {
		if languages()[from] || !languages()[to] {
			t.Errorf("%q does not need the other name %q", from, to)
		}
	}
}

// TestColorsKeepText compares screens with and without color. Only the escape
// codes may differ, whatever is in the code.
func TestColorsKeepText(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewSource(3))
	bits := []string{
		"func f() {", "\t\treturn 1", "\"open", "'c'", "// note", "/* a", "*/", "日本語 = \"中文\"", "👩‍💻 = 1", "e\u0301x", "\"\u0301\"",
		"\x1b[31mred", "a\x00b\u009bc", "\xff\xfe", "\r", "", "", "<b a='1'>", "- k: v", "@@ -1 +1 @@", "+added", "#!/bin/sh", "{\"a\": [1, null]}",
		"x := `raw", strings.Repeat("long word ", 12), strings.Repeat("中", 40), "\u202eabc", "```x", "$x = @{", "end.",
	}
	langs := []string{"go", "py", "js", "html", "json", "yaml", "bash", "diff", "c", "markdown", "http", "php", "sql", "makefile"}
	colored := 0
	n := rounds(250, 10000)
	for range n {
		var b strings.Builder
		for range 1 + rnd.Intn(2) {
			b.WriteString("~~~" + langs[rnd.Intn(len(langs))] + "\n")
			for range rnd.Intn(8) {
				b.WriteString(bits[rnd.Intn(len(bits))])
				b.WriteString([]string{"\n", "\n", "\r\n", " "}[rnd.Intn(4)])
			}
			b.WriteString("\n~~~\n\n")
		}
		src, width := b.String(), []int{3, 12, 40, 80, 200}[rnd.Intn(5)]
		p, q := colorView(t, src, width, 30), newView(t, src, width, 30)
		a, c := p.View(), q.View()
		if ansi.Strip(a) != ansi.Strip(c) {
			t.Fatalf("%q at %d:\n%s\nwithout color:\n%s", src, width, ansi.Strip(a), ansi.Strip(c))
		}
		if a != c {
			colored++
		}
		checkSize(t, p, width, 30)
	}
	if colored < n/2 {
		t.Errorf("only %d screens had colors", colored)
	}
}

// TestColorsOnlyOnScreen makes sure that no lexer runs before code is seen.
func TestColorsOnlyOnScreen(t *testing.T) {
	src := strings.Repeat("```go\nx := 1\n```\n\ntext\n\n", 2000) + "```go\n" + strings.Repeat("y := 2\n", heavyPart/6) + "```\n"
	p := colorView(t, src, 60, 20)
	if n := len(p.doc.painter.blocks); n != 0 {
		t.Fatalf("%d blocks were colored by Render", n)
	}
	p.View()
	if n := len(p.doc.painter.blocks); n == 0 || n > 5 {
		t.Errorf("%d blocks were colored for one screen", n)
	}
	press(p, "end")
	if !strings.Contains(p.View(), term.NewTheme().Number.Render("2")) {
		t.Error("the large block at the end has no colors")
	}
	// Old blocks are dropped, and those on screen are colored again.
	before := p.View()
	p.doc.painter.spans = keepSpans + 1
	if after := p.View(); after != before || len(p.doc.painter.blocks) != 1 {
		t.Errorf("%d blocks are left, same screen: %v", len(p.doc.painter.blocks), after == before)
	}
}

// TestSlowLexer has a limit that no lexer can meet.
func TestSlowLexer(t *testing.T) {
	old := lexLimit
	defer func() { lexLimit = old }()
	lexLimit = time.Microsecond
	src := strings.Repeat("```py\n"+strings.Repeat("def f(a): return 'x' + g(12) # note\n", 200)+"```\n\n", 4)
	p, q := colorView(t, src, 80, 30), newView(t, src, 80, 30)
	for range 40 {
		if a, b := p.View(), q.View(); ansi.Strip(a) != ansi.Strip(b) {
			t.Fatal("the text changed")
		}
		press(p, "pgdown")
		press(q, "pgdown")
	}
	if p.doc.painter.slow == 0 {
		t.Error("no block was given up")
	}
	// The one that was given up ends by itself, and then others may run.
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, res := lex("go", "x := 1\n", 5*time.Second); res == lexDone {
			break
		} else if time.Now().After(deadline) {
			t.Fatal("the lexer never became free")
		}
		time.Sleep(time.Millisecond)
	}
}

func BenchmarkColors(b *testing.B) {
	line := "def f(a): return 'x' + g(12) # note\n"
	for name, size := range map[string]int{"1KB": 1 << 10, "4KB": 4 << 10, "16KB": 16 << 10} {
		b.Run(name, func(b *testing.B) {
			src := strings.Repeat(line, size/len(line))
			for b.Loop() {
				if _, res := lex("python", src, time.Minute); res != lexDone {
					b.Fatal(res)
				}
			}
		})
	}
}
