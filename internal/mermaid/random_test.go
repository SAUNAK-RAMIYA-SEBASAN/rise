package mermaid

import (
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var wordRe = regexp.MustCompile(`Q[0-9]+z`)

// TestTextsInSequences looks for every text of random diagrams, in order, at
// several widths, and for the people who are active.
func TestTextsInSequences(t *testing.T) {
	bad, done := 0, 0
	for seed := range charts(6000) {
		r := rand.New(rand.NewPCG(uint64(seed), 77))
		n := 1 + r.IntN(5)
		var b strings.Builder
		b.WriteString("sequenceDiagram\n")
		k := 0
		var order []string
		tok := func(words int) string {
			var o []string
			for range words {
				k++
				w := fmt.Sprintf("Q%dz", k)
				o = append(o, w)
				order = append(order, w)
			}
			return strings.Join(o, []string{" ", "<br>"}[r.IntN(2)])
		}
		for i := range n {
			fmt.Fprintf(&b, "participant P%d\n", i)
		}
		var open []string
		busy := make([]int, n)
		want := map[string][]bool{} // first word of a message -> who is active
		for range r.IntN(25) {
			a, c := r.IntN(n), r.IntN(n)
			switch x := r.IntN(12); {
			case x < 2:
				f := []string{"loop", "alt", "par", "opt", "critical", "break", "rect"}[r.IntN(7)]
				if len(open) > 5 {
					continue
				}
				if f == "rect" {
					b.WriteString("rect rgb(1,2,3)\n")
				} else {
					fmt.Fprintf(&b, "%s %s\n", f, tok(1+r.IntN(5)))
				}
				open = append(open, f)
			case x == 2 && len(open) > 0:
				b.WriteString("end\n")
				open = open[:len(open)-1]
			case x == 3 && len(open) > 0:
				if e := map[string]string{"alt": "else", "par": "and", "critical": "option"}[open[len(open)-1]]; e != "" {
					fmt.Fprintf(&b, "%s %s\n", e, tok(1+r.IntN(4)))
				}
			case x == 4:
				fmt.Fprintf(&b, "Note over P%d,P%d: %s\n", a, c, tok(1+r.IntN(5)))
			case x == 5:
				fmt.Fprintf(&b, "Note %s P%d: %s\n", []string{"left of", "right of", "over"}[r.IntN(3)], a, tok(1+r.IntN(5)))
			case x == 6:
				fmt.Fprintf(&b, "activate P%d\n", a)
				busy[a]++
			case x == 7:
				if busy[a] > 0 {
					fmt.Fprintf(&b, "deactivate P%d\n", a)
					busy[a]--
				}
			default:
				w := tok(1)
				st := make([]bool, n)
				for i := range n {
					st[i] = busy[i] > 0
				}
				want[w] = st
				fmt.Fprintf(&b, "P%d->>P%d: %s\n", a, c, w)
			}
		}
		b.WriteString(strings.Repeat("end\n", len(open)))
		for _, w := range []int{25, 50, 90, 400} {
			rows, err := drawn(b.String(), w)
			if err != nil {
				if w == 400 {
					t.Fatalf("%v\n%s", err, b.String())
				}
				continue
			}
			done++
			pic := picture(rows)
			e := ""
			if got := wordRe.FindAllString(pic, -1); !slices.Equal(got, order) {
				e = "texts lost or out of order"
			}
			lines := strings.Split(pic, "\n")
			var life []int
			for x, c := range []rune(lines[2]) {
				if c == '┬' {
					life = append(life, x)
				}
			}
			if !strings.Contains(b.String(), "Note") { // which cover them on purpose
				for _, l := range lines[3 : len(lines)-1] {
					if want[wordRe.FindString(l)] != nil && w < 400 {
						continue // a text over several lifelines may not fit beside them
					}
					row := []rune(l)
					for _, x := range life {
						if x >= len(row) || !strings.ContainsRune("│┃├┤┠┨┼╂", row[x]) {
							e = "a lifeline is cut"
						}
					}
				}
			}
			for y, l := range lines {
				m := wordRe.FindString(l)
				st := want[m]
				if st == nil || y+1 >= len(lines) {
					continue
				}
				nx := []rune(lines[y+1] + strings.Repeat(" ", 500))
				for i, x := range life {
					c := nx[x]
					if (c == '┃' || c == '┠' || c == '┨' || c == '╂') != st[i] {
						e = fmt.Sprintf("active state of P%d at %s: %c", i, m, c)
					}
				}
			}
			if strings.Count(pic, "└") != strings.Count(pic, "┘") || strings.Count(pic, "┌") != strings.Count(pic, "┐") {
				e = "broken corners"
			}
			if e != "" {
				if bad++; bad < 3 {
					t.Errorf("seed %d w %d: %s\n%s\n%s", seed, w, e, b.String(), pic)
				}
			}
		}
	}
	t.Logf("%d bad of %d", bad, done)
}

// TestTextsInFlowcharts looks for every text of random charts, once each.
func TestTextsInFlowcharts(t *testing.T) {
	bad, done := 0, 0
	for seed := range charts(4000) {
		r := rand.New(rand.NewPCG(uint64(seed), 78))
		n, k := 1+r.IntN(9), 0
		var want []string
		tok := func(words int) string {
			var o []string
			for range words {
				k++
				w := fmt.Sprintf("Q%dz", k)
				o = append(o, w)
				want = append(want, w)
			}
			return strings.Join(o, []string{" ", "<br>"}[r.IntN(2)])
		}
		var b strings.Builder
		b.WriteString("graph " + []string{"TD", "LR", "RL", "BT"}[r.IntN(4)] + "\n")
		for i := range n {
			f := []string{"[%s]", "(%s)", "{%s}", "[(%s)]"}[r.IntN(4)]
			fmt.Fprintf(&b, "n%d"+f+"\n", i, tok(1+r.IntN(6)))
		}
		for range r.IntN(n * 2) {
			fmt.Fprintf(&b, "n%d -->|%s| n%d\n", r.IntN(n), tok(1+r.IntN(5)), r.IntN(n))
		}
		slices.Sort(want)
		for _, w := range []int{30, 60, 120, 1000} {
			rows, err := drawn(b.String(), w)
			if err != nil {
				continue
			}
			done++
			got := wordRe.FindAllString(picture(rows), -1)
			slices.Sort(got)
			if !slices.Equal(got, want) {
				if bad++; bad < 3 {
					t.Errorf("seed %d w %d\n%s\n%s", seed, w, b.String(), picture(rows))
				}
			}
		}
	}
	t.Logf("%d bad of %d", bad, done)
}

// charts is how many to try: all of them only in the long tests.
func charts(n int) int {
	if os.Getenv("RISE_LONG_TESTS") == "" {
		return n / 5
	}
	return n
}
