package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/mdfind"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// This file is the page that rise starts with when no file is named: the
// Markdown files of a folder. While m.atHome is set, it takes the place of the
// current tab, which stays as it is behind it.

// searchStep is how long the search runs before its files are shown.
const searchStep = 100 * time.Millisecond

type home struct {
	dir   string
	files []homeFile // newest first
	shown []int      // those that match, best first
	sel   int
	moved bool // the user chose an entry, so it stays selected

	input   textinput.Model
	finding bool // the keyboard goes to input

	id       int // a search that was replaced has an older one
	scanning bool
	again    []homeFile // found by a repeated search; they replace files at its end
	repeated bool
	limit    mdfind.Limit
	err      error

	last config.Session // the tabs of the last time
	used bool           // they were opened
}

type homeFile struct {
	path  string // relative to dir
	label string // safe to draw
	lower string
	mod   time.Time
}

type homeMsg struct {
	id    int
	files []homeFile
	done  bool
	limit mdfind.Limit
	err   error
	next  *mdfind.Search
}

// Home returns the program showing the Markdown files in dir.
func Home(store *config.Store, dir string) *Model {
	m := New(store)
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	m.home = &home{dir: dir, input: newInput(m.theme)}
	if m.config.RestoreTabs {
		m.home.last = store.Session()
	}
	m.atHome = true
	return m
}

// searchHome looks for files. Those already listed stay until it is done.
func (m *Model) searchHome() tea.Cmd {
	h := m.home
	h.id++
	h.scanning, h.repeated, h.again = true, len(h.files) > 0, nil
	return nextFiles(h.id, mdfind.New(h.dir))
}

func nextFiles(id int, s *mdfind.Search) tea.Cmd {
	return func() tea.Msg {
		files, done := s.Next(searchStep)
		msg := homeMsg{id: id, done: done, limit: s.Limit(), err: s.Err(), next: s}
		for _, f := range files {
			label := oneLine(filepath.ToSlash(f.Path))
			msg.files = append(msg.files, homeFile{f.Path, label, strings.ToLower(label), f.Mod})
		}
		return msg
	}
}

func (m *Model) filesFound(msg homeMsg) tea.Cmd {
	h := m.home
	if h == nil || msg.id != h.id {
		if msg.next != nil {
			msg.next.Close()
		}
		return nil
	}
	if h.repeated {
		h.again = append(h.again, msg.files...)
	} else {
		h.set(append(h.files, msg.files...))
	}
	if !msg.done {
		return nextFiles(h.id, msg.next)
	}
	h.scanning, h.limit, h.err = false, msg.limit, msg.err
	if h.repeated {
		h.set(h.again)
		h.again = nil
	}
	return nil
}

// set replaces the files and keeps the selection on the same one.
func (h *home) set(files []homeFile) {
	at, moved := h.selected(), h.moved
	slices.SortStableFunc(files, func(a, b homeFile) int {
		if c := b.mod.Compare(a.mod); c != 0 {
			return c
		}
		return strings.Compare(a.lower, b.lower)
	})
	h.files = files
	h.filter()
	if at == nil || !moved {
		return
	}
	for i, n := range h.shown {
		if h.files[n].path == at.path {
			h.sel, h.moved = i, true
		}
	}
}

// filter keeps the files that contain the typed letters in order. Those that
// contain them side by side come first.
func (h *home) filter() {
	h.sel, h.moved, h.shown = 0, false, h.shown[:0]
	want := strings.ToLower(strings.TrimSpace(h.input.Value()))
	var loose []int
	for i, f := range h.files {
		if strings.Contains(f.lower, want) {
			h.shown = append(h.shown, i)
		} else if inOrder(f.lower, want) {
			loose = append(loose, i)
		}
	}
	h.shown = append(h.shown, loose...)
}

func (h *home) selected() *homeFile {
	if h.sel >= len(h.shown) {
		return nil
	}
	return &h.files[h.shown[h.sel]]
}

func (h *home) move(by int) {
	h.sel = max(0, min(h.sel+by, len(h.shown)-1))
	h.moved = true
}

// blank reports whether t is an untitled tab that nobody has used.
func (t *tab) blank() bool {
	return t.file.Path == "" && t.ed.Text() == "" && !t.ed.Dirty() && !t.saving
}

// openTabs is how many tabs are behind the list.
func (m *Model) openTabs() (n int) {
	for _, t := range m.tabs {
		if !t.blank() {
			n++
		}
	}
	return n
}

// goHome goes back to the list. A file that was only read is closed, or each
// one would leave a tab behind.
func (m *Model) goHome() tea.Cmd {
	if t := m.tab; t.listed && t.ed.Version() == t.listedVer && !t.unsaved() && !t.saving {
		m.remove(t)
	}
	m.atHome, m.dragging = true, false
	m.resize()
	return m.searchHome()
}

// nothingYet reports whether the list was left for a new or empty file, and
// nothing has been typed there. Esc then leads back from Edit, too.
func (m *Model) nothingYet() bool {
	return m.home != nil && m.mode == modeEdit && !m.find.open && !m.ed.Dirty() && !m.saving &&
		(m.file.Path == "" || m.listed && m.noText && m.ed.Version() == m.listedVer)
}

// leaveHome shows the current tab.
func (m *Model) leaveHome() {
	m.atHome = false
	m.resize()
}

func (m *Model) openSelected() tea.Cmd {
	f := m.home.selected()
	if f == nil {
		return nil
	}
	m.home.moved = true // so that it is selected again later
	return m.load(filepath.Join(m.home.dir, f.path), true)
}

func (m *Model) newFromHome() tea.Cmd {
	for _, t := range m.tabs {
		if t.blank() {
			m.choose(t)
			if m.mode == modePreview {
				m.toggle(modeEdit)
			}
			return nil
		}
	}
	return m.newTab()
}

var homeKeys = struct{ Open, Find, Last, New, Back key.Binding }{
	Open: bind("Enter", "Open the selected file", "enter"),
	Find: bind("/", "Find a file by its name", "/"),
	Last: bind("T", "Open the tabs of the last time", "t", "T"),
	New:  bind("N", "Start a new file", "n", "N", "ctrl+n"),
	Back: bind("Esc", "Back to the open tabs", "esc"),
}

func (m *Model) homeKey(msg tea.KeyPressMsg, held bool) tea.Cmd {
	h := m.home
	page := m.homeShape().page
	for _, c := range commands {
		// The others are about a tab, and none can be seen.
		if name := c.key.Help().Key; (name == "Ctrl+O" || name == "Ctrl+G" || name == "Ctrl+Q") && key.Matches(msg, c.key) {
			return c.run(m)
		}
	}
	switch msg.String() {
	case "up":
		h.move(-1)
		return nil
	case "down":
		h.move(1)
		return nil
	case "pgup":
		h.move(-page)
		return nil
	case "pgdown":
		h.move(page)
		return nil
	case "enter":
		if held || page == 0 { // never open what is not drawn
			return nil
		}
		return m.openSelected()
	}
	if h.finding {
		switch {
		case msg.String() == "esc":
			h.finding = false
			h.input.Blur()
			h.input.SetValue("")
			at := h.selected()
			h.filter()
			for i, n := range h.shown {
				if at != nil && h.files[n].path == at.path {
					h.sel, h.moved = i, true
				}
			}
			return nil
		case key.Matches(msg, keys.Paste):
			return m.paste()
		}
		msg.Text = term.Clean(msg.Text)
		return m.updateInput(msg)
	}
	switch {
	case msg.String() == "left":
		h.move(-page)
	case msg.String() == "right":
		h.move(page)
	case msg.String() == "home":
		h.move(-len(h.shown))
	case msg.String() == "end":
		h.move(len(h.shown))
	case key.Matches(msg, keys.PreviewHelp):
		return m.help()
	case key.Matches(msg, homeKeys.Find):
		h.finding = true
		return h.input.Focus()
	case key.Matches(msg, homeKeys.New):
		if held {
			return nil
		}
		return m.newFromHome()
	case key.Matches(msg, homeKeys.Last):
		if held {
			return nil
		}
		return m.openLast()
	case key.Matches(msg, homeKeys.Back):
		if !held && m.openTabs() > 0 {
			for _, t := range slices.Backward(m.tabs) {
				if m.tab.blank() && !t.blank() {
					m.choose(t)
				}
			}
			m.leaveHome()
		}
	}
	return nil
}

func (m *Model) homeMouse(p tea.Mouse, click bool, wheel int) tea.Cmd {
	if wheel != 0 {
		m.home.move(wheel / 3)
	}
	if !click {
		return nil
	}
	s := m.homeShape()
	row := p.Y - s.top
	if row < 0 || s.page == 0 || row%s.each >= min(s.each, 2) || row/s.each >= s.page {
		return nil
	}
	h := m.home
	if i := h.sel/s.page*s.page + row/s.each; i < len(h.shown) {
		h.sel = i
		return m.openSelected()
	}
	return nil
}

// homeShape says how the page is divided.
type homeShape struct {
	top    int  // first row of the list
	page   int  // entries shown at once
	each   int  // rows for an entry
	status int  // row of the count or the text field, or -1
	dots   int  // row of the page dots, or -1
	hints  int  // row of the keys, or -1
	dates  bool // on a row of their own
}

func (m *Model) homeShape() homeShape {
	h := m.height
	switch {
	case h >= 14: // title, blank, count, blank, list, dots, blank, keys
		return homeShape{top: 4, page: (h - 7) / 3, each: 3, status: 2, dots: h - 3, hints: h - 1, dates: true}
	case h >= 5: // title, count, list, keys
		return homeShape{top: 2, page: h - 3, each: 1, status: 1, dots: -1, hints: h - 1}
	case h >= 2:
		return homeShape{top: 1, page: h - 1, each: 1, status: 0, dots: -1, hints: -1}
	}
	return homeShape{page: h, each: 1, status: -1, dots: -1, hints: -1}
}

// homeView draws the page, exactly as large as the screen. The cursor is only
// there while a name is typed.
func (m *Model) homeView() (string, *tea.Cursor) {
	h, s, t := m.home, m.homeShape(), m.theme
	rows := make([]string, m.height)
	var cursor *tea.Cursor

	if s.status != 0 && s.top > 0 {
		name := t.Active.Render(" rise ")
		rows[0] = "  " + name + "  " + t.Muted.Render(keepEnd(oneLine(h.dir), m.width-12))
	}
	if s.status >= 0 {
		if h.finding {
			rows[s.status] = "  Find: " + h.input.View()
			if c := h.input.Cursor(); c != nil {
				cursor = tea.NewCursor(min(8+c.X, max(0, m.width-1)), s.status)
			}
		} else {
			rows[s.status] = "  " + t.Muted.Render(h.status())
		}
	}

	if len(h.shown) == 0 && s.page > 0 {
		say := "Looking for Markdown files…"
		switch {
		case h.input.Value() != "":
			say = "No file matches"
		case h.err != nil:
			say = oneLine("Cannot read this folder: " + plainError(h.err))
		case !h.scanning:
			say = "No Markdown files here"
		}
		rows[s.top] = "  " + say
	}
	if s.page > 0 {
		first := h.sel / s.page * s.page
		want := strings.ToLower(strings.TrimSpace(h.input.Value()))
		for i := first; i < min(first+s.page, len(h.shown)); i++ {
			f, y := &h.files[h.shown[i]], s.top+(i-first)*s.each
			when := ago(f.mod, m.now())
			bar, style, whenStyle := "  ", t.Text, t.Muted
			if i == h.sel {
				bar, style, whenStyle = t.Accent.Render("┃")+" ", t.Strong, t.Accent
			}
			if s.dates {
				rows[y] = "  " + bar + underlined(f.label, want, m.width-5, style)
				rows[y+1] = "  " + bar + whenStyle.Render(when)
				continue
			}
			room := m.width - 5
			if w := lipgloss.Width(when) + 2; room >= lipgloss.Width(f.label)+w {
				name := term.Fit(underlined(f.label, want, room-w, style), room-w)
				rows[y] = "  " + bar + name + "  " + whenStyle.Render(when)
			} else {
				rows[y] = "  " + bar + underlined(f.label, want, room, style)
			}
		}
		if pages := (len(h.shown) + s.page - 1) / s.page; s.dots >= 0 && pages > 1 {
			rows[s.dots] = "  " + m.pageDots(h.sel/s.page, pages)
		}
	}
	if s.hints >= 0 {
		rows[s.hints] = "  " + m.homeHints(m.width-3)
	}
	// What just happened matters more than the keys or the title.
	if m.notice.text != "" {
		style := t.Text
		if m.notice.bad {
			style = t.Error
		}
		at := max(s.hints, 0)
		if s.hints < 0 {
			at = m.height - 1
		}
		rows[at] = "  " + style.Render(m.notice.text)
	}
	for i := range rows {
		rows[i] = term.Fit(rows[i], m.width)
	}
	return strings.Join(rows, "\n"), cursor
}

// plainError leaves out the path, which is on the screen already.
func plainError(err error) string {
	var p *os.PathError
	if errors.As(err, &p) {
		return p.Err.Error()
	}
	return err.Error()
}

func (h *home) status() string {
	n := plural(len(h.files), "file", "files")
	switch {
	case h.scanning && !h.repeated:
		return n + " so far…"
	case h.limit == mdfind.Files:
		return n + ". There are more; start rise in a folder further down"
	case h.limit == mdfind.Time:
		return n + ". The search took too long, so some may be missing"
	case h.limit == mdfind.Deep:
		return n + ". Very deep folders were left out"
	}
	return n
}

func (m *Model) pageDots(at, pages int) string {
	if 2*pages > m.width-4 || pages > 30 {
		return m.theme.Muted.Render("page " + strconv.Itoa(at+1) + " of " + strconv.Itoa(pages))
	}
	var dots []string
	for i := range pages {
		if i == at {
			dots = append(dots, "●")
		} else {
			dots = append(dots, m.theme.Muted.Render("○"))
		}
	}
	return strings.Join(dots, " ")
}

// homeHints lists the keys that do something now, as far as they fit.
func (m *Model) homeHints(width int) string {
	h := m.home
	hints := []string{"Enter open", "Esc clear", "? help"}
	if h.finding {
		hints = hints[:2]
	} else {
		hints = []string{"? help", "Enter open", "/ find"}
		if len(h.shown) == 0 {
			hints = []string{"? help"}
		}
		hints = append(hints, "N new file")
		if n := len(h.last.Tabs); n > 0 && !h.used {
			hints = append(hints, map[bool]string{true: "T last tab", false: "T last " + strconv.Itoa(n) + " tabs"}[n == 1])
		}
		if n := m.openTabs(); n > 0 {
			hints = append(hints, "Esc "+plural(n, "open tab", "open tabs"))
		}
		hints = append(hints, "Ctrl+O other files", "Ctrl+Q quit")
	}
	line := ""
	for _, s := range hints {
		if lipgloss.Width(line)+len(s)+3 > width && line != "" {
			break
		}
		if line != "" {
			line += "   "
		}
		line += s
	}
	return m.theme.Muted.Render(line)
}

// keepEnd cuts the start of a text that is too wide, since the end of a path
// says the most.
func keepEnd(s string, width int) string {
	if lipgloss.Width(s) <= width {
		return s
	}
	if width < 2 {
		return ""
	}
	cl := term.Clusters(s, 0)
	from, w := len(cl), 1
	for from > 0 && w+cl[from-1].Width <= width {
		from--
		w += cl[from].Width
	}
	if from == len(cl) {
		return "…"
	}
	return "…" + s[cl[from].Start:]
}

// underlined draws a name with the letters that were searched for underlined.
func underlined(label, want string, width int, style lipgloss.Style) string {
	label = keepEnd(label, width)
	if want == "" {
		return style.Render(label)
	}
	marked := style.Underline(true)
	// The letters stand side by side, or only in order.
	cl := term.Clusters(label, 0)
	hit := make([]bool, len(cl))
	if !markWhole(cl, hit, want) {
		rest := want
		for i, c := range cl {
			if l := strings.ToLower(c.Text); rest != "" && strings.HasPrefix(rest, l) {
				hit[i], rest = true, rest[len(l):]
			}
		}
	}
	var b strings.Builder
	for i := 0; i < len(cl); {
		j := i
		for j < len(cl) && hit[j] == hit[i] {
			j++
		}
		if s := label[cl[i].Start:cl[j-1].End]; hit[i] {
			b.WriteString(marked.Render(s))
		} else {
			b.WriteString(style.Render(s))
		}
		i = j
	}
	return b.String()
}

func markWhole(cl []term.Cluster, hit []bool, want string) bool {
	for i := range cl {
		rest, j := want, i
		for ; j < len(cl) && rest != ""; j++ {
			l := strings.ToLower(cl[j].Text)
			if !strings.HasPrefix(rest, l) {
				break
			}
			rest = rest[len(l):]
		}
		if rest == "" {
			for k := i; k < j; k++ {
				hit[k] = true
			}
			return true
		}
	}
	return false
}

// ago says when something happened.
func ago(t, now time.Time) string {
	d := now.Sub(t)
	day := func(t time.Time) int {
		y, m, d := t.Local().Date()
		return int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	}
	days := day(now) - day(t)
	switch {
	case d < -time.Minute || days >= 7:
		return t.Local().Format("2 Jan 2006")
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return plural(int(d/time.Minute), "minute", "minutes") + " ago"
	case days == 0:
		return plural(int(d/time.Hour), "hour", "hours") + " ago"
	case days == 1:
		return "yesterday"
	}
	return plural(days, "day", "days") + " ago"
}
