package mermaid

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type shape uint8

const (
	square shape = iota
	round
	diamond
	cylinder
)

type head uint8

const (
	noHead head = iota
	arrow
	circle
	cross
)

type flowNode struct {
	text  []string
	shape shape
}

type flowEdge struct {
	from, to   int
	text       []string
	sty        stroke
	tail, head head // at from and at to
	length     int  // how many rows further down the end must be
}

type flow struct {
	dir   string // TB, BT, LR or RL
	nodes []flowNode
	edges []flowEdge
}

type flowParser struct {
	s   string
	i   int
	ids map[string]int
	flow
}

func (p *flowParser) fail(reason string) *Error {
	return &Error{reason, strings.Count(p.s[:min(p.i, len(p.s))], "\n")}
}

func (p *flowParser) unknown() *Error { return p.fail("this line is not understood") }

// unknownAt is unknown for something that started earlier.
func (p *flowParser) unknownAt(i int) *Error {
	p.i = i
	return p.unknown()
}

func (p *flowParser) rest() string { return p.s[p.i:] }

func (p *flowParser) spaces() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t') {
		p.i++
	}
}

func (p *flowParser) has(prefix string) bool { return strings.HasPrefix(p.rest(), prefix) }

func (p *flowParser) take(prefix string) bool {
	if !p.has(prefix) {
		return false
	}
	p.i += len(prefix)
	return true
}

// count takes all of c that follow.
func (p *flowParser) count(c byte) int {
	n := 0
	for p.i < len(p.s) && p.s[p.i] == c {
		p.i++
		n++
	}
	return n
}

// until takes the text before end, and end.
func (p *flowParser) until(end string) (string, bool) {
	i := strings.Index(p.rest(), end)
	if i < 0 {
		return "", false
	}
	s := p.s[p.i : p.i+i]
	p.i += i + len(end)
	return s, true
}

// quoted takes a text in quotes, if there is one and end follows it.
func (p *flowParser) quoted(end string) (string, bool) {
	at := p.i
	p.blanks()
	if p.take(`"`) {
		if s, ok := p.until(`"`); ok {
			if p.blanks(); p.take(end) {
				return `"` + s + `"`, true
			}
		}
	}
	p.i = at
	return "", false
}

// blanks skips spaces and line endings.
func (p *flowParser) blanks() {
	for p.i < len(p.s) && strings.IndexByte(" \t\n", p.s[p.i]) >= 0 {
		p.i++
	}
}

// skipStatement goes to the end of the line, or to a ; that is not in quotes.
func (p *flowParser) skipStatement() {
	in := false
	for ; p.i < len(p.s) && p.s[p.i] != '\n' && (in || p.s[p.i] != ';'); p.i++ {
		if p.s[p.i] == '"' {
			in = !in
		}
	}
}

func (p *flowParser) skipLine() {
	if i := strings.IndexByte(p.rest(), '\n'); i >= 0 {
		p.i += i
	} else {
		p.i = len(p.s)
	}
}

func parseFlow(lines []string, first int) (*flow, *Error) {
	p := &flowParser{s: strings.Join(lines, "\n"), ids: map[string]int{}}
	p.dir = "TB"
	for range first {
		p.skipLine()
		p.i++
	}
	p.spaces()
	if !p.take("flowchart") {
		p.take("graph")
	}
	p.spaces()
	for _, d := range []string{"TB", "TD", "BT", "LR", "RL"} {
		if p.take(d) {
			if p.dir = d; d == "TD" {
				p.dir = "TB"
			}
			break
		}
	}
	p.spaces()
	if !p.ends() {
		return nil, p.fail("its direction is not known")
	}
	for {
		for p.i < len(p.s) && strings.IndexByte(" \t\n;", p.s[p.i]) >= 0 {
			p.i++
		}
		if p.i == len(p.s) {
			break
		}
		if err := p.statement(); err != nil {
			return nil, err
		}
	}
	if len(p.nodes) == 0 {
		return nil, &Error{"it is empty", -1}
	}
	return &p.flow, nil
}

func (p *flowParser) ends() bool {
	return p.i >= len(p.s) || p.s[p.i] == '\n' || p.s[p.i] == ';'
}

func (p *flowParser) statement() *Error {
	start := p.i
	w := p.id()
	after := p.i
	p.spaces()
	switch w {
	case "style", "classDef", "class", "linkStyle", "click": // looks, and where clicks lead
		if p.i > after {
			p.skipStatement()
			return nil
		}
	case "accTitle", "accDescr": // for screen readers
		if p.take(":") {
			p.skipLine()
			return nil
		}
		if w == "accDescr" && p.take("{") {
			if _, ok := p.until("}"); !ok {
				return p.unknownAt(start)
			}
			return nil
		}
	case "subgraph", "end":
		return p.fail("groups (subgraph) are not drawn yet")
	}
	p.i = start
	from, err := p.nodeList()
	if err != nil {
		return err
	}
	for {
		p.spaces()
		if p.ends() {
			// A line may go on in the next row.
			at := p.i
			if p.i < len(p.s) && p.s[p.i] == '\n' {
				p.blanks()
			}
			if r := p.rest(); p.i == at || !slices.ContainsFunc([]string{"--", "==", "-.", "<--", "<==", "<-.", "~~~"}, func(l string) bool { return strings.HasPrefix(r, l) }) {
				p.i = at
				return nil
			}
		}
		e, drawn, err := p.link()
		if err != nil {
			return err
		}
		p.blanks()
		to, err := p.nodeList()
		if err != nil {
			return err
		}
		for _, a := range from {
			for _, b := range to {
				if len(p.edges) >= maxEdges {
					return errLarge
				}
				e.from, e.to = a, b
				if drawn {
					p.edges = append(p.edges, e)
				}
			}
		}
		from = to
	}
}

func (p *flowParser) nodeList() ([]int, *Error) {
	var out []int
	for {
		n, err := p.node()
		if err != nil {
			return nil, err
		}
		if out = append(out, n); len(out) > maxNodes {
			return nil, errLarge
		}
		at := p.i
		p.spaces()
		if !p.has("&") {
			p.i = at
			return out, nil
		}
		// Without blanks around it, it would be part of a name in Mermaid.
		if p.i == at || !p.has("& ") && !p.has("&\t") {
			return nil, p.fail("an & needs a blank before and after it")
		}
		p.i++
		p.spaces()
	}
}

// id takes the name of a box. A - belongs to it only inside.
func (p *flowParser) id() string {
	start := p.i
	word := func(i int) int {
		r, n := utf8.DecodeRuneInString(p.s[i:])
		if strings.ContainsRune("_/+!?*'$.", r) || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.M, r) {
			return n
		}
		return 0
	}
	for p.i < len(p.s) {
		n := word(p.i)
		if n == 0 {
			if c := p.s[p.i]; c == '-' && p.i > start && word(p.i+1) > 0 && p.s[p.i+1] != '.' {
				n = 1
			} else {
				break
			}
		}
		p.i += n
	}
	return p.s[start:p.i]
}

var shapes = []struct {
	open, close string
	shape       shape
	known       bool
}{
	{"(((", ")))", 0, false}, {"(-", "", 0, false}, {"[|", "", 0, false}, {"((", "))", round, true}, {"([", "])", round, true}, {"(", ")", round, true},
	{"[[", "]]", 0, false}, {"[(", ")]", cylinder, true}, {"[/", "", 0, false}, {`[\`, "", 0, false}, {"[", "]", square, true},
	{"{{", "}}", 0, false}, {"{", "}", diamond, true}, {">", "", 0, false}, {"@{", "", 0, false},
}

func (p *flowParser) node() (int, *Error) {
	id := p.id()
	if id == "" {
		return 0, p.unknown()
	}
	if id == "end" || id == "subgraph" {
		return 0, p.unknown()
	}
	if (id == "x" || id == "o") && (p.has("--") || p.has("==") || p.has("-.")) {
		return 0, p.fail("x or o right before a line is an arrow head in Mermaid, not a box")
	}
	n, ok := p.ids[id]
	if !ok {
		if len(p.nodes) >= maxNodes {
			return 0, errLarge
		}
		n = len(p.nodes)
		p.ids[id] = n
		p.nodes = append(p.nodes, flowNode{text: []string{id}})
	}
	for _, s := range shapes {
		if !p.has(s.open) {
			continue
		}
		if !s.known {
			return 0, p.fail("it has a box of a shape that is not drawn yet")
		}
		p.i += len(s.open)
		text, err := p.inside(s.close)
		if err != nil {
			return 0, err
		}
		p.nodes[n] = flowNode{text, s.shape}
		break
	}
	if p.take(":::") { // a class, for its looks
		if p.id() == "" {
			return 0, p.unknown()
		}
	}
	return n, nil
}

// inside takes the text of a box and what closes it.
func (p *flowParser) inside(end string) ([]string, *Error) {
	if s, ok := p.quoted(end); ok {
		return p.lines(s)
	}
	at := p.i
	s, ok := p.until(end)
	if !ok {
		p.i = at
		return nil, p.fail("a box has no end")
	}
	if strings.ContainsAny(s, "[](){}\"") {
		p.i = at
		return nil, p.fail("text with brackets or quotes in it needs quotes around it")
	}
	return p.lines(s)
}

func (p *flowParser) lines(s string) ([]string, *Error) {
	if media.MatchString(s) {
		return nil, p.fail("pictures in boxes are not drawn")
	}
	out := label(s)
	if len(out) > maxLabel {
		return nil, errLarge
	}
	return out, nil
}

func headOf(c byte) head {
	switch c {
	case '>', '<':
		return arrow
	case 'o':
		return circle
	case 'x':
		return cross
	}
	return noHead
}

// link takes a line between boxes, with its text. It reports false for one that
// only keeps boxes apart.
func (p *flowParser) link() (flowEdge, bool, *Error) {
	e := flowEdge{length: 1}
	start := p.i
	fail := func() (flowEdge, bool, *Error) { return e, false, p.unknownAt(start) }
	if n := p.count('~'); n > 0 {
		if n < 3 {
			return fail()
		}
		return e, false, nil
	}
	if r := p.rest(); len(r) > 2 && headOf(r[0]) != noHead && r[0] != '>' && (r[1:3] == "--" || r[1:3] == "==" || r[1:3] == "-.") {
		e.tail = headOf(r[0])
		p.i++
	}
	// end takes the rest of a line that has n signs, of which an open one
	// needs one more.
	end := func(n, open int) bool {
		if p.i < len(p.s) && p.s[p.i] != '<' {
			if e.head = headOf(p.s[p.i]); e.head != noHead {
				p.i++
				e.length = max(n-open+2, 1)
				return n >= open-1
			}
		}
		e.length = n - open + 1
		return n >= open
	}
	var text string
	var ok, inline bool // whether the text stands within the line
	switch {
	case p.has("--") || p.has("=="):
		c := p.s[p.i]
		if e.sty = solid; c == '=' {
			e.sty = thick
		}
		n := p.count(c)
		if n == 2 && (p.i == len(p.s) || headOf(p.s[p.i]) == noHead || p.s[p.i] == '<') {
			mark := strings.Repeat(string(c), 2)
			if text, ok = p.quoted(mark); !ok {
				if text, ok = p.until(mark); !ok {
					return fail()
				}
			}
			inline = true
			n = 2 + p.count(c)
		}
		if !end(n, 3) {
			return fail()
		}
	case p.has("-."):
		e.sty = dotted
		p.i++
		n := p.count('.')
		if !p.take("-") {
			if n > 1 {
				return fail()
			}
			if text, ok = p.until(".-"); !ok {
				return fail()
			}
			for strings.HasSuffix(text, ".") {
				text = text[:len(text)-1]
				n++
			}
			text = strings.TrimSuffix(text, "-") // of -.->
			inline = true
		}
		e.head = noHead
		if p.i < len(p.s) && p.s[p.i] != '<' {
			if e.head = headOf(p.s[p.i]); e.head != noHead {
				p.i++
			}
		}
		e.length = n
	default:
		return fail()
	}
	if e.tail != noHead && e.head != e.tail {
		// Mermaid knows only the same at both ends, and leaves out the first.
		if e.head == noHead || inline {
			return fail()
		}
		e.tail = noHead
	}
	if text = strings.TrimSpace(text); strings.Contains(text, "\n") {
		return fail()
	}
	p.spaces()
	if p.take("|") {
		if text, ok = p.quoted("|"); !ok {
			if text, ok = p.until("|"); !ok || strings.Contains(text, "\n") {
				return fail()
			}
		}
	}
	if strings.TrimSpace(text) != "" {
		var err *Error
		if e.text, err = p.lines(text); err != nil {
			return e, false, err
		}
		if blank(e.text) {
			e.text = nil
		}
	}
	e.length = min(e.length, 10)
	return e, true, nil
}
