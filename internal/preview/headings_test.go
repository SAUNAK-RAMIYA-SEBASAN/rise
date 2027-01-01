package preview

import (
	"context"
	"errors"
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

func headingList(t testing.TB, src string) string {
	t.Helper()
	hs, err := Headings(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, h := range hs {
		out = append(out, fmt.Sprintf("%d:%d %s", h.Line, h.Level, h.Text))
	}
	return strings.Join(out, "\n")
}

func TestHeadings(t *testing.T) {
	for _, tt := range []struct{ name, src, want string }{
		{"empty", "", ""},
		{"none", "text\n\n- item", ""},
		{"levels", "# a\n## b\n### c\n#### d\n##### e\n###### f\n####### g", lines("0:1 a", "1:2 b", "2:3 c", "3:4 d", "4:5 e", "5:6 f")},
		{"underlined", "One\n===\n\nTwo *x*\nmore\n---", lines("0:1 One", "3:2 Two x more")},
		{"line breaks", "a\\\nb  \nc\\\\\nd\\\\\\\ne\n===", `0:1 a b c\ d\ e`},
		{"line breaks, CRLF", "a\\\r\nb\r\n===", "0:1 a b"},
		{"no line breaks", "`a\\\nb` \\\n*c*\\\n===", "0:1 a\\ b c\\"},
		{"the mark itself", "# a⸎ b*\n\n⸎a\\\nb⸎\n===", lines("0:1 a⸎ b*", "2:1 ⸎a\\ b⸎")},
		{"no text", "#\n\n# b", "2:1 b"},
		{"closing marks", "# a #\n# b \\#\n# c#", lines("0:1 a", "1:1 b #", "2:1 c#")},
		{"frontmatter", "---\ntitle: x\n# no\n---\n# yes", "4:1 yes"},
		{"code", "```\n# no\n```\n\n    # no\n\n<!--\n# no\n-->\n\n# yes", "10:1 yes"},
		{"nested", "> # q\n\n- # i\n  - ## j", lines("0:1 q", "2:1 i", "3:2 j")},
		{"CRLF and BOM", "\ufeff# a\r\n\r\nb\r\n===\r\n", lines("0:1 a", "2:1 b")},
		{"markup", "# *a* **b** `c*` [d](/x) ![e](/y) ~~f~~ ==g== &amp; \\* <http://h.i>", "0:1 a b c* d e f g & * http://h.i"},
		{"references", "# [a][r] [b] [c]\n\n[r]: /x\n[b]: /y", "0:1 a b [c]"},
		{"scripts and math", "# H~2~O $x^2$", "0:1 H₂O x²"},
		{"only an image", "# ![](/x)", "0:1 ![](/x)"},
		{"unsafe", "# a\x1b[31mb\u009bc\x00 `\x1b]0;x\x07`", "0:1 a␛[31mb" + safe("\u009b") + "c" + safe("\x00") + " " + safe("\x1b]0;x\x07")},
		{"wide", "# 中文 👩‍💻", "0:1 中文 👩‍💻"},
		{"footnotes", "a[^1]\n\n[^1]: # used\n\n[^2]: # unused\n\n# b[^1]", lines("2:1 used", "6:1 b[1]")},
	} {
		if got := headingList(t, tt.src); got != tt.want {
			t.Errorf("%s: got:\n%s\nwant:\n%s", tt.name, got, tt.want)
		}
	}
}

func safe(s string) string {
	s, _ = safeText(s)
	return s
}

// TestHeadingsMatchPreview compares the lines of headings with those that
// Preview draws as headings, in random documents.
func TestHeadingsMatchPreview(t *testing.T) {
	t.Parallel()
	rnd := rand.New(rand.NewSource(5))
	all := append([]string{"# h", "## *i* `j`", "k\n===", "> # l", "- # m", "[^1]: # n", "[^2]: # o", "  # p", "a[^2]"}, pieces...)
	found := 0
	for range rounds(1000, 40000) {
		var parts []string
		for range 1 + rnd.Intn(10) {
			parts = append(parts, all[rnd.Intn(len(all))])
		}
		src := strings.Join(parts, "\n")
		hs, err := Headings(context.Background(), src)
		if err != nil {
			t.Fatal(err)
		}
		var got, want []int
		for _, h := range hs {
			got = append(got, h.Line)
		}
		for _, b := range mustRender(t, src, 1000, nil).blocks {
			more := false // the row above is the start of a heading with a line break
			for _, r := range b.rows {
				text := ""
				for _, s := range r.spans {
					if s.sty&sHeading != 0 {
						text += strings.Trim(s.text, "═─")
					}
				}
				if text != "" && !more {
					want = append(want, b.line+int(r.line))
				}
				more = text != "" && !strings.HasPrefix(text, "###")
			}
		}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("%q: headings on lines %v, Preview has them on %v\n%s", src, got, want, dump(mustRender(t, src, 60, nil)))
		}
		found += len(got)
	}
	if found < 300 {
		t.Errorf("only %d headings", found)
	}
}

func TestHeadingsStop(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if hs, err := Headings(ctx, "# a"); hs != nil || !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, %v", hs, err)
	}
	ctx, cancel = context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Headings(ctx, strings.Repeat("# a *b* [c](d)\n", 200000))
	if took := time.Since(start); !errors.Is(err, context.DeadlineExceeded) || took > testspeed.Slower*2*time.Second {
		t.Errorf("stopped after %v with %v", took, err)
	}
}

func TestHeadingsSpeed(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"many":       strings.Repeat("# a\n", 1<<18),
		"markup":     strings.Repeat("# a *b* [c](d)\n", 1<<16),
		"one":        "# " + strings.Repeat("[a](b", 1<<18),
		"underlined": strings.Repeat("a *b*\n", 1<<17) + "===",
		"ordinary":   everyday(1 << 20),
	} {
		start := time.Now()
		hs, err := Headings(context.Background(), src)
		if err != nil || len(hs) == 0 {
			t.Errorf("%s: %d headings, %v", name, len(hs), err)
		}
		took := time.Since(start)
		t.Logf("%s: %v, %d headings", name, took.Round(time.Millisecond), len(hs))
		if took > testspeed.Slower*20*time.Second {
			t.Errorf("%s took %v", name, took)
		}
	}
}
