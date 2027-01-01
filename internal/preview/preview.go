package preview

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// OpenLinkMsg asks for a link to be opened. URL is the raw target from the
// file; the receiver decides whether it is safe. From is the view it was
// clicked in, since another one may be on the screen by now.
type OpenLinkMsg struct {
	URL  string
	From *Preview
}

// TickMsg asks for the check box at a byte offset of the rendered text to be
// turned on or off.
type TickMsg struct {
	Offset int
	From   *Preview
}

// CopyMsg asks for the text of a code block to be copied.
type CopyMsg struct {
	Text string
	From *Preview
}

// SeekMsg goes on with a search for the next link that takes longer than one
// key press may. Pass it to Update. It does nothing when it comes too late or
// belongs to another Preview.
type SeekMsg struct {
	view *Preview
	n    int
}

// seekLimit is how long one Update may look for a link.
var seekLimit = 10 * time.Millisecond

// search is a search for a link that is not finished.
type search struct {
	dir  int // 0 for none
	next linkID
	left int // sections still to go through
}

const (
	wheelRows   = 3
	marginFrom  = 20 // from this width on, one blank column on each side
	noLineAsked = -1
)

// Preview is the scrolling view of a Document.
type Preview struct {
	theme         term.Theme
	width, height int
	doc           *Document
	empty         bool   // doc has no rows
	top           place  // first visible row
	focus         linkID // the focused link, or noFocus
	// asked is the source line last requested by ScrollToLine. It stays in
	// force across new documents until the user scrolls.
	asked  int
	colors palette

	search  search
	searchN int // number of the SeekMsg that may go on with it

	sourceLines int
	noNumbers   bool
}

// New returns an empty view.
func New(theme term.Theme) *Preview {
	return &Preview{theme: theme, focus: noFocus, asked: noLineAsked}
}

// SetSize sets the size of the whole view, scrollbar included. The document
// keeps its old layout until SetDocument gets one for the new ContentWidth.
func (p *Preview) SetSize(width, height int) {
	p.width, p.height = max(width, 0), max(height, 0)
	p.scrollTo(p.top)
}

// SetSourceLines sets the number of lines in the file, which decides how wide
// the line-number column is. Set it before asking for ContentWidth.
func (p *Preview) SetSourceLines(n int) { p.sourceLines = n }

// SetLineNumbers shows or hides the line-number column. It is on by default.
// Like a new size, it changes ContentWidth.
func (p *Preview) SetLineNumbers(on bool) { p.noNumbers = !on }

func (p *Preview) gutter() int {
	if p.noNumbers {
		return 0
	}
	return term.GutterWidth(p.sourceLines, p.width)
}

// margins returns the blank columns around the content. The line-number column
// ends with one, so that the text starts where it does in the editor.
func (p *Preview) margins() (left, right int) {
	switch {
	case p.gutter() > 0:
		return 0, 1
	case p.width >= marginFrom:
		return 1, 1
	}
	return 0, 0
}

// ContentWidth is the width to render documents at.
func (p *Preview) ContentWidth() int {
	left, right := p.margins()
	return max(p.width-1-p.gutter()-left-right, 0)
}

// Empty reports whether the document has nothing to show, though its source may
// hold text, such as link definitions.
func (p *Preview) Empty() bool { return p.empty }

// SetDocument shows d, keeping the current source line at the top.
func (p *Preview) SetDocument(d *Document) {
	p.search = search{}
	old, oldTop := p.doc, p.top
	var focus link
	if old != nil {
		if l, _ := old.link(p.focus); l != nil {
			focus = *l
		}
	}
	p.doc, p.empty = d, false
	if d != nil {
		p.empty = d.below(place{}, 1) == 0
		p.colors = palette{theme: d.theme}
		d.forgetPictures() // some may have arrived while it was rendered
	}
	if d == nil {
		p.top, p.focus = place{}, noFocus
		return
	}
	if p.focus != noFocus {
		if l, _ := d.link(p.focus); l == nil || !l.same(&focus) {
			p.focus = noFocus
		}
	}
	switch {
	case p.asked != noLineAsked:
		p.scrollTo(d.placeFor(p.asked))
	case old != nil && len(old.sections) > 0 && len(d.sections) > 0:
		// A long line covers many rows: keep the position within it too.
		line := old.lineAt(oldTop)
		from, to := old.placeFor(line), d.placeFor(line)
		into := 0
		if from.sec == oldTop.sec {
			into = max(oldTop.row-from.row, 0)
		}
		before, now := old.lay(from.sec).sameLine(from.row), d.lay(to.sec).sameLine(to.row)
		to.row += min(into*now/before, now-1)
		p.scrollTo(to)
	default:
		p.scrollTo(place{})
	}
}

func (p *Preview) scrollTo(to place) {
	p.top = place{}
	if p.doc != nil {
		p.top = p.doc.clamp(to, p.height)
		p.doc.trim(p.top.sec, p.top.sec)
	}
}

// userScroll moves by the user's request, which ends any earlier one.
func (p *Preview) userScroll(to place) {
	p.asked = noLineAsked
	p.scrollTo(to)
}

// TopLine returns the source line of the first visible row.
func (p *Preview) TopLine() int {
	if p.doc == nil {
		return max(p.asked, 0)
	}
	return p.doc.lineAt(p.top)
}

// ScrollToLine puts the nearest block at or before line at the top.
func (p *Preview) ScrollToLine(line int) {
	p.asked, p.search = max(line, 0), search{}
	if p.doc != nil {
		p.scrollTo(p.doc.placeFor(p.asked))
	}
}

// Update handles scrolling and links.
func (p *Preview) Update(msg tea.Msg) tea.Cmd {
	if p.doc == nil {
		return nil
	}
	by := func(rows int) { p.userScroll(p.doc.move(p.top, rows)) }
	page := max(p.height-1, 1)
	switch msg := msg.(type) {
	case SeekMsg:
		if msg.view == p && msg.n == p.searchN && p.search.dir != 0 {
			return p.seek()
		}
	case tea.KeyPressMsg:
		key := msg.String()
		if key != "tab" && key != "shift+tab" {
			p.search = search{}
		}
		switch key {
		case "up":
			by(-1)
		case "down":
			by(1)
		case "pgup":
			by(-page)
		case "pgdown", "space":
			by(page)
		case "home":
			p.userScroll(place{})
		case "end":
			p.userScroll(p.doc.bottom(max(p.height, 1)))
		case "tab":
			return p.moveFocus(1)
		case "shift+tab":
			return p.moveFocus(-1)
		case "enter":
			// Only a link the user can see may be opened.
			if l, at := p.doc.link(p.focus); l != nil && p.visible(at) {
				return p.follow(l)
			}
		}
	case tea.MouseWheelMsg:
		p.search = search{}
		switch msg.Button {
		case tea.MouseWheelUp:
			by(-wheelRows)
		case tea.MouseWheelDown:
			by(wheelRows)
		}
	case tea.MouseClickMsg:
		p.search = search{}
		if msg.Button != tea.MouseLeft {
			return nil
		}
		if id := p.linkUnder(msg.X, msg.Y); id != noFocus {
			p.focus = id
			l, _ := p.doc.link(id)
			return p.follow(l)
		}
	}
	return nil
}

// follow does what l is for.
func (p *Preview) follow(l *link) tea.Cmd {
	d, at := p.doc, *l
	return func() tea.Msg {
		switch at.act {
		case actTick:
			return TickMsg{int(at.pos), p}
		case actCopy:
			if code := d.ix.codeAt(at.pos); code != "" {
				return CopyMsg{code, p}
			}
			return nil
		}
		return OpenLinkMsg{URL: at.url, From: p}
	}
}

func (p *Preview) visible(at place) bool {
	n := p.doc.distance(p.top, at, p.height)
	return n >= 0 && n < p.height
}

// moveFocus goes to the next link in direction dir. When the focused link is
// out of sight, it starts from the visible rows instead. It wraps around. If
// that search is still going on, it only goes on with it.
func (p *Preview) moveFocus(dir int) tea.Cmd {
	d := p.doc
	if len(d.sections) == 0 {
		return nil
	}
	if p.search.dir == dir {
		return p.seek()
	}
	next := linkID{p.focus.sec, p.focus.i + dir}
	if l, at := d.link(p.focus); l == nil || !p.visible(at) {
		// The first link at or below the top row, or for a backward move, the
		// last one above the end of the view.
		from := p.top
		if dir < 0 {
			from.row += p.height
			for from.sec < len(d.sections)-1 && from.row >= d.lay(from.sec).rows {
				from = place{from.sec + 1, from.row - d.lay(from.sec).rows}
			}
		}
		next = linkID{sec: from.sec}
		for next.i < d.links(from.sec) {
			if _, at := d.link(next); !at.before(from) {
				break
			}
			next.i++
		}
		if dir < 0 {
			next.i--
		}
	}
	p.search = search{dir, next, len(d.sections) + 1}
	return p.seek()
}

// seek goes on with the search. It returns a command for the rest of it if
// that takes too long. Until then, the focus stays where it was.
func (p *Preview) seek() tea.Cmd {
	d := p.doc
	if !d.seek(&p.search, p.top.sec, time.Now().Add(seekLimit)) {
		p.searchN++
		msg := SeekMsg{p, p.searchN}
		return func() tea.Msg { return msg }
	}
	p.focus, p.search = p.search.next, search{}
	if p.focus == noFocus {
		return nil
	}
	if _, at := d.link(p.focus); at.before(p.top) {
		p.userScroll(at)
	} else if !p.visible(at) {
		p.userScroll(d.move(at, 1-p.height))
	}
	return nil
}

// linkUnder returns the link drawn at a cell of the view, or noFocus.
func (p *Preview) linkUnder(x, y int) linkID {
	d := p.doc
	if x < 0 || x >= p.width-1 || y < 0 || y >= p.height || len(d.sections) == 0 || d.below(p.top, y+1) <= y {
		return noFocus
	}
	at := d.move(p.top, y)
	b, r := d.lay(at.sec).row(at.row)
	if r == nil {
		return noFocus
	}
	left, _ := p.margins()
	x -= p.gutter() + left + int(b.left)
	if x < 0 {
		return noFocus
	}
	for _, s := range r.spans {
		if x < int(s.w) {
			if s.link == 0 {
				return noFocus
			}
			return linkID{at.sec, b.firstLink + int(s.link) - 1}
		}
		x -= int(s.w)
	}
	return noFocus
}

// View draws exactly the size given to SetSize.
func (p *Preview) View() string {
	lines := make([]string, p.height)
	if p.width == 0 {
		return strings.Join(lines, "\n")
	}
	gutter, y := p.gutter(), 0
	above, total := 0, 0
	if p.doc != nil {
		at := p.top
		p.doc.painter.begin()
		for ; at.sec < len(p.doc.sections) && y < p.height; at = (place{at.sec + 1, 0}) {
			body := p.doc.lay(at.sec)
			for ; at.row < body.rows && y < p.height; at.row++ {
				b, r := body.row(at.row)
				var code []span
				if r != nil && r.code > 0 {
					code = p.doc.painter.code(at, b, r)
				}
				lines[y] = p.row(at.sec, b, r, gutter, code)
				y++
			}
			if y == p.height && at.row < body.rows {
				break
			}
		}
		more := p.doc.below(at, 1) > 0
		above, total = p.doc.extent(p.top)
		if more {
			total = max(total, above+p.height+1) // estimates can be too low
		}
		p.doc.trim(p.top.sec, at.sec)
	}
	bar := term.Scrollbar(p.theme, p.height, total, above)
	for i := range lines {
		if i >= y {
			lines[i] = term.Gutter(p.theme, gutter, -1, false)
		}
		lines[i] = term.Fit(lines[i], p.width-1) + bar[i]
	}
	return strings.Join(lines, "\n")
}

// row draws one row of a section. It is blank when r is nil. Colored code, if
// there is any, takes the place of the last span.
func (p *Preview) row(sec int, blk *placed, r *row, gutter int, code []span) string {
	if r == nil {
		return term.Gutter(p.theme, gutter, -1, false)
	}
	line := -1
	if r.num {
		line = blk.line + int(r.line)
	}
	left, _ := p.margins()
	var b strings.Builder
	b.WriteString(term.Gutter(p.theme, gutter, line, false))
	b.WriteString(strings.Repeat(" ", left+int(blk.left)))
	for _, s := range p.colors.spans(r, code) {
		if s.link > 0 && p.focus == (linkID{sec, blk.firstLink + int(s.link) - 1}) {
			b.WriteString(p.doc.theme.LinkFocus.Render(s.text))
		} else {
			b.WriteString(p.colors.draw(s))
		}
	}
	return b.String()
}

// palette turns spans into text with escape codes.
type palette struct {
	theme  term.Theme
	styles map[style]lipgloss.Style
}

// spans returns what to draw for a row, where colored code takes the place of
// the last span.
func (p *palette) spans(r *row, code []span) []span {
	if len(code) == 0 || len(r.spans) == 0 {
		return r.spans
	}
	last := len(r.spans) - 1
	return append(r.spans[:last:last], code...)
}

func (p *palette) draw(s span) string {
	if s.sty&^sVerbatim == 0 {
		return s.text
	}
	return p.style(s.sty).Render(s.text)
}

// style combines the theme styles of every meaning in s. The first one that
// sets a color wins.
func (p *palette) style(s style) lipgloss.Style {
	s &^= sVerbatim
	if st, ok := p.styles[s]; ok {
		return st
	}
	t := p.theme
	st := lipgloss.NewStyle()
	for _, m := range []struct {
		bit style
		sty lipgloss.Style
	}{
		{sKeyword, t.Keyword}, {sString, t.String}, {sComment, t.Comment},
		{sNumber, t.Number}, {sFunction, t.Function}, {sType, t.Type},
		{sCode, t.Code}, {sLink, t.Link}, {sMath, t.Math}, {sAccent, t.Accent},
		{sHeading, t.Heading}, {sQuote, t.Quote}, {sRule, t.Rule}, {sMuted, t.Muted},
		{sStrong, t.Strong}, {sEmphasis, t.Emphasis}, {sStrike, t.Strike}, {sMark, t.Mark},
	} {
		if s&m.bit != 0 {
			st = st.Inherit(m.sty)
		}
	}
	if p.styles == nil {
		p.styles = map[style]lipgloss.Style{}
	}
	p.styles[s] = st
	return st
}
