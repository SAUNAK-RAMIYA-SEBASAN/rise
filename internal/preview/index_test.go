package preview

import (
	"context"
	"fmt"
	"math/rand"
	"strings"
	"testing"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// renderWith cuts the text into parts of about target bytes.
func renderWith(t testing.TB, src string, width, target int) *Document {
	t.Helper()
	d, err := render(context.Background(), src, Options{Width: width, Theme: term.NewTheme()}, nil, target, nil)
	if err != nil {
		t.Fatalf("%v in %q", err, src)
	}
	return d
}

// full returns everything about a document that can be seen: text, lines,
// positions, line numbers and links.
func full(d *flatDoc) string {
	var b strings.Builder
	for y := range d.rows {
		blk, r := d.row(y)
		if r == nil || len(r.spans) == 0 && !r.num { // the row between two items may be either
			fmt.Fprintf(&b, "%d\n", d.lineAt(y))
			continue
		}
		fmt.Fprintf(&b, "%d %v %d %s\n", d.lineAt(y), r.num, blk.left, r.text())
	}
	for _, p := range d.blocks {
		for _, l := range p.links {
			fmt.Fprintf(&b, "%s at %d\n", l.url, p.top+int(l.row))
		}
	}
	return b.String()
}

// pieces are lines that change the meaning of the lines around them.
var pieces = []string{
	"", "", "", "", "text", "more text", "    indented", "  two in", "\ttab", "# head", "#", "===", "---", "***",
	"- a", "- b", "- bb\n- cc\n- dd", "2. x\n3. y\n4. z", "- [x] v\n- [ ] w\n- [x]", "-", "- [ ] c", " - d", "  - e", "    - f", "* g", "+ h", "- - i", "- # j", "-     k", "- ```",
	"1. a", "2. b", "7) c", "10. d", "   3. e", "> q", ">", "> - r", "> > s", ">     t", "```", "~~~", "```go", "  ```",
	"$$", "$$x$$", "> $$", "| a | b |", "|---|---|", "|:-:|", "| c |", "-|-", "a | b", ": def", ":   def", "    : def",
	"t\n: d\n\nu\nv\n: e\n: f\n\nw\n\n: g", "t\n: d\n\nu\n: d", "- [r]: /x\n  text\n- b",
	"[r]: /x", "[r]: /y 'title'", "[s]:", "/z", "'title'", "    [t]: /t", "see [r] and [s]", "[t][r] [^1]",
	"[^1]: note", "[^5]: # n", "z[^5]", "[^2]: other [^1]", "    in note", "- [^3]: item note", "> [^4]: quote note", "a[^2] b[^3] c[^4]",
	"<div>", "</div>", "<!-- x", "-->", "<b>", "a  ", "a\\", "`code", "*em", "**", "http://x.y", "\u4e2d", "a | [^1]",
}

// TestPartsMatchWhole is the promise that index.go makes: a part looks the
// same as it does in the whole file, wherever the file is cut.
func TestPartsMatchWhole(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewSource(1))
	bad := 0
	for range rounds(1000, 60000) {
		var in []string
		for range 2 + rnd.Intn(14) {
			in = append(in, pieces[rnd.Intn(len(pieces))])
		}
		src := strings.Join(in, "\n")
		whole := renderWith(t, src, 30, 1<<30)
		all := flat(whole)
		want, last := full(all), -1
		for y := range all.rows {
			if _, r := all.row(y); r != nil && r.num {
				if line := all.lineAt(y); line <= last || line > strings.Count(src, "\n") {
					t.Fatalf("%q: row %d has number %d after %d", src, y, line, last)
				} else {
					last = line
				}
			}
		}
		for _, target := range []int{1, 20} {
			if got := full(flat(renderWith(t, src, 30, target))); got != want {
				t.Errorf("%q cut at %d:\n%s\nwhole:\n%s", src, target, got, want)
				if bad++; bad > 3 {
					t.FailNow()
				}
			}
		}
	}
}
