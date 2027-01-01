package mermaid

import (
	"strconv"
	"strings"
	"unicode"
)

type itemKind uint8

const (
	isMessage itemKind = iota
	isNote
	isFrame // loop, alt and the like, with its name in text
	isElse
	isEnd
	isActive
	isIdle
)

type item struct {
	kind       itemKind
	a, b       int // people; for a note the first and the last one
	text       []string
	sty        stroke
	tail, head string // what is drawn at the ends of a message: "" for nothing
	side       byte   // of a note: l, r or o for over
}

type sequence struct {
	people [][]string // their names
	ids    map[string]int
	items  []item
}

var arrows = []struct {
	sign       string
	sty        stroke
	tail, head string
}{ // longer ones first
	{"<<-->>", dotted, "►", "►"}, {"<<->>", solid, "►", "►"}, {"-->>", dotted, "", "►"}, {"->>", solid, "", "►"},
	{"--x", dotted, "", "╳"}, {"-x", solid, "", "╳"}, {"--)", dotted, "", ">"}, {"-)", solid, "", ">"},
	{"-->", dotted, "", ""}, {"->", solid, "", ""},
}

// person returns the number of somebody, who is added when new.
func (s *sequence) person(id string) (int, *Error) {
	id = strings.Join(strings.Fields(id), " ")
	if id == "" {
		return 0, &Error{"this line is not understood", -1}
	}
	n, ok := s.ids[id]
	if !ok {
		if len(s.people) >= maxPeople {
			return 0, errLarge
		}
		n = len(s.people)
		s.ids[id] = n
		s.people = append(s.people, message(id))
	}
	return n, nil
}

func parseSequence(lines []string, first int, title *string) (*sequence, *Error) {
	s := &sequence{ids: map[string]int{}}
	var open []string                 // the frames that have no end yet
	number, step, show := 1, 1, false // messages count even while it is off
	hidden := false                   // within accDescr { ... }
	active := map[int]int{}
	for i := first; i < len(lines); i++ {
		l := lines[i]
		if i == first {
			_, l, _ = strings.Cut(l, "sequenceDiagram")
		}
		for _, l := range statements(l) {
			if l = strings.TrimSpace(l); hidden {
				hidden = !strings.Contains(l, "}")
				continue
			}
			if l == "" || l[0] == '#' || l[0] == '%' { // # starts a comment, too
				continue
			}
			unknown := &Error{"this line is not understood", i}
			if len(s.items) >= maxItems {
				return nil, errLarge
			}
			add := func(it item, text string) *Error {
				if text = strings.TrimSpace(text); text != "" {
					it.text = message(text)
				}
				if len(it.text) > maxLabel {
					return errLarge
				}
				s.items = append(s.items, it)
				return nil
			}
			who := func(id string) int {
				n, err := s.person(id)
				if err == errLarge {
					unknown = errLarge
				}
				if err != nil {
					return -1
				}
				return n
			}
			word, rest := l, ""
			if at := strings.IndexFunc(l, unicode.IsSpace); at >= 0 {
				word, rest = l[:at], strings.TrimSpace(l[at:])
			}
			if w := strings.ToLower(word); w == "end" || w == "autonumber" {
				rest, _, _ = strings.Cut(rest, "%%") // a comment; elsewhere it is text
				rest = strings.TrimSpace(rest)
			}
			if m := strings.IndexAny(l, ":-"); m >= 0 && m <= len(word) && arrowAt(l) >= 0 {
				word = "" // somebody may be called loop
			}
			switch strings.ToLower(word) {
			case "participant", "actor":
				id, name, named := cutWord(strings.Join(strings.Fields(rest), " "), " as ")
				if strings.Contains(id, "@{") || strings.ContainsAny(id, ":<>") {
					return nil, unknown
				}
				known := len(s.people)
				n := who(id)
				if n < 0 {
					return nil, unknown
				}
				if named {
					s.people[n] = message(name)
				}
				if n < known && !named {
					continue
				}
				if len(s.people[n]) > maxLabel {
					return nil, errLarge
				}
			case "loop", "alt", "opt", "par", "critical", "break", "rect":
				kind := strings.ToLower(word)
				if open = append(open, kind); len(open) > maxDepth {
					return nil, errLarge
				}
				if kind == "rect" {
					continue // only a color
				}
				if err := add(item{kind: isFrame}, kind+" "+wrapping.ReplaceAllString(rest, "")); err != nil {
					return nil, err
				}
			case "else", "and", "option":
				want := map[string]string{"else": "alt", "and": "par", "option": "critical"}[strings.ToLower(word)]
				if len(open) == 0 || open[len(open)-1] != want {
					return nil, unknown
				}
				if err := add(item{kind: isElse}, strings.ToLower(word)+" "+wrapping.ReplaceAllString(rest, "")); err != nil {
					return nil, err
				}
			case "end":
				if len(open) == 0 || rest != "" {
					return nil, unknown
				}
				if open[len(open)-1] != "rect" {
					s.items = append(s.items, item{kind: isEnd})
				}
				open = open[:len(open)-1]
			case "note":
				if err := s.note(rest, add, who); err != nil {
					if unknown == errLarge || err == errLarge {
						return nil, errLarge
					}
					return nil, unknown
				}
			case "activate", "deactivate":
				n := who(rest)
				if n < 0 {
					return nil, unknown
				}
				it := item{kind: isActive, a: n}
				if active[n]++; strings.ToLower(word) == "deactivate" {
					it.kind = isIdle
					if active[n] -= 2; active[n] < 0 {
						return nil, unknown
					}
				}
				s.items = append(s.items, it)
			case "autonumber":
				if show = strings.ToLower(rest) != "off"; !show {
					continue
				}
				nums := strings.Fields(rest)
				if len(nums) > 2 || strings.Trim(rest, "0123456789 \t") != "" || len(rest) > 15 {
					return nil, unknown
				}
				// In Mermaid, 0 leaves things as they are, and a start alone
				// sets the step to 1.
				if len(nums) > 0 {
					if n, _ := strconv.Atoi(nums[0]); n > 0 {
						number = n
					}
					by := 1
					if len(nums) > 1 {
						by, _ = strconv.Atoi(nums[1])
					}
					if by > 0 {
						step = by
					}
				}
			case "link", "links", "properties", "details": // where clicks lead, but it names somebody
				id, _, ok := strings.Cut(rest, ":")
				if !ok || arrowAt(l) >= 0 || who(id) < 0 {
					return nil, unknown
				}
			case "title", "title:":
				*title = strings.TrimSpace(strings.TrimPrefix(rest, ":"))
			case "acctitle", "acctitle:", "accdescr", "accdescr:", "accdescr{":
				if arrowAt(l) >= 0 {
					return nil, unknown
				}
				hidden = strings.HasPrefix(strings.ToLower(strings.Join(strings.Fields(l), "")), "accdescr{") && !strings.Contains(l, "}")
			case "box", "create", "destroy":
				return nil, &Error{"it uses box, create or destroy, which are not drawn yet", i}
			default:
				at := arrowAt(l)
				if at < 0 {
					return nil, unknown
				}
				from, to := l[:at], ""
				var it item
				for _, a := range arrows {
					if strings.HasPrefix(l[at:], a.sign) {
						it = item{sty: a.sty, tail: a.tail, head: a.head}
						to = l[at+len(a.sign):]
						break
					}
				}
				to, text, _ := strings.Cut(to, ":")
				to = strings.TrimSpace(to)
				sign := byte(0)
				if to != "" && (to[0] == '+' || to[0] == '-') {
					sign, to = to[0], to[1:]
				}
				if strings.ContainsAny(to, "<>+()") || strings.ContainsAny(from, "<>+:()") || arrowAt(to) >= 0 {
					return nil, unknown
				}
				if it.a = who(from); it.a < 0 {
					return nil, unknown
				}
				if it.b = who(to); it.b < 0 {
					return nil, unknown
				}
				text = wrapping.ReplaceAllString(strings.TrimSpace(text), "")
				if show {
					text = strconv.Itoa(number) + " " + text
				}
				number += step
				if err := add(it, text); err != nil {
					return nil, err
				}
				switch sign {
				case '+':
					active[it.b]++
					s.items = append(s.items, item{kind: isActive, a: it.b})
				case '-':
					if active[it.a]--; active[it.a] < 0 {
						return nil, unknown
					}
					s.items = append(s.items, item{kind: isIdle, a: it.a})
				}
			}
		}
	}
	if hidden {
		return nil, &Error{"a description has no end", -1}
	}
	if len(open) > 0 {
		return nil, &Error{"a loop, alt or the like has no end", -1}
	}
	if len(s.people) == 0 {
		return nil, &Error{"it is empty", -1}
	}
	return s, nil
}

// statements cuts a line at each ; that does not end an entity such as #59;.
func statements(l string) []string {
	var out []string
	start := 0
	for i := 0; i < len(l); i++ {
		if l[i] != ';' {
			continue
		}
		// Look back only as far as an entity can reach.
		near := l[max(start, i-34) : i+1]
		if at := strings.LastIndexAny(near, "#&"); at >= 0 {
			if at > 0 && near[at-1] == '&' {
				at--
			}
			if m := entities.FindString(near[at:]); m != "" && len(m) == len(near)-at {
				continue
			}
		}
		out = append(out, l[start:i])
		start = i + 1
	}
	return append(out, l[start:])
}

// arrowAt finds the first arrow before any colon.
func arrowAt(l string) int {
	if i := strings.IndexByte(l, ':'); i >= 0 {
		l = l[:i]
	}
	for i := range len(l) {
		if l[i] != '-' && l[i] != '<' {
			continue
		}
		for _, a := range arrows {
			if strings.HasPrefix(l[i:], a.sign) {
				return i
			}
		}
	}
	return -1
}

// cutWord cuts s at a word between blanks, in any case.
func cutWord(s, word string) (before, after string, found bool) {
	i := strings.Index(strings.ToLower(s), word)
	if i < 0 || len(strings.ToLower(s)) != len(s) {
		if i = strings.Index(s, word); i < 0 {
			return s, "", false
		}
	}
	return s[:i], s[i+len(word):], true
}

func (s *sequence) note(rest string, add func(item, string) *Error, who func(string) int) *Error {
	bad := &Error{"", -1}
	where, text, ok := strings.Cut(rest, ":")
	if !ok {
		return bad
	}
	it := item{kind: isNote, side: 'o'}
	low := strings.ToLower(where)
	switch {
	case strings.HasPrefix(low, "left of "):
		it.side, where = 'l', where[8:]
	case strings.HasPrefix(low, "right of "):
		it.side, where = 'r', where[9:]
	case strings.HasPrefix(low, "over "):
		where = where[5:]
	default:
		return bad
	}
	a, b, two := strings.Cut(where, ",")
	if it.a = who(a); it.a < 0 {
		return bad
	}
	it.b = it.a
	if two {
		if it.b = who(b); it.b < 0 || it.side != 'o' {
			return bad
		}
		it.a, it.b = min(it.a, it.b), max(it.a, it.b)
	}
	if strings.TrimSpace(text) == "" {
		text = " "
	}
	if err := add(it, text); err != nil {
		return err
	}
	if last := &s.items[len(s.items)-1]; len(last.text) == 0 {
		last.text = []string{""}
	}
	return nil
}

// frame is a loop or the like while it is measured or drawn. It reaches some
// cells past the lifelines of the first and the last person in it.
type frame struct {
	a, b        int // -1 while empty
	left, right int
	label       int // the widest text in its lines
	item        int
}

func (f *frame) hold(a, b, left, right int) {
	if f.a < 0 {
		*f = frame{a, b, left, right, f.label, f.item}
		return
	}
	if a < f.a {
		f.a, f.left = a, left
	} else if a == f.a {
		f.left = max(f.left, left)
	}
	if b > f.b {
		f.b, f.right = b, right
	} else if b == f.b {
		f.right = max(f.right, right)
	}
}

type chart struct {
	*sequence
	names  [][]string
	texts  [][]string // of the items, wrapped
	x      []int      // the lifelines
	w      int
	top    int // rows of the names
	frames map[int]frame
}

func drawSequence(lines []string, first int, title *string, width int, work *int) (*canvas, *Error) {
	s, err := parseSequence(lines, first, title)
	if err != nil {
		return nil, err
	}
	for _, limit := range []int{60, 40, 24, 14} {
		c := &chart{sequence: s, frames: map[int]frame{}}
		for _, p := range s.people {
			c.names = append(c.names, wrap(p, min(limit, 30)))
		}
		for _, it := range s.items {
			n := limit
			if it.kind == isFrame || it.kind == isElse {
				n = min(n, 30) // it stands between two lifelines
			}
			c.texts = append(c.texts, wrap(it.text, n))
		}
		c.measure()
		if c.w > width {
			continue
		}
		h := c.run(nil)
		if !spend(work, h*(c.w+20*len(c.x))/10) {
			return nil, errWork
		}
		cv, err := newCanvas(c.w, h)
		if err != nil {
			return nil, err
		}
		c.run(cv)
		return cv, nil
	}
	return nil, errWide
}

// measure finds the place of every lifeline.
func (c *chart) measure() {
	n := len(c.people)
	left, right := make([]int, n), make([]int, n)
	type need struct{ a, cells int }
	needs := make([][]need, n) // by the later person
	var stack []frame
	hold := func(a, b, l, r int) {
		left[a], right[b] = max(left[a], l), max(right[b], r)
		if len(stack) > 0 {
			stack[len(stack)-1].hold(a, b, l, r)
		}
	}
	for i, p := range c.names {
		w := widest(p) + 4
		left[i], right[i] = w/2, w-1-w/2
		c.top = max(c.top, len(p)+2)
	}
	for i, it := range c.items {
		w := widest(c.texts[i])
		switch it.kind {
		case isMessage:
			a, b := min(it.a, it.b), max(it.a, it.b)
			if a == b {
				hold(a, a, 1, max(5, w+2))
				break
			}
			needs[b] = append(needs[b], need{a, w + 5})
			hold(a, b, 1, 1)
		case isNote:
			w += 4
			switch {
			case it.side == 'l':
				hold(it.a, it.a, w+1, 1)
			case it.side == 'r':
				hold(it.a, it.a, 1, w+1)
			case it.a == it.b:
				hold(it.a, it.a, w/2, w-1-w/2)
			default:
				needs[it.b] = append(needs[it.b], need{it.a, w - 5})
				hold(it.a, it.b, 2, 2)
			}
		case isFrame:
			stack = append(stack, frame{a: -1, label: w, item: i})
		case isElse:
			f := &stack[len(stack)-1]
			f.label = max(f.label, w)
		case isEnd:
			f := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if f.a < 0 {
				f.a, f.b = 0, 0
			}
			f.left, f.right = f.left+2, f.right+2
			// The label stands right of the first lifeline and covers none.
			if f.a == f.b {
				f.right = max(f.right, f.label+4)
			} else {
				needs[f.a+1] = append(needs[f.a+1], need{f.a, f.label + 3})
			}
			c.frames[f.item] = f
			hold(f.a, f.b, f.left, f.right)
		}
	}
	c.x = make([]int, n)
	c.x[0] = left[0]
	for i := 1; i < n; i++ {
		c.x[i] = c.x[i-1] + right[i-1] + left[i] + 2
		for _, d := range needs[i] {
			c.x[i] = max(c.x[i], c.x[d.a]+d.cells)
		}
	}
	// The last lifelines may reach less far than one before them.
	for i := range n {
		c.w = max(c.w, c.x[i]+right[i]+1)
	}
}

// run draws the chart from top to bottom, or without a canvas only counts its
// rows.
func (c *chart) run(cv *canvas) int {
	const frameOwner = 10_000
	y := c.top
	busy := make([]int, len(c.people))
	var stack []frame
	// rows starts new rows, with what runs through all of them.
	rows := func(n int) int {
		if cv != nil {
			for j := y; j < y+n; j++ {
				for i, x := range c.x {
					l := line{owner: int32(i) + 1, to: up | down}
					if busy[i] > 0 {
						l.sty = active
					}
					cv.line(x, j, l)
				}
				for _, f := range stack {
					l := line{owner: frameOwner + int32(f.item), to: up | down}
					cv.line(c.x[f.a]-f.left, j, l)
					cv.line(c.x[f.b]+f.right, j, l)
				}
			}
		}
		y += n
		return y - n
	}
	text := func(x, y int, lines []string) {
		for i, t := range lines {
			if cv != nil && t != "" {
				cv.text(x, y+i, t)
			}
		}
	}
	if cv != nil {
		for i, p := range c.names {
			w, h := widest(p)+4, len(p)+2
			x := c.x[i] - w/2
			cv.box(x, c.top-h, w, h, line{owner: int32(i) + 1})
			cv.join(c.x[i], c.top-1, down)
			cv.lines(x+1, c.top-h+1, w-2, p)
		}
	}
	// across draws a line with text in it over the lifelines, as the top of a
	// frame or the line between its parts.
	across := func(f frame, t []string, sty stroke, l, r dirs) {
		at := rows(1)
		if cv != nil {
			own := line{owner: frameOwner + int32(f.item), sty: sty, to: left | right, grid: true}
			x1, x2 := c.x[f.a]-f.left, c.x[f.b]+f.right
			for x := x1 + 1; x < x2; x++ {
				cv.line(x, at, own)
			}
			for _, e := range []struct {
				x  int
				to dirs
			}{{x1, l}, {x2, r}} {
				*cv.at(e.x, at) = cell{}
				cv.line(e.x, at, line{owner: own.owner, to: e.to})
			}
			if len(t) > 0 {
				cv.text(c.x[f.a]+1, at, " "+t[0]+" ")
			}
		}
		if len(t) > 1 {
			at := rows(len(t) - 1)
			text(c.x[f.a]+2, at, t[1:])
		}
	}
	for i, it := range c.items {
		t := c.texts[i]
		w := widest(t)
		switch it.kind {
		case isMessage:
			if it.a == it.b {
				x := c.x[it.a]
				text(x+2, rows(len(t)), t)
				at := rows(2)
				if cv == nil {
					break
				}
				own := line{owner: int32(i) + 1000, sty: it.sty}
				for j, to := range []dirs{down | left, up | left} {
					if []string{it.tail, it.head}[j] == "" {
						cv.join(x, at+j, right)
					}
					for k := 1; k < 4; k++ {
						own.to = left | right
						cv.line(x+k, at+j, own)
					}
					own.to, own.round = to, true
					cv.line(x+4, at+j, own)
				}
				c.point(cv, x+1, at, it.tail, left)
				c.point(cv, x+1, at+1, it.head, left)
				break
			}
			a, b := min(it.a, it.b), max(it.a, it.b)
			x1, x2 := c.x[a], c.x[b]
			at := rows(len(t))
			for j, s := range t {
				text(c.beside(a, b, w)+(w-textWidth(s))/2, at+j, []string{s})
			}
			at = rows(1)
			if cv == nil {
				break
			}
			for x := x1 + 1; x < x2; x++ {
				cv.line(x, at, line{owner: int32(i) + 1000, sty: it.sty, to: left | right})
			}
			tail, head := it.tail, it.head
			if it.a > it.b {
				tail, head = head, tail
			}
			if tail == "" {
				cv.join(x1, at, right)
			}
			if head == "" {
				cv.join(x2, at, left)
			}
			c.point(cv, x1+1, at, tail, left)
			c.point(cv, x2-1, at, head, right)
		case isNote:
			at := rows(len(t) + 2)
			x, wide := c.x[it.a]-2, w+4
			switch {
			case it.side == 'l':
				x = c.x[it.a] - wide - 1
			case it.side == 'r':
				x = c.x[it.a] + 2
			case it.a == it.b:
				x = c.x[it.a] - wide/2
			default:
				wide = c.x[it.b] - c.x[it.a] + 5
			}
			if cv != nil {
				cv.clear(x, at, wide, len(t)+2)
				cv.box(x, at, wide, len(t)+2, line{owner: int32(i) + 1000})
				cv.lines(x+1, at+1, wide-2, t)
			}
		case isFrame:
			f := c.frames[i]
			stack = append(stack, f)
			across(f, t, solid, down|right, down|left)
		case isElse:
			across(stack[len(stack)-1], t, dotted, up|down|right, up|down|left)
		case isEnd:
			across(stack[len(stack)-1], nil, solid, up|right, up|left)
			stack = stack[:len(stack)-1]
		case isActive:
			busy[it.a]++
		case isIdle:
			busy[it.a]--
		}
	}
	rows(1)
	return y
}

// beside finds the place for a text of some width over the line from a to b: as
// near to the middle as it can be without covering a lifeline in between. If it
// fits nowhere, it covers what is in the middle.
func (c *chart) beside(a, b, width int) int {
	middle := c.x[a] + 1 + (c.x[b]-c.x[a]-1-width)/2
	best, off := middle, -1
	for i := a; i < b; i++ {
		lo, hi := c.x[i]+2, c.x[i+1]-1-width
		if b == a+1 {
			lo-- // nothing in between
		}
		if lo > hi {
			continue
		}
		x := min(max(middle, lo), hi)
		if d := max(x-middle, middle-x); off < 0 || d < off {
			best, off = x, d
		}
	}
	return best
}

// point draws the end of a message. toward is the side that it points to.
func (c *chart) point(cv *canvas, x, y int, sign string, toward dirs) {
	if toward == left {
		switch sign {
		case "►":
			sign = "◄"
		case ">":
			sign = "<"
		}
	}
	if sign != "" {
		cv.mark(x, y, sign)
	}
}
