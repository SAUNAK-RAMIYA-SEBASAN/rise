// Package mermaid draws flowcharts and sequence diagrams with box characters.
//
// It draws a diagram completely or not at all: whatever it does not know for
// sure is an Error that says why. Nothing in a diagram can lead anywhere, so
// links, scripts and colors in it are ignored.
package mermaid

import (
	"html"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// Limits for one diagram. They keep the time to draw it well under the time a
// key press may take.
const (
	maxSource = 32 << 10
	maxNodes  = 150
	maxEdges  = 300
	maxPasses = 1500 // places where a line passes a row of boxes
	maxPeople = 40
	maxItems  = 600
	maxDepth  = 12 // frames in frames
	maxCells  = 200_000
	maxLabel  = 40 // lines in one text
)

// Kind says what a span shows.
type Kind uint8

const (
	Text Kind = iota
	Line
	Title
)

// Span is a piece of a row. Its text is safe to draw.
type Span struct {
	Text  string
	Width int // in cells
	Kind  Kind
}

// Error says why a diagram is not drawn. The reason never contains text from
// the diagram.
type Error struct {
	Reason string
	Line   int // the line it is about, from 0, or -1
}

func (e *Error) Error() string { return e.Reason }

var errWide = &Error{"it is wider than the window", -1}
var errLarge = &Error{"it is too large", -1}
var errWork = &Error{"it would take too long", -1}
var errMany = &Error{"there are too many large diagrams in this part", -1}
var errTangled = &Error{"its lines would get tangled", -1}

// MaxWork is how much work one diagram may take. Ordinary ones need a
// hundredth of it.
const MaxWork = 700_000

// spend pays for work before it is done. It reports false if there is not
// enough left.
func spend(work *int, n int) bool {
	*work -= n
	return *work >= 0
}

// Draw draws src in at most width cells. It takes its work off what is left in
// work, and gives up when that or MaxWork is used up. This way, the time for
// many diagrams has a limit as well.
func Draw(src string, width int, work *int) ([][]Span, error) {
	most := min(MaxWork, *work)
	left := most
	rows, err := draw(src, width, &left)
	*work -= most - max(left, 0)
	if err == errWork && most < MaxWork { // alone, it might have been drawn
		err = errMany
	}
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func draw(src string, width int, work *int) ([][]Span, *Error) {
	if !spend(work, 1000+len(src)) {
		return nil, errWork
	}
	if len(src) > maxSource {
		return nil, errLarge
	}
	src = strings.ReplaceAll(strings.ReplaceAll(src, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(directives(src), "\n")
	title, first, err := front(lines)
	if err != nil {
		return nil, err
	}
	for i, l := range lines {
		if i < first || strings.HasPrefix(strings.TrimSpace(l), "%%") {
			lines[i] = ""
		}
	}
	for first < len(lines) && strings.TrimSpace(lines[first]) == "" {
		first++
	}
	if first == len(lines) {
		return nil, &Error{"it is empty", -1}
	}
	head := strings.TrimSpace(lines[first])
	word := head
	if i := strings.IndexAny(head, " \t;"); i >= 0 {
		word = head[:i]
	}
	var c *canvas
	switch word {
	case "graph", "flowchart":
		c, err = drawFlow(lines, first, width, work)
	case "sequenceDiagram":
		c, err = drawSequence(lines, first, &title, width, work)
	default:
		return nil, &Error{"only flowcharts and sequence diagrams are drawn", -1}
	}
	if err != nil {
		return nil, err
	}
	out, ok := c.rows()
	if !ok {
		return nil, errTangled
	}
	if title != "" {
		var top [][]Span
		for _, l := range wrap(message(title), width) {
			s := c.span(l, Title)
			if s.Width > width {
				return nil, errWide
			}
			top = append(top, []Span{s})
		}
		out = append(append(top, nil), out...)
	}
	return out, nil
}

// front reads the block between two lines of ---. Of what it may hold, only the
// title matters.
func front(lines []string) (title string, next int, err *Error) {
	i := 0
	for i < len(lines) && strings.TrimSpace(lines[i]) == "" {
		i++
	}
	if i == len(lines) || strings.TrimSpace(lines[i]) != "---" {
		return "", 0, nil
	}
	for j := i + 1; j < len(lines); j++ {
		if strings.TrimSpace(lines[j]) == "---" {
			return title, j + 1, nil
		}
		if t, ok := strings.CutPrefix(lines[j], "title:"); ok {
			title = quoted(t)
		}
	}
	return "", 0, &Error{"the part between the --- lines has no end", i}
}

var (
	breaks   = regexp.MustCompile(`(?i)<br\s*/?>`)
	rows     = regexp.MustCompile(`(?i)<br\s*/?>|\n`) // in flowcharts
	tags     = regexp.MustCompile(`</?[a-zA-Z][^<>]*>`)
	media    = regexp.MustCompile(`(?i)<(img|svg|script|style|iframe|object|video|audio)\b`)
	icons    = regexp.MustCompile(`\bfa[bklrs]?:fa-([a-z0-9-]+)\s*`)
	entities = regexp.MustCompile(`#\w{1,32};|&#?\w{1,32};`)
	wrapping = regexp.MustCompile(`^:?(no)?wrap:`)
)

// label turns a text of a flowchart into lines. They are still raw, so they
// must go through term.Clusters, which canvas.text does.
func label(s string) []string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = s[1 : len(s)-1]
	}
	if t := strings.TrimSpace(s); len(t) >= 2 && t[0] == '`' && t[len(t)-1] == '`' { // Markdown
		s = unmark(t[1 : len(t)-1])
	}
	lines := rows.Split(s, -1)
	for i, l := range lines {
		lines[i] = tags.ReplaceAllString(l, "")
	}
	if out := clean(lines, func(l string) string { return icons.ReplaceAllString(l, "") }); !blank(out) {
		return out
	}
	return clean(lines, func(l string) string { return icons.ReplaceAllString(l, "$1 ") }) // nothing but icons
}

// unmark takes the marks of emphasis out of Markdown, by the rules of
// CommonMark for which * and _ can open and close, and the backslashes that make
// them ordinary text.
func unmark(s string) string {
	type run struct {
		at, size, left int // left is how many of its marks stay
		opens, closes  bool
	}
	var runs []*run
	open := map[byte][]*run{}
	for i := 0; i < len(s); {
		c := s[i]
		if c == '\\' && i+1 < len(s) && s[i+1] < utf8.RuneSelf && (unicode.IsPunct(rune(s[i+1])) || unicode.IsSymbol(rune(s[i+1]))) {
			// Only the backslash goes. What follows is ordinary text.
			runs = append(runs, &run{at: i, size: 1})
			i += 2
			continue
		}
		if c != '*' && c != '_' {
			i++
			continue
		}
		r := &run{at: i}
		for i < len(s) && s[i] == c {
			i++
		}
		r.size = i - r.at
		r.left = r.size
		before, _ := utf8.DecodeLastRuneInString(s[:r.at])
		after, _ := utf8.DecodeRuneInString(s[i:])
		blankBefore, blankAfter := r.at == 0 || unicode.IsSpace(before), i == len(s) || unicode.IsSpace(after)
		mark := func(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }
		r.opens = !blankAfter && (!mark(after) || blankBefore || mark(before))
		r.closes = !blankBefore && (!mark(before) || blankAfter || mark(after))
		if c == '_' { // not within a word
			o, e := r.opens, r.closes
			r.opens = o && (!e || mark(before))
			r.closes = e && (!o || mark(after))
		}
		runs = append(runs, r)
		if r.closes {
			// Look back only so far, to keep the time in bounds.
			for k, tries := len(open[c])-1, 0; k >= 0 && r.left > 0 && tries < 50; tries++ {
				o := open[c][k]
				if (o.closes || r.opens) && (o.size+r.size)%3 == 0 && (o.size%3 != 0 || r.size%3 != 0) {
					k--
					continue
				}
				n := min(o.left, r.left, 2)
				o.left -= n
				r.left -= n
				// What was opened in between can no longer be closed.
				open[c] = open[c][:k+1]
				other := open['*'+'_'-c]
				for len(other) > 0 && other[len(other)-1].at > o.at {
					other = other[:len(other)-1]
				}
				open['*'+'_'-c] = other
				if o.left == 0 {
					open[c] = open[c][:k]
					k--
				}
			}
		}
		if r.opens && r.left > 0 {
			open[c] = append(open[c], r)
		}
	}
	var b strings.Builder
	at := 0
	for _, r := range runs {
		b.WriteString(s[at : r.at+r.left])
		at = r.at + r.size
	}
	return b.String() + s[at:]
}

// message is label for sequence diagrams, where quotes and tags are ordinary
// text.
func message(s string) []string {
	s = wrapping.ReplaceAllString(strings.TrimSpace(s), "")
	return clean(breaks.Split(s, -1), func(l string) string { return l })
}

func clean(lines []string, more func(string) string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		// Entities come last, so that an escaped < never becomes a tag.
		l = entities.ReplaceAllStringFunc(more(l), entity)
		out[i] = strings.Join(strings.Fields(l), " ")
	}
	for len(out) > 1 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return out
}

func blank(lines []string) bool {
	return !slices.ContainsFunc(lines, func(l string) bool { return l != "" })
}

// entity reads &name; and &#1; as in HTML, and #name; and #1; as Mermaid does.
func entity(s string) string {
	as := s
	if name := s[1:]; s[0] == '#' {
		as = "&" + name
		if strings.Trim(name, "0123456789") == ";" {
			as = "&#" + name
		}
	}
	if t := html.UnescapeString(as); t != as {
		return t
	}
	return s
}

// quoted takes matching quotes off a title.
func quoted(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

// directives blanks each %%{ ... }%%, which may take several lines and only
// says how things look.
func directives(s string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, "%%{")
		if i < 0 {
			break
		}
		if line := strings.TrimSpace(s[strings.LastIndexByte(s[:i], '\n')+1 : i]); strings.HasPrefix(line, "%%") {
			// It stands in a comment, which ends with its line.
			end := strings.IndexByte(s[i:], '\n')
			if end < 0 {
				break
			}
			b.WriteString(s[:i+end])
			s = s[i+end:]
			continue
		}
		n := strings.Index(s[i:], "}%%")
		if n < 0 {
			break
		}
		b.WriteString(s[:i])
		b.WriteString(strings.Repeat("\n", strings.Count(s[i:i+n], "\n")))
		s = s[i+n+3:]
	}
	return b.String() + s
}

func textWidth(s string) int {
	w := 0
	for _, c := range term.Clusters(s, 0) {
		w += c.Width
	}
	return w
}

func widest(lines []string) int {
	w := 0
	for _, l := range lines {
		w = max(w, textWidth(l))
	}
	return w
}

// wrap breaks lines between words. A longer word stays whole.
func wrap(lines []string, limit int) []string {
	var out []string
	for _, l := range lines {
		if textWidth(l) <= limit {
			out = append(out, l)
			continue
		}
		row, w := "", 0
		for _, word := range strings.Fields(l) {
			n := textWidth(word)
			if row != "" && w+1+n > limit {
				out, row, w = append(out, row), "", 0
			}
			if row != "" {
				row, w = row+" ", w+1
			}
			row, w = row+word, w+n
		}
		out = append(out, row)
	}
	return out
}
