package preview

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"rise/internal/term"
)

// OpenLinkMsg asks for a link to be opened. URL is the raw target from the
// file; the receiver decides whether it is safe.
type OpenLinkMsg struct{ URL string }

const (
	wheelRows   = 3
	marginFrom  = 20 // from this width on, one blank column on each side
	noFocus     = -1
	noLineAsked = -1
)

// Preview is the scrolling view of a Document.
type Preview struct {
	theme         term.Theme
	width, height int
	doc           *Document
	top           int // first visible row
	focus         int // index of the focused link in the document, or noFocus
	// asked is the source line last requested by ScrollToLine. It stays in
	// force across new documents until the user scrolls.
	asked  int
	styles map[style]lipgloss.Style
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

func (p *Preview) margin() int {
	if p.width >= marginFrom {
		return 1
	}
	return 0
}

// ContentWidth is the width to render documents at.
func (p *Preview) ContentWidth() int { return max(p.width-1-2*p.margin(), 0) }

// SetDocument shows d, keeping the current source line at the top.
func (p *Preview) SetDocument(d *Document) {
	old := p.doc
	url := ""
	if l, _ := p.linkAt(p.focus); l != nil {
		url = l.url
	}
	p.doc, p.styles = d, nil
	if l, _ := p.linkAt(p.focus); l == nil || l.url != url {
		p.focus = noFocus
	}
	switch {
	case d == nil:
		p.top = 0
	case p.asked != noLineAsked:
		p.scrollTo(d.rowFor(p.asked))
	case old != nil:
		// A long line covers many rows: keep the position within it too.
		line := old.lineAt(p.top)
		from, to := old.rowFor(line), d.rowFor(line)
		into := max(p.top-from, 0)
		p.scrollTo(to + min(into*d.sameLine(to)/old.sameLine(from), d.sameLine(to)-1))
	}
}

func (p *Preview) scrollTo(row int) {
	p.top = 0
	if p.doc != nil {
		p.top = max(min(row, p.doc.rows-max(p.height, 1)), 0)
	}
}

// userScroll moves by the user's request, which ends any earlier one.
func (p *Preview) userScroll(row int) {
	p.asked = noLineAsked
	p.scrollTo(row)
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
	p.asked = max(line, 0)
	if p.doc != nil {
		p.scrollTo(p.doc.rowFor(p.asked))
	}
}

// Update handles scrolling and links.
func (p *Preview) Update(msg tea.Msg) tea.Cmd {
	if p.doc == nil {
		return nil
	}
	page := max(p.height-1, 1)
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "up":
			p.userScroll(p.top - 1)
		case "down":
			p.userScroll(p.top + 1)
		case "pgup":
			p.userScroll(p.top - page)
		case "pgdown", "space":
			p.userScroll(p.top + page)
		case "home":
			p.userScroll(0)
		case "end":
			p.userScroll(p.doc.rows)
		case "tab":
			p.moveFocus(1)
		case "shift+tab":
			p.moveFocus(-1)
		case "enter":
			// Only a link the user can see may be opened.
			if l, row := p.linkAt(p.focus); l != nil && p.visible(row) {
				return open(l.url)
			}
		}
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelUp:
			p.userScroll(p.top - wheelRows)
		case tea.MouseWheelDown:
			p.userScroll(p.top + wheelRows)
		}
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return nil
		}
		if i := p.linkUnder(msg.X, msg.Y); i != noFocus {
			p.focus = i
			l, _ := p.linkAt(i)
			return open(l.url)
		}
	}
	return nil
}

func open(url string) tea.Cmd {
	return func() tea.Msg { return OpenLinkMsg{URL: url} }
}

func (p *Preview) visible(row int) bool { return row >= p.top && row < p.top+p.height }

// linkAt returns link i of the document and its first row, or nil.
func (p *Preview) linkAt(i int) (*link, int) {
	if p.doc == nil || i < 0 || i >= p.doc.links {
		return nil, 0
	}
	bs := p.doc.blocks
	lo, hi := 0, len(bs)-1
	for lo < hi { // the last block that starts at or before link i
		if mid := (lo + hi + 1) / 2; bs[mid].firstLink <= i {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	l := &bs[lo].links[i-bs[lo].firstLink]
	return l, bs[lo].top + int(l.row)
}

// moveFocus goes to the next link in direction dir. When the focused link is
// out of sight, it starts from the visible rows instead. It wraps around.
func (p *Preview) moveFocus(dir int) {
	n := p.doc.links
	if n == 0 {
		return
	}
	next := p.focus + dir
	if l, row := p.linkAt(p.focus); l == nil || !p.visible(row) {
		// Binary search for the first link at or below the top row, or for
		// a backward move, the first one below the view.
		from := p.top
		if dir < 0 {
			from = p.top + p.height
		}
		lo, hi := 0, n
		for lo < hi {
			mid := (lo + hi) / 2
			if _, row := p.linkAt(mid); row < from {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		next = lo
		if dir < 0 {
			next--
		}
	}
	p.focus = (next + n) % n
	if _, row := p.linkAt(p.focus); row < p.top {
		p.userScroll(row)
	} else if !p.visible(row) {
		p.userScroll(row - p.height + 1)
	}
}

// linkUnder returns the link drawn at a cell of the view, or noFocus.
func (p *Preview) linkUnder(x, y int) int {
	if x < 0 || x >= p.width-1 || y < 0 || y >= p.height {
		return noFocus
	}
	i, inner := p.doc.find(p.top + y)
	if i < 0 || inner >= len(p.doc.blocks[i].rows) {
		return noFocus
	}
	b := p.doc.blocks[i]
	x -= p.margin() + int(b.left)
	if x < 0 {
		return noFocus
	}
	for _, s := range b.rows[inner].spans {
		if x < int(s.w) {
			if s.link == 0 {
				return noFocus
			}
			return b.firstLink + int(s.link) - 1
		}
		x -= int(s.w)
	}
	return noFocus
}

// View draws exactly the size given to SetSize.
func (p *Preview) View() string {
	total := 0
	if p.doc != nil {
		total = p.doc.rows
	}
	bar := term.Scrollbar(p.theme, p.height, total, p.top)
	lines := make([]string, p.height)
	if p.width == 0 {
		return strings.Join(lines, "\n")
	}
	for y := range lines {
		lines[y] = term.Fit(p.row(p.top+y), p.width-1) + bar[y]
	}
	return strings.Join(lines, "\n")
}

func (p *Preview) row(y int) string {
	if p.doc == nil || y >= p.doc.rows {
		return ""
	}
	i, inner := p.doc.find(y)
	if i < 0 || inner >= len(p.doc.blocks[i].rows) {
		return ""
	}
	blk := p.doc.blocks[i]
	var b strings.Builder
	b.WriteString(strings.Repeat(" ", p.margin()+int(blk.left)))
	for _, s := range blk.rows[inner].spans {
		switch {
		case s.link > 0 && blk.firstLink+int(s.link)-1 == p.focus:
			b.WriteString(p.doc.theme.LinkFocus.Render(s.text))
		case s.sty&^sVerbatim == 0:
			b.WriteString(s.text)
		default:
			b.WriteString(p.style(s.sty).Render(s.text))
		}
	}
	return b.String()
}

// style combines the theme styles of every meaning in s. The first one that
// sets a color wins.
func (p *Preview) style(s style) lipgloss.Style {
	s &^= sVerbatim
	if st, ok := p.styles[s]; ok {
		return st
	}
	t := p.doc.theme
	st := lipgloss.NewStyle()
	for _, m := range []struct {
		bit style
		sty lipgloss.Style
	}{
		{sLink, t.Link}, {sCode, t.Code}, {sMath, t.Math}, {sAccent, t.Accent},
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
