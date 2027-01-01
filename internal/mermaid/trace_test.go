package mermaid

import (
	"fmt"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The tests here read a finished picture as a person would: they look for the
// boxes, follow every line from box to box, and compare what they find with
// what was asked for. They know nothing about how it was laid out.

var sides = map[rune]dirs{}

func init() {
	for _, set := range glyphs {
		for to, g := range set {
			if to != 0 && to != int(up) && to != int(down) && to != int(left) && to != int(right) {
				sides[[]rune(g)[0]] = dirs(to)
			}
		}
	}
	for sharp, soft := range rounded {
		sides[[]rune(soft)[0]] = sides[[]rune(sharp)[0]]
	}
}

type spot struct{ x, y int }

func (s spot) step(d dirs) spot {
	switch d {
	case up:
		s.y--
	case down:
		s.y++
	case left:
		s.x--
	case right:
		s.x++
	}
	return s
}

func opposite(d dirs) dirs { return map[dirs]dirs{up: down, down: up, left: right, right: left}[d] }

type reader struct {
	grid map[spot]rune
	box  map[spot]string // the cells of the edges of boxes
}

// reached is one end of a line: a box, what is drawn there, and the side.
type reached struct {
	box   string
	head  rune // or 0
	side  dirs // of the box
	label string
	sty   stroke
}

func read(pic string, names []string) (*reader, error) {
	r := &reader{map[spot]rune{}, map[spot]string{}}
	for y, l := range strings.Split(pic, "\n") {
		for x, c := range []rune(l) {
			if c != ' ' {
				r.grid[spot{x, y}] = c
			}
		}
	}
	for _, n := range names {
		found := 0
		for y, l := range strings.Split(pic, "\n") {
			for _, m := range regexp.MustCompile(`\b`+n+`\b`).FindAllStringIndex(l, -1) {
				found++
				// Everything around the name up to the edges is inside.
				at := spot{len([]rune(l[:m[0]])), y}
				in, todo := map[spot]bool{at: true}, []spot{at}
				for len(todo) > 0 && len(in) < 5000 {
					s := todo[0]
					todo = todo[1:]
					for dx := -1; dx <= 1; dx++ {
						for dy := -1; dy <= 1; dy++ {
							t := spot{s.x + dx, s.y + dy}
							c := r.grid[t]
							if in[t] {
								continue
							}
							if sides[c] != 0 || c == '◇' {
								r.box[t] = n
							} else if dx == 0 || dy == 0 {
								in[t] = true
								todo = append(todo, t)
							}
						}
					}
				}
				if len(in) >= 5000 {
					return nil, fmt.Errorf("box %s is not closed", n)
				}
				// A cylinder has a second edge above the first.
				var lid []spot
				for s, b := range r.box {
					if over := s.step(up); b == n && r.grid[s] == '├' && r.grid[over] == '╭' {
						for x := s; x == s || r.box[x.step(left)] == n; x = x.step(right) {
							lid = append(lid, x.step(up))
						}
					}
				}
				for _, s := range lid {
					r.box[s] = n
				}
			}
		}
		if found != 1 {
			return nil, fmt.Errorf("box %s is there %d times", n, found)
		}
	}
	return r, nil
}

func wordy(c rune) bool { return c >= '0' && c <= '9' || c == 'T' }

const headSigns = "▲▼◄►o╳"

// follow walks along a line, out of a box, and returns where it ends.
func (r *reader) follow(at spot, d dirs, label string, sty stroke, depth int) ([]reached, error) {
	for steps := 0; ; steps++ {
		if steps > 20000 || depth > 500 {
			return nil, fmt.Errorf("a line has no end")
		}
		c := r.grid[at]
		switch {
		case c == '╎' && (d == up || d == down) || c == '╌' && (d == left || d == right):
			sty = dotted
		case c == '┃' && (d == up || d == down) || c == '━' && (d == left || d == right):
			sty = thick
		}
		if b := r.box[at]; b != "" {
			if sides[c]&opposite(d) == 0 {
				return nil, fmt.Errorf("a line ends at box %s without joining it", b)
			}
			return []reached{{b, 0, opposite(d), label, sty}}, nil
		}
		if c == 0 && (d == left || d == right) && wordy(r.grid[at.step(d)]) {
			at = at.step(d)
			c = r.grid[at]
		}
		if wordy(c) {
			s := at
			for wordy(r.grid[s.step(left)]) {
				s = s.step(left)
			}
			label = ""
			for ; wordy(r.grid[s]); s = s.step(right) {
				label += string(r.grid[s])
			}
			switch d {
			case right:
				at = s
			case left:
				for wordy(r.grid[at]) {
					at = at.step(left)
				}
			}
			at = at.step(d)
			continue
		}
		if strings.ContainsRune(headSigns, c) && c != 0 {
			to := r.box[at.step(d)]
			want := map[dirs]rune{up: '▲', down: '▼', left: '◄', right: '►'}[d]
			if to == "" || c != want && c != 'o' && c != '╳' {
				return nil, fmt.Errorf("a %c at %v leads to nothing", c, at)
			}
			if c == want {
				c = '>'
			}
			return []reached{{to, c, opposite(d), label, sty}}, nil
		}
		to := sides[c]
		switch {
		case to == 0:
			return nil, fmt.Errorf("a line stops at %v, before %q", at, c)
		case to == up|down && (d == left || d == right): // passes below
			at = at.step(d)
			continue
		case to&opposite(d) == 0:
			return nil, fmt.Errorf("a line runs into the side of %c at %v", c, at)
		}
		var out []reached
		var ways []dirs
		for _, n := range []dirs{up, down, left, right} {
			if to&n != 0 && n != opposite(d) {
				ways = append(ways, n)
			}
		}
		if len(ways) == 1 {
			d = ways[0]
			at = at.step(d)
			continue
		}
		for _, n := range ways {
			more, err := r.follow(at.step(n), n, label, sty, depth+1)
			if err != nil {
				return nil, err
			}
			out = append(out, more...)
		}
		return out, nil
	}
}

// links returns every line of the picture as text, such as "a0 -> b>".
func (r *reader) links(exit dirs) ([]string, error) {
	var out []string
	for at, b := range r.box {
		for _, d := range []dirs{up, down, left, right} {
			next := at.step(d)
			if r.box[next] != "" {
				continue
			}
			c := r.grid[next]
			var h rune
			joined := sides[r.grid[at]]&d != 0
			switch {
			case joined && d != exit && d != opposite(exit):
				return nil, fmt.Errorf("a line leaves box %s on the wrong side", b)
			case joined:
			case strings.ContainsRune(headSigns, c) && c != 0:
				want := map[dirs]rune{up: '▼', down: '▲', left: '►', right: '◄'}[d]
				if c != 'o' && c != '╳' && c != want {
					continue
				}
				if h = c; c == want {
					h = '>'
				}
				if c == 'o' || c == '╳' { // it may belong to another box
					if on := next.step(d); sides[r.grid[on]]&opposite(d) == 0 && r.grid[on] != 0 {
						continue
					}
				}
				next = next.step(d)
			default:
				continue
			}
			if d != exit {
				continue // found from its other end
			}
			ends, err := r.follow(next, d, "", solid, 0)
			if err != nil {
				return nil, fmt.Errorf("from box %s: %w", b, err)
			}
			for _, e := range ends {
				if e.side == exit { // back to a box on the same side
					if e.box != b {
						return nil, fmt.Errorf("boxes %s and %s are joined below", b, e.box)
					}
				}
				out = append(out, describe(b, h, e.box, e.head, e.label, e.sty))
			}
		}
	}
	slices.Sort(out)
	return out, nil
}

func describe(a string, ha rune, b string, hb rune, label string, sty stroke) string {
	if a > b || a == b && ha > hb {
		a, b, ha, hb = b, a, hb, ha
	}
	show := func(h rune) string {
		if h == 0 {
			return ""
		}
		return string(h)
	}
	return fmt.Sprintf("%s%s %c%s- %s%s", a, show(ha), "-.="[sty], label, show(hb), b)
}

// shape tells how a box starts in the source.
func (r *reader) shape(name string) string {
	var top spot
	found := false
	for s, b := range r.box {
		if b == name && (!found || s.y < top.y || s.y == top.y && s.x < top.x) {
			top, found = s, true
		}
	}
	lid := r.grid[top.step(down)] == '├' && r.grid[top.step(down).step(right)] == '─' && r.grid[top.step(down).step(right).step(right)] == '─'
	switch c := r.grid[top]; {
	case c == '◇':
		return "{"
	case c == '╭' && lid:
		return "[("
	case c == '╭':
		return "("
	}
	return "["
}

func randomFlow(r *rand.Rand, dir string, boxes, lines int) (src string, names, want []string) {
	var b strings.Builder
	b.WriteString("flowchart " + dir + "\n")
	for i := range boxes {
		names = append(names, "N"+strconv.Itoa(i))
		shape := []string{"[%s]", "(%s)", "{%s}", "[(%s)]", "[%s]"}[r.IntN(5)]
		text := names[i] + strings.Repeat(".", r.IntN(12)*r.IntN(2))
		fmt.Fprintf(&b, "%s"+shape+"\n", names[i], text)
	}
	for i := range lines {
		from, to := r.IntN(boxes), r.IntN(boxes)
		if r.IntN(3) > 0 && from > to { // mostly forward, as in real charts
			from, to = to, from
		}
		link := []struct {
			s      string
			ha, hb rune
			sty    stroke
		}{{"-->", 0, '>', solid}, {"-->", 0, '>', solid}, {"-->", 0, '>', solid}, {"---", 0, 0, solid}, {"-.->", 0, '>', dotted}, {"==>", 0, '>', thick}, {"<-->", '>', '>', solid}, {"--o", 0, 'o', solid}, {"x-.-x", '╳', '╳', dotted}, {"====>", 0, '>', thick}}[r.IntN(10)]
		label := ""
		if r.IntN(3) == 0 {
			label = "T" + strconv.Itoa(i)
			fmt.Fprintf(&b, "%s %s|%s| %s\n", names[from], link.s, label, names[to])
		} else {
			fmt.Fprintf(&b, "%s %s %s\n", names[from], link.s, names[to])
		}
		if from == to { // its text stands beside it
			want = append(want, describe(names[from], link.ha, names[to], link.hb, "", link.sty))
			want = append(want, want[len(want)-1]) // seen from both ends
		} else {
			want = append(want, describe(names[from], link.ha, names[to], link.hb, label, link.sty))
		}
	}
	slices.Sort(want)
	return b.String(), names, want
}

func TestLinesLeadWhereTheyShould(t *testing.T) {
	seeds := 3000
	if n, err := strconv.Atoi(os.Getenv("RISE_SEEDS")); err == nil {
		seeds = 20 * n
	}
	tangled, bad, narrow := map[int]int{}, 0, 0
	for seed := range seeds {
		r := rand.New(rand.NewPCG(uint64(seed), 1))
		dir := []string{"TD", "BT", "LR", "RL"}[seed%4]
		exit := []dirs{down, up, right, left}[seed%4]
		boxes := 1 + r.IntN(12)
		src, names, want := randomFlow(r, dir, boxes, r.IntN(boxes*2+1))
		f, err := parseFlow(strings.Split(src, "\n"), 0)
		if err != nil {
			t.Fatalf("%v:\n%s", err, src)
		}
		work := MaxWork
		width := []int{5000, 5000, 60 + r.IntN(200)}[r.IntN(3)]
		c, err := f.draw(map[string]string{"TD": "TB"}[dir]+strings.TrimPrefix(dir, "TD"), []int{32, 12}[r.IntN(2)], width, &work)
		if err == errWide && width < 5000 {
			narrow++
			continue
		}
		if err != nil {
			tangled[seed%4]++
			continue
		}
		rows, _ := c.rows()
		pic := picture(rows)
		rd, e := read(pic, names)
		var got []string
		if e == nil {
			got, e = rd.links(exit)
		}
		// Texts beside loops are not on a line, so look for all of them.
		for _, m := range regexp.MustCompile(`\|(T[0-9]+)\|`).FindAllStringSubmatch(src, -1) {
			if n := len(regexp.MustCompile(`\b`+m[1]+`\b`).FindAllString(pic, -1)); n != 1 && e == nil {
				e = fmt.Errorf("text %s is there %d times", m[1], n)
			}
		}
		for _, m := range regexp.MustCompile(`(?m)^(N[0-9]+)([\[({]+)N`).FindAllStringSubmatch(src, -1) {
			if got := rd.shape(m[1]); e == nil && got != m[2] {
				e = fmt.Errorf("box %s looks like %s", m[1], got)
			}
		}
		if e != nil || !slices.Equal(got, want) {
			if bad++; bad < 3 {
				t.Errorf("seed %d: %v\n%s\n%s\ngot  %q\nwant %q", seed, e, src, pic, got, want)
			}
		}
	}
	if n := tangled[0] + tangled[1] + tangled[2] + tangled[3]; n > seeds/200 {
		t.Errorf("%d of %d charts are not drawn", n, seeds)
	}
	t.Logf("%d of %d wrong, %d too wide, tangled by direction: %v", bad, seeds, narrow, tangled)
}

// Every message must lead from one lifeline to another, in the right order and
// with its text above it.
func TestMessagesLeadWhereTheyShould(t *testing.T) {
	signs := []struct {
		s, tail, head string
		line          rune
	}{{"->>", "", "►", '─'}, {"-->>", "", "►", '╌'}, {"->", "", "", '─'}, {"-->", "", "", '╌'}, {"-x", "", "╳", '─'}, {"--x", "", "╳", '╌'}, {"-)", "", ">", '─'}, {"<<->>", "►", "►", '─'}}
	for seed := range 3000 {
		r := rand.New(rand.NewPCG(uint64(seed), 4))
		people := 1 + r.IntN(6)
		var b strings.Builder
		b.WriteString("sequenceDiagram\n")
		for i := range people {
			fmt.Fprintf(&b, "participant N%d\n", i)
		}
		var want []string
		depth := 0
		busy := make([]bool, people)
		for i := range r.IntN(20) {
			a, c := r.IntN(people), r.IntN(people)
			switch k := r.IntN(10); {
			case k == 0:
				fmt.Fprintf(&b, "loop L%s\n", strings.Repeat("l", r.IntN(20)))
				depth++
			case k == 1 && depth > 0:
				b.WriteString("end\n")
				depth--
			case k == 2:
				fmt.Fprintf(&b, "Note %s N%d: T%d\n", []string{"left of", "right of", "over"}[r.IntN(3)], a, i)
				want = append(want, fmt.Sprintf("T%d note", i))
			case k == 3 && !busy[a]:
				fmt.Fprintf(&b, "activate N%d\n", a)
				busy[a] = true
			case k == 4 && busy[a]:
				fmt.Fprintf(&b, "deactivate N%d\n", a)
				busy[a] = false
			default:
				s := signs[r.IntN(len(signs))]
				fmt.Fprintf(&b, "N%d%sN%d: T%d\n", a, s.s, c, i)
				if a > c {
					s.tail, s.head = flip(s.head), s.tail
				}
				if a == c {
					want = append(want, fmt.Sprintf("T%d %d self", i, a)+showBusy(busy))
				} else {
					want = append(want, fmt.Sprintf("T%d %d %s%c%s %d", i, min(a, c), flipTail(s.tail, a < c), s.line, s.head, max(a, c))+showBusy(busy))
				}
			}
		}
		b.WriteString(strings.Repeat("end\n", depth))
		rows, err := drawn(b.String(), 5000)
		if err != nil {
			t.Fatalf("%v:\n%s", err, b.String())
		}
		pic := picture(rows)
		notes := map[string]bool{}
		for _, w := range want {
			if n, ok := strings.CutSuffix(w, " note"); ok {
				notes[n] = true
			}
		}
		if got := messages(pic, people, notes); !slices.Equal(got, want) {
			t.Fatalf("seed %d:\n%s\n%s\ngot  %q\nwant %q", seed, b.String(), pic, got, want)
		}
	}
}

func showBusy(busy []bool) string {
	s := " "
	for _, b := range busy {
		s += map[bool]string{true: "!", false: "."}[b]
	}
	return s
}

func flip(s string) string {
	switch s {
	case "►":
		return "◄"
	case ">":
		return "<"
	}
	return s
}

func flipTail(s string, forward bool) string {
	if forward {
		return flip(s)
	}
	return s
}

func messages(pic string, people int, note map[string]bool) []string {
	rows := strings.Split(pic, "\n")
	life := map[int]int{} // columns of the lifelines
	for x, c := range []rune(rows[2]) {
		if c == '┬' {
			life[x] = len(life)
		}
	}
	var out []string
	text := regexp.MustCompile(`T[0-9]+`)
	last := ""
	for _, l := range rows[3:] {
		if m := text.FindString(l); m != "" {
			if strings.Contains(l, "│ "+m+" │") && !strings.Contains(l, "│  "+m) && note[m] {
				out = append(out, m+" note")
			} else {
				last = m
			}
			continue
		}
		row := []rune(l + "  ")
		now := make([]bool, people)
		for x, i := range life {
			now[i] = x < len(row) && strings.ContainsRune("┃┠┨╂", row[x])
		}
		// The rest of the test does not care who is active.
		for x := range row {
			if _, ok := life[x]; ok {
				row[x] = []rune(strings.NewReplacer("┃", "│", "┠", "├", "┨", "┤", "╂", "┼").Replace(string(row[x])))[0]
			}
		}
		for x := range row {
			a, ok := life[x]
			if !ok || last == "" {
				continue
			}
			i := x + 1
			tail := ""
			if strings.ContainsRune("◄╳<►>", row[i]) {
				tail = string(row[i])
				i++
			} else if row[x] != '├' {
				continue
			}
			line := row[i]
			if line != '─' && line != '╌' {
				continue
			}
			for row[i] == line || row[i] == '│' && row[i+1] != ' ' && life[i] > 0 && (row[i+1] == line || strings.ContainsRune("►╳>", row[i+1])) {
				i++
			}
			if row[i] == '╮' {
				out = append(out, fmt.Sprintf("%s %d self", last, a)+showBusy(now))
				last = ""
				break
			}
			head := ""
			if strings.ContainsRune("►╳>", row[i]) {
				head = string(row[i])
				i++
			}
			if b, ok := life[i]; ok && (head != "" && row[i] == '│' || head == "" && row[i] == '┤') {
				out = append(out, fmt.Sprintf("%s %d %s%c%s %d", last, a, tail, line, head, b)+showBusy(now))
				last = ""
				break
			}
		}
	}
	return out
}
