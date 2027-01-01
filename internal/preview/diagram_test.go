package preview

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

func TestDiagrams(t *testing.T) {
	const chart = "```mermaid\ngraph LR\n  a[One] --> b\n```"
	drawn := lines("┌─────┐    ┌───┐", "│ One ├───►│ b │", "└─────┘    └───┘")
	for _, c := range []struct {
		name, src string
		width     int
		want      string
	}{
		{"drawn", chart, 40, drawn},
		{"name in capitals", strings.Replace(chart, "mermaid", "Mermaid", 1), 40, drawn},
		{"in a list", "- x\n\n" + strings.ReplaceAll("\n"+chart, "\n", "\n  "), 40, "• x\n\n  " + strings.ReplaceAll(drawn, "\n", "\n  ")},
		{"narrow", chart, 12, lines("┌─────┐", "│ One │", "└──┬──┘", "   ▼", " ┌───┐", " │ b │", " └───┘")},
		{"too narrow", chart, 6, lines("mermai", "graph", "LR", "  a[On", "e] -->", " b", "Not", "drawn:", "it is", "wider", "than", "the", "window")},
		{"the line", "---\na: b\n---\n\nx\n\n```mermaid\ngraph TD\n\n  subgraph y\n```", 60,
			lines("---", "a: b", "---", "", "x", "", "╭─ mermaid", "│ graph TD", "│", "│   subgraph y", "╰─", "Not drawn: groups (subgraph) are not drawn yet (line 10)")},
		{"another language", "```go\ngraph TD\n```", 40, lines("╭─ go", "│ graph TD", "╰─")},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Plain(c.src, c.width)
			if c.name == "too narrow" { // only the reason matters
				if !strings.Contains(strings.Join(strings.Fields(got), " "), "Not drawn: it is wider than the window") {
					t.Errorf("got\n%s", got)
				}
				return
			}
			check(t, got, c.want)
		})
	}
}

// TestBlamesTheOthers has small charts after dense ones that use up the work.
func TestBlamesTheOthers(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 9))
	src := "- x\n\n"
	for range 12 {
		src += "  ```mermaid\n  graph LR"
		for range 200 {
			src += fmt.Sprintf(";n%d-->n%d", r.IntN(10), r.IntN(10))
		}
		src += "\n  ```\n\n"
	}
	out := Plain(src+"  ```mermaid\n  graph LR\n  a-->b\n  ```\n", 200)
	last := out[strings.LastIndex(out, "a-->b")+1:]
	if !strings.Contains(last, "too many large diagrams") {
		t.Errorf("wrong reason: %q", last)
	}
}

// TestManyDiagrams jumps to diagrams made to be slow, which are laid out while
// the user waits.
func TestManyDiagrams(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 9))
	for _, dir := range []string{"LR", "TD"} {
		for _, boxes := range []int{10, 20, 80} {
			var b strings.Builder
			b.WriteString(strings.Repeat("text\n\n", 2000))
			for range 40 {
				b.WriteString("```mermaid\ngraph " + dir)
				for range 200 {
					fmt.Fprintf(&b, ";n%d-->n%d", r.IntN(boxes), r.IntN(boxes))
				}
				b.WriteString("\n```\n\n")
			}
			p := newView(t, b.String(), 200, 50)
			worst := time.Duration(0)
			for _, line := range []int{4000, 4040, 4100, 100000, 0} {
				start := time.Now()
				p.ScrollToLine(line)
				p.View()
				worst = max(worst, time.Since(start))
			}
			t.Logf("%s with %d boxes: %v", dir, boxes, worst)
			if worst > testspeed.Slower*time.Second {
				t.Errorf("%s with %d boxes: a jump took %v", dir, boxes, worst)
			}
		}
	}
}
