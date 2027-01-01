package preview

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/picture"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// pictureView shows src next to image files of 200×100 pixels, which take 20×5
// cells, except tall.png, which has 100×2000.
func pictureView(t *testing.T, src string, width, height int) *Preview {
	t.Helper()
	dir := t.TempDir()
	for _, name := range strings.Fields("a.png b.png c.png tall.png") {
		m := image.NewRGBA(image.Rect(0, 0, 200, 100))
		if name == "tall.png" {
			m = image.NewRGBA(image.Rect(0, 0, 100, 2000))
		}
		f, err := os.Create(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		png.Encode(f, m)
		f.Close()
	}
	p := New(term.NewTheme())
	p.SetSize(width, height)
	pics := &picture.Source{Store: picture.NewStore(), Dir: dir, Width: 800, Height: 400, CellWidth: 10, CellHeight: 20, Rows: 20}
	d, err := Render(context.Background(), src, Options{Width: p.ContentWidth(), Theme: term.NewTheme(), Pictures: pics}, nil)
	if err != nil {
		t.Fatal(err)
	}
	p.SetDocument(d)
	return p
}

func loadAll(t *testing.T, p *Preview) {
	t.Helper()
	for n := 0; ; n++ {
		load := p.Wanted()
		if load == nil {
			return
		}
		if n > 100 {
			t.Fatal("loading never ends")
		}
		load()
		p.PicturesChanged()
	}
}

func viewLines(p *Preview) []string { return strings.Split(ansi.Strip(p.View()), "\n") }

func find(t *testing.T, p *Preview, s string) (x, y int) {
	t.Helper()
	for y, l := range viewLines(p) {
		if i := strings.Index(l, s); i >= 0 {
			return ansi.StringWidth(l[:i]), y
		}
	}
	t.Fatalf("%q is not shown:\n%s", s, strings.Join(viewLines(p), "\n"))
	return 0, 0
}

func TestPictures(t *testing.T) {
	src := "# T\n\n![first](a.png)\n\ntext ![inline](b.png) more\n\n- item\n\n  ![nested](b.png)\n\n> ![quoted](c.png)\n\n" +
		"[![linked](a.png)](https://x.y)\n\n![web](https://a.b/c.png) ![gone](no.png)\n"
	p := pictureView(t, src, 120, 50)
	if s := strings.Join(viewLines(p), "\n"); !strings.Contains(s, "[image: first] (a.png)") || len(p.Pictures(0, 0)) != 0 {
		t.Fatalf("before loading:\n%s", s)
	}
	loadAll(t, p)
	images := p.Pictures(3, 7)
	if len(images) != 4 {
		t.Fatalf("%d pictures", len(images))
	}
	for i, alt := range []string{"first", "nested", "quoted", "linked"} {
		x, y := find(t, p, alt)
		im := images[i]
		if im.X != 3+x || im.Y+im.Height != 7+y || im.Width != 20 || im.Height != 5 {
			t.Errorf("%s: picture at %d,%d size %d×%d, its text at %d,%d", alt, im.X-3, im.Y-7, im.Width, im.Height, x, y)
		}
		if *im.Clip != image.Rect(3, 7, 122, 57) {
			t.Errorf("clip %v", im.Clip)
		}
	}
	find(t, p, "text [image: inline] (b.png) more")
	find(t, p, "linked (https://x.y)")
	find(t, p, "[image: web] (https://a.b/c.png) [image: gone] (no.png) not shown: not found")
	x, y := find(t, p, "linked")
	if got := opened(p.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})); got != "https://x.y" {
		t.Errorf("the link under the picture opened %q", got)
	}
}

// What is being read must not move when pictures above it arrive.
func TestPicturesKeepPlace(t *testing.T) {
	src := strings.Repeat("![a](a.png)\n\n", 3) + "here\n\n" + strings.Repeat("word\n\n![b](b.png)\n\n", 30)
	p := pictureView(t, src, 80, 12)
	p.ScrollToLine(6)
	loadAll(t, p)
	if _, y := find(t, p, "here"); y != 0 {
		t.Fatalf("the line asked for is in row %d", y)
	}
	press(p, "down", "up")
	for range 20 {
		press(p, "pgdown")
		top := strings.TrimSpace(viewLines(p)[0])
		line := p.TopLine()
		loadAll(t, p)
		if p.TopLine() != line || top != "" && !strings.Contains(top, "image") && strings.TrimSpace(viewLines(p)[0]) != top {
			t.Fatalf("moved from %q (line %d) to %q (line %d)", top, line, viewLines(p)[0], p.TopLine())
		}
	}
}

func TestTallPictureScrolls(t *testing.T) {
	p := pictureView(t, "![x](tall.png)\n\nend\n", 40, 6)
	loadAll(t, p)
	for y := range 10 {
		im := p.Pictures(0, 0)
		if len(im) != 1 || im[0].Y != -y || im[0].Height != 20 {
			t.Fatalf("after %d rows: %+v", y, im)
		}
		press(p, "down")
	}
	press(p, "end")
	find(t, p, "end")
}

func TestPicturesAnySize(t *testing.T) {
	parts := []string{"![a](a.png)", "- ![b](b.png)", "> - ![t](tall.png)", "text", "\n", "![x](nope.png)\n![c](c.png)", "[![l](c.png)](u)", "1. x\n\n   ![](a.png)", "| a |\n|-|\n| ![i](a.png) |", "[^1]\n\n[^1]: ![n](a.png)\n"}
	rng := rand.New(rand.NewPCG(5, 5))
	for range 60 {
		var b strings.Builder
		for range rng.IntN(12) {
			b.WriteString(parts[rng.IntN(len(parts))] + "\n\n")
		}
		w, h := rng.IntN(60), 1+rng.IntN(20)
		p := pictureView(t, b.String(), w, h)
		for range 12 {
			if load := p.Wanted(); load != nil {
				load()
				p.PicturesChanged()
			}
			press(p, []string{"down", "pgdown", "up", "end", "tab", "home"}[rng.IntN(6)])
			ls := strings.Split(p.View(), "\n")
			for _, l := range ls {
				if ansi.StringWidth(l) != w {
					t.Fatalf("%dx%d: a row takes %d cells", w, h, ansi.StringWidth(l))
				}
			}
			for _, im := range p.Pictures(0, 0) {
				if im.X < 0 || im.X+im.Width > w-1 || im.Y >= h || im.Y+im.Height <= 0 {
					t.Fatalf("%dx%d: picture outside: %+v", w, h, im)
				}
			}
		}
	}
}

func TestPlainKeepsImageText(t *testing.T) {
	if s := Plain("![alt](a.png)", 80); s != "[image: alt] (a.png)" {
		t.Fatalf("%q", s)
	}
}

func TestMathRows(t *testing.T) {
	for src, want := range map[string]string{
		`x = \frac{-b \pm \sqrt{b^2-4ac}}{2a}`: "" +
			"     -b ± √(b² - 4ac) \n" +
			"x =  ──────────────── \n" +
			"            2a        ",
		`\sum_{i=1}^{n} i^2`: "  n     \n  ∑   i²\ni = 1   ",
		`\int_0^\infty f\,dx`: "" +
			"⌠∞     \n│  f dx\n⌡0     ",
		`A = \begin{pmatrix} a & b \\ c & d \end{pmatrix}^T`: "A = ⎛a  b⎞ᵀ\n    ⎝c  d⎠ ",
		`f = \begin{cases} x & x > 0 \\ 0 & \text{else} \end{cases}`: "" +
			"    ⎧ x  x > 0\nf = ⎨         \n    ⎩ 0  else ",
		`\left(\frac{a}{b}\right)^2`:                        "⎛ a ⎞²\n⎜ ─ ⎟ \n⎝ b ⎠ ",
		`\frac{a}{b}^2`:                                     "⎛ a ⎞²\n⎜ ─ ⎟ \n⎝ b ⎠ ",
		`\begin{aligned} a &= b \\ &= -c \end{aligned}`:     "a = b \n  = -c",
		`\sqrt{\frac{1}{x}}`:                                " ┌────\n │  1 \n │  ─ \n√│  x ",
		`\left. x \right|_0^1`:                              "x|₀¹",
		`a \\[2pt] b`:                                       "a\nb",
		`\binom{n}{k}`:                                      "⎛n⎞\n⎜ ⎟\n⎝k⎠",
		`\begin{array}{lr} aa & b \\ c & dd \\ \end{array}`: "aa   b\nc   dd",
		`\text{漢} + \frac{a}{漢}`:                            "      a  \n漢 +  ── \n      漢 ",
		`x^{\frac{1}{2}}`:                                   "x^(1/2)",
		`\lim_{x \to 0} y`:                                  " lim  y\nx → 0  ",
		`2\sqrt[5]{\frac{a}{b}}`:                            " ⁵┌────\n  │  a \n2 │  ─ \n √│  b ",
		`2\sqrt[5]{x}`:                                      " ⁵┌──\n2√│ x",
		`a \\limits b`:                                      "   a   \nlimitsb",
		`a \\* b`:                                           "a\nb",
		`a \\[-0.5in] b`:                                    "a\nb",
		`\left. a+b \right.^2`:                              "(a + b)²",
	} {
		b, ok := mathRows(src)
		if got := strings.Join(b.rows, "\n"); !ok || got != want {
			t.Errorf("%s: %v\n%s\nwant\n%s", src, ok, got, want)
		}
		for _, r := range b.rows {
			if textWidth(r) != b.w {
				t.Errorf("%s: row %q is not %d cells", src, r, b.w)
			}
		}
	}
	for _, src := range []string{
		`a \\[x] b`, `a \\[2] b`, ``, `a & b`, `\begin{matrix} a`, `\begin{matrix} a \end{pmatrix}`, `\begin{foo} a \end{foo}`, `\left( a`, `a \right)`,
		`\left( a \right`, `\end{matrix}`, `\left x y \right)`, `\frac{}{a}`, `\hat{\frac{a}{b}}`, `\sum_1_2`, `\begin{array}{l|r} a \end{array}`,
		"\U000F0000", `\text{` + "\U000F0001" + `}`, `x^{\begin{matrix} a \end{matrix}}`, `{ \right) }`, `a } b`, `\sqrt[n+]{\foo}`,
		strings.Repeat(`\frac{a}{`, 60) + "b" + strings.Repeat("}", 60), "a\x1b[31m", "\xff",
		`\begin{matrix}` + strings.Repeat("a&", 40) + `\end{matrix}`, `\begin{matrix}` + strings.Repeat(`a\\`, 100) + `\end{matrix}`,
	} {
		if b, ok := mathRows(src); ok {
			t.Errorf("%.40q was drawn as\n%s", src, strings.Join(b.rows, "\n"))
		}
	}
}

// Whatever the source, the drawing is a clean rectangle and ends in time.
func TestMathRowsRandom(t *testing.T) {
	parts := strings.Split(`\frac|\sqrt|\sqrt[n]|{|}|{|}|^|_|a|12|+|-|=|\sum|\int|\lim|\left(|\right)|\left.|\right|\begin{matrix}|\end{matrix}|\begin{cases}|\end{cases}|\begin{aligned}|\end{aligned}|&|\\|\binom| |\text{x y}|\hat|\left\{|\right\}|'|(|)|\alpha|漢|\limits|,`, "|")
	rng := rand.New(rand.NewPCG(8, 8))
	drawn := 0
	for range rounds(60000, 2000000) {
		var b strings.Builder
		for range 1 + rng.IntN(14) {
			b.WriteString(parts[rng.IntN(len(parts))])
		}
		out, ok := mathRows(b.String())
		if !ok {
			continue
		}
		drawn++
		if len(out.rows) == 0 || out.base < 0 || out.base >= len(out.rows) {
			t.Fatalf("%s: %d rows, base %d", b.String(), len(out.rows), out.base)
		}
		for _, r := range out.rows {
			if textWidth(r) != out.w || hasBox(r) {
				t.Fatalf("%s: row %q, width %d", b.String(), r, out.w)
			}
		}
	}
	if drawn < 1000 {
		t.Fatalf("only %d were drawn", drawn)
	}
}

func TestMathBlockInDocument(t *testing.T) {
	src := "before\n\n$$\n\\frac{a}{b}\n$$\n\nafter\n"
	if got := Plain(src, 40); got != "before\n\n     a\n     ─\n     b\n\nafter" {
		t.Errorf("%q", got)
	}
	// Too wide to draw: one row, or the source.
	wide := `$$\frac{aaaaaaaaaaaaaaaaaaaaaaaa}{b} + \frac{c}{d}$$`
	if got := Plain(wide, 24); strings.Contains(got, "─") || !strings.Contains(got, "/b") {
		t.Errorf("%q", got)
	}
	if got := Plain("$$\\begin{matrix}a&b\\end{foo}$$", 60); !strings.Contains(got, `\begin{matrix}`) {
		t.Errorf("%q", got)
	}
	p := newView(t, fmt.Sprintf("x\n\n%s", src), 40, 12)
	n := 0
	for _, l := range viewLines(p) {
		if strings.HasPrefix(strings.TrimSpace(l), "5 ") {
			n++
		}
	}
	if n != 1 {
		t.Errorf("line 5 is numbered %d times", n)
	}
}

// A power behind a big bracket that is open on the right belongs to all of it.
func TestMathPowerOfOpenBracket(t *testing.T) {
	for _, src := range []string{`\left.\frac{a}{b}\right.^2`, `\begin{cases} a \\ b \end{cases}^2`} {
		b, ok := mathRows(src)
		if s := strings.Join(b.rows, "\n"); !ok || !strings.Contains(b.rows[0], "⎞²") {
			t.Errorf("%s: %v\n%s", src, ok, s)
		}
	}
}

// drawn lists the pictures as x,y width×height.
func drawn(p *Preview) string {
	var out []string
	for _, im := range p.Pictures(0, 0) {
		out = append(out, fmt.Sprintf("%d,%d %d×%d", im.X, im.Y, im.Width, im.Height))
	}
	return strings.Join(out, "; ")
}

func TestPicturesInTable(t *testing.T) {
	src := "| One | Two |\n|---|--:|\n| ![first](a.png) | [![second](b.png)](https://x.y) |\n| text | ![gone](no.png) |\n\nend\n"
	p := pictureView(t, src, 80, 40)
	loadAll(t, p)
	x1, y1 := find(t, p, "first")
	x2, y2 := find(t, p, "second (https://x.y)")
	if y1 != y2 || x2 <= x1 {
		t.Fatalf("the words are at %d,%d and %d,%d", x1, y1, x2, y2)
	}
	images := p.Pictures(0, 0)
	if len(images) != 2 || images[0].X != x1 || images[0].Y+images[0].Height != y1 || images[0].Width != 20 ||
		images[1].Y != images[0].Y || images[1].Width != 20 {
		t.Fatalf("%s\n%s", drawn(p), strings.Join(viewLines(p), "\n"))
	}
	// The second column is aligned to the right.
	if end := x2 + len("second (https://x.y)"); images[1].X+images[1].Width > end+10 || images[1].X <= x1+20 {
		t.Errorf("second picture at %d, its words end at %d", images[1].X, end)
	}
	find(t, p, "[image: gone] (no.png) not shown: not found")

	// Inside other blocks, which move the whole table.
	for _, in := range []string{"- ", "> ", "> 1. "} {
		rest := strings.Map(func(r rune) rune {
			if r == '>' {
				return r
			}
			return ' '
		}, in)
		p = pictureView(t, in+strings.ReplaceAll(strings.TrimRight(src[:strings.Index(src, "\n\nend")], "\n"), "\n", "\n"+rest)+"\n", 100, 40)
		loadAll(t, p)
		x, y := find(t, p, "first")
		if im := p.Pictures(0, 0); len(im) != 2 || im[0].X != x || im[0].Y+im[0].Height != y {
			t.Errorf("in %q: words at %d,%d, %s", in, x, y, drawn(p))
		}
	}
}

// Without enough room, a number stands for each picture, and the pictures come
// below the table.
func TestPicturesBelowTable(t *testing.T) {
	row := "| ![a one](a.png) | ![b two](b.png) | ![c three](c.png) |\n"
	for width, list := range map[int]bool{50: false, 12: true} {
		p := pictureView(t, "| A | B | C |\n|---|---|---|\n"+row+"\nend\n", width, 60)
		loadAll(t, p)
		lines := strings.Join(viewLines(p), "\n")
		if !list {
			_, y := find(t, p, "[1] │ [2] │ [3]")
			_, first := find(t, p, "[1] a one")
			if first <= y {
				t.Fatalf("not below the table:\n%s", lines)
			}
			find(t, p, "[3] c three")
		} else if !strings.Contains(lines, "B: [2]") {
			t.Fatalf("no list:\n%s", lines)
		}
		images := p.Pictures(0, 0)
		if len(images) != 3 {
			t.Fatalf("width %d: %s\n%s", width, drawn(p), lines)
		}
		for i := 1; i < 3; i++ {
			if images[i].Y < images[i-1].Y+images[i-1].Height {
				t.Errorf("width %d: pictures overlap: %s", width, drawn(p))
			}
		}
	}
}

func TestManyPicturesInTable(t *testing.T) {
	src := "| A |\n|---|\n" + strings.Repeat("| ![x](a.png) |\n", 3*maxTablePics)
	p := pictureView(t, src, 60, 2000)
	loadAll(t, p)
	if n := len(p.Pictures(0, 0)); n != maxTablePics {
		t.Fatalf("%d pictures", n)
	}
	find(t, p, "[image: x] (a.png)")
}

func TestBadges(t *testing.T) {
	const long = "https://img.shields.io/badge/works-offline-000000?logo=go&style=flat"
	for src, want := range map[string]string{
		"[![go](" + long + ")](https://go.dev)":                                              "[image: go] (https://go.dev)",
		"[![ci](" + long + ")](https://github.com/someone/project/actions/workflows/ci.yml)": "[image: ci] (https://github.com/…)",
		"![alone](" + long + ")":                                                             "[image: alone] (https://img.shields.io/…)",
		"[![](" + long + ")](https://go.dev)":                                                "[image: ] (https://img.shields.io/…) (https://go.dev)",
		"[![x](" + long + ")](https://good.com@evil.com/aaaaaaaaaaaaaaaaaaaaaaaaaaaa)":       "[image: x] (https://good.com@evil.com/aaaaaaaaaaaaaaaaaaaaaaaaaaaa)",
		"[words](https://github.com/someone/project/actions/workflows/ci.yml)":               "words (https://github.com/someone/project/actions/workflows/ci.yml)",
		"[![x](" + long + ")](https://github.com?aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa)": "[image: x] (https://github.com/…)",
	} {
		p := pictureView(t, src, 120, 5)
		if got := strings.TrimSpace(strings.Trim(viewLines(p)[0], "1 █│")); !strings.HasPrefix(got, want) {
			t.Errorf("%s\n got %s\nwant %s", src, got, want)
		}
		if s := Plain(src, 300); strings.Contains(s, "…") {
			t.Errorf("shortened in plain text: %s", s)
		}
	}
}
