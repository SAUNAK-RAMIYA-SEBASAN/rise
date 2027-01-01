package editor

import (
	"bytes"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

func aligned(text string, line, col int) (string, *Editor, bool) {
	e := New(text, term.NewTheme())
	e.SetSize(60, 20)
	e.Place(Position{line, col}, 0)
	ok := e.AlignTable()
	return e.Text(), e, ok
}

func TestAlignTable(t *testing.T) {
	for _, tt := range []struct{ name, in, want string }{
		{"tag first", "a|b\n-|-\n<b>x</b>|1\n<kbd>K</kbd>|2", "| a            | b   |\n| ------------ | --- |\n| <b>x</b>     | 1   |\n| <kbd>K</kbd> | 2   |"},
		{"plain", "a|bb\n-|-\nccccc|d", "| a     | bb  |\n| ----- | --- |\n| ccccc | d   |"},
		{"alignment", "|a|b|c|\n|:-|-:|:-:|\n|1|2|3|\n|long1|long2|long3|",
			"| a     |     b |   c   |\n| :---- | ----: | :---: |\n| 1     |     2 |   3   |\n| long1 | long2 | long3 |"},
		{"wide letters", "|名前|b|\n|-|-|\n|a|👩‍💻|", "| 名前 | b   |\n| ---- | --- |\n| a    | 👩‍💻  |"},
		{"escaped bar", "|a\\|b|c|\n|-|-|\n", "| a\\|b | c   |\n| ---- | --- |\n"},
		{"missing and extra cells", "|a|b|\n|-|-|\n|1|\n|1|2|3|", "| a   | b   |\n| --- | --- |\n| 1   |     |\n| 1   | 2   | 3 |"},
		{"line endings", "|a|b|\r\n|-|-|\n|1|2|\r\n", "| a   | b   |\r\n| --- | --- |\n| 1   | 2   |\r\n"},
		{"in a quote", "> |a|b|\n> |-|-|\n> |1|2|", "> | a   | b   |\n> | --- | --- |\n> | 1   | 2   |"},
		{"in a list", "- |a|b|\n  |-|-|\n  |1|2|", "- | a   | b   |\n  | --- | --- |\n  | 1   | 2   |"},
		{"text around it", "x | y\n\n|a|b|\n|-|-|\n|1|2|\n\nz | z", "x | y\n\n| a   | b   |\n| --- | --- |\n| 1   | 2   |\n\nz | z"},
	} {
		line := 0
		if strings.HasPrefix(tt.in, "x") {
			line = 4
		}
		got, e, ok := aligned(tt.in, line, 1)
		if !ok || got != tt.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", tt.name, ok, got, tt.want)
		}
		if v := e.Version(); !e.AlignTable() || e.Version() != v {
			t.Errorf("%s: aligning twice changes the text", tt.name)
		}
		if e.Undo(); e.Text() != tt.in {
			t.Errorf("%s: undo gives %q", tt.name, e.Text())
		}
	}
	for _, in := range []string{"", "a | b", "```\n|a|b|\n|-|-|\n```", "---\n|a|b|\n|-|-|\n---\n", "|a|\n|-|-|",
		"|a|b|\n|-|-|\n|" + strings.Repeat("x", 15000) + "|b|" + strings.Repeat("\n|a|b|", 1000)} {
		if got, _, ok := aligned(in, 1, 0); ok || got != in {
			t.Errorf("%.40q was aligned to %.80q", in, got)
		}
	}
}

func TestAlignTableCaret(t *testing.T) {
	_, e, _ := aligned("|a|b|\n|-|-|\n|one|two|", 2, 6) // before the w
	if at := e.Position(); at != (Position{2, 9}) {
		t.Errorf("the caret is at %v", at)
	}
}

// TestAlignTableMeaning checks that the table stays the same for a reader.
func TestAlignTableMeaning(t *testing.T) {
	md := goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote, extension.DefinitionList))
	empty := regexp.MustCompile(`\s*<t[dh][^>]*></t[dh]>`)
	html := func(s string) string {
		var b bytes.Buffer
		if err := md.Convert([]byte("see [^1] [^2]\n\n"+s), &b); err != nil {
			t.Fatal(err)
		}
		return empty.ReplaceAllString(b.String(), "")
	}
	rng := rand.New(rand.NewPCG(1, 2))
	parts := []string{"|", "|", "|", "a", " ", "\\", "\\|", "`", "x|y", "**", "名", "-", ":", "\t", "[a](b)", "$"}
	blocks := []string{"<div class=\"x|y\">", "> ", "[^2]: ", ": ", "1. ", "2. ", "- ", "# ", "    ", "<b>", "<b>x</b>", "</i>", "<BR>", "<b", "<pre>", "<b><", "</p>", "<!-- ", "$$ ", "> > "}
	done := 0
	for range 20000 {
		row := func() string {
			var b strings.Builder
			for range rng.IntN(9) {
				b.WriteString(parts[rng.IntN(len(parts))])
			}
			return b.String()
		}
		box := rng.IntN(6)
		src := []string{"", "> ", "- ", "[^1]: ", "> - ", "- > "}[box]
		rest := []string{"", "> ", "  ", "    ", ">   ", "  > "}[box]
		src += "|" + row() + "|\n" + rest + []string{"|-|", "|-|:-:|", "|-|-|-:|"}[rng.IntN(3)]
		for range rng.IntN(4) {
			start := ""
			if rng.IntN(3) == 0 {
				start = blocks[rng.IntN(len(blocks))]
			}
			if rng.IntN(5) == 0 { // out of the box, and maybe into another one
				src += "\n" + start + row()
				continue
			}
			src += "\n" + rest + start + row()
		}
		got, _, ok := aligned(src, rng.IntN(3), 0)
		if !ok {
			continue
		}
		done++
		if a, b := html(src), html(got); a != b {
			t.Fatalf("%q became %q\n%s\n%s", src, got, a, b)
		}
	}
	if done < 2000 {
		t.Errorf("only %d tables", done)
	}
}

// TestAlignTableBelowText has rows that the reader sees as part of one table,
// though a line between them cannot be aligned.
func TestAlignTableBelowText(t *testing.T) {
	for _, between := range []string{"foo", "a\\|b", "|" + strings.Repeat("x", maxTableLine) + "|", strings.Repeat("|1|2|\n", maxTableRows) + "|1|2|"} {
		in := "|a|b|\n|-|-|\n|1|2|\n" + between + "\n|x|y|\n|-|-|\n|3|4|"
		if got, _, ok := aligned(in, strings.Count(in, "\n"), 0); ok || got != in {
			t.Errorf("after %.20q a row was taken for the line below a header", between)
		}
	}
	if _, _, ok := aligned("<a href=\"x\">N</a>|B\n|-|-|\n|-|-|\n|1|2|", 3, 0); ok {
		t.Error("a row was taken for the header")
	}
	if _, _, ok := aligned("text\nmore\n|a|b|\n|-|-|\n|3|4|", 4, 0); !ok {
		t.Error("a table below text is not aligned")
	}
	if _, _, ok := aligned("|a|b|\n|-|-|\n# H\n|a|b|\n|-|-|\n|3|4|", 5, 0); !ok {
		t.Error("a table below a heading is not aligned")
	}
	wide := strings.Repeat("|", 900) + "\n"
	if _, _, ok := aligned(wide+strings.Repeat("|-", 899)+"|\n"+strings.Repeat(wide, 4000), 0, 0); ok {
		t.Error("the file got too large to save")
	}
}

// TestOpenHostileLine lays out one very long line, which happens in Update.
func TestOpenHostileLine(t *testing.T) {
	if testspeed.Slower > 1 {
		t.Skip("takes minutes with the race detector")
	}
	for _, unit := range []string{"\r", "\t", "a", "\x1b[31m", "\u009b", "\u0301", "漢", "é", "👩\u200d"} {
		e := New(strings.Repeat(unit, 10<<20/len(unit)), term.NewTheme())
		start := time.Now()
		e.SetSize(80, 24)
		e.View()
		took := time.Since(start)
		t.Logf("%q: %v", unit, took)
		if took > 10*time.Second {
			t.Errorf("%q takes %v", unit, took)
		}
	}
}

func TestToggleTask(t *testing.T) {
	e := New("- [ ] a\n- [X] b", term.NewTheme())
	e.SetSize(40, 5)
	e.Place(Position{1, 3}, 0)
	if !e.ToggleTask(2) || !e.ToggleTask(10) || e.Text() != "- [x] a\n- [ ] b" || e.Position() != (Position{1, 3}) {
		t.Fatalf("%q at %v", e.Text(), e.Position())
	}
	for _, off := range []int{-1, 0, 3, 13, 99} {
		if e.ToggleTask(off) {
			t.Errorf("a box at %d", off)
		}
	}
	if e.Undo(); e.Text() != "- [x] a\n- [X] b" {
		t.Errorf("undo gives %q", e.Text())
	}
}
