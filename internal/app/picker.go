package app

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/preview"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

const (
	pickerWidth = 70
	pickerRows  = 14   // most entries shown at once
	maxEntries  = 5000 // most files listed from one folder
)

// picker is the searchable list behind the command palette, the outline and
// the open dialog.
type picker struct {
	title string
	id    int // a list that arrives late has an older id
	input textinput.Model
	items []item
	shown []int // indexes of items that match, best first
	sel   int
	top   int
	empty string // said when there is nothing to show
	// enter is called when no item matches, with the text typed.
	enter func(m *Model, text string) tea.Cmd
}

type item struct {
	label, detail string // both safe to draw
	link          bool   // detail says where it leads, so some of it is always shown
	path          string // of a recent file
	run           func(m *Model) tea.Cmd
}

func (m *Model) pick(title, empty string, items []item) tea.Cmd {
	p := &m.picker
	p.title, p.empty, p.items, p.enter = title, empty, items, nil
	p.id++
	p.input.SetValue("")
	p.filter()
	m.dialog = dialogPicker
	m.resize()
	return p.input.Focus()
}

// filter keeps the items that contain the typed letters in order. Those that
// contain them side by side come first.
func (p *picker) filter() {
	p.sel, p.top = 0, 0
	p.shown = p.shown[:0]
	want := strings.ToLower(strings.TrimSpace(p.input.Value()))
	var loose []int
	for i, it := range p.items {
		label := strings.ToLower(it.label)
		if strings.Contains(label, want) {
			p.shown = append(p.shown, i)
		} else if inOrder(label, want) {
			loose = append(loose, i)
		}
	}
	p.shown = append(p.shown, loose...)
}

// refilter filters again after items were added, and keeps the selection on the
// entry it was on.
func (p *picker) refilter() {
	at := -1
	if p.sel > 0 && p.sel < len(p.shown) {
		at = p.shown[p.sel]
	}
	p.filter()
	p.sel = max(0, slices.Index(p.shown, at))
}

func inOrder(text, want string) bool {
	for _, r := range want {
		_, rest, ok := strings.Cut(text, string(r))
		if !ok {
			return false
		}
		text = rest
	}
	return true
}

func (p *picker) move(by, rows int) {
	p.sel = max(0, min(p.sel+by, len(p.shown)-1))
	p.top = max(min(p.top, p.sel), p.sel-max(rows, 1)+1, 0)
}

// pickerRows is how many entries fit; dialogBox leaves out rows to match.
func (m *Model) pickerRows() int {
	switch h := m.height; {
	case h >= 6:
		return min(pickerRows, h-5)
	case h >= 4:
		return h - 3
	default:
		return max(0, h-1)
	}
}

func (m *Model) pickerKey(msg tea.KeyPressMsg) tea.Cmd {
	p := &m.picker
	switch msg.String() {
	case "esc", "ctrl+g":
		m.dialog = dialogNone
	case "ctrl+q":
		return m.leave(after{quit: true})
	case "up":
		p.move(-1, m.pickerRows())
	case "down":
		p.move(1, m.pickerRows())
	case "pgup":
		p.move(-m.pickerRows(), m.pickerRows())
	case "pgdown":
		p.move(m.pickerRows(), m.pickerRows())
	case "enter":
		return m.pickerEnter()
	case "ctrl+v":
		return m.paste()
	default:
		msg.Text = term.Clean(msg.Text)
		return m.updateInput(msg)
	}
	return nil
}

func (m *Model) pickerEnter() tea.Cmd {
	p := &m.picker
	text := strings.TrimSpace(p.input.Value())
	// A typed path wins over whatever happens to match it loosely.
	if p.enter != nil && text != "" && (len(p.shown) == 0 || strings.ContainsAny(text, `/\`)) {
		m.dialog = dialogNone
		return p.enter(m, text)
	}
	if len(p.shown) == 0 || m.pickerRows() == 0 { // never run what is not drawn
		return nil
	}
	it := p.items[p.shown[p.sel]]
	m.dialog = dialogNone
	return it.run(m)
}

func (m *Model) pickerMouse(at tea.Mouse, click bool, wheel int) tea.Cmd {
	p := &m.picker
	if wheel != 0 {
		p.move(wheel, m.pickerRows())
	}
	if !click {
		return nil
	}
	box, _, field := m.dialogBox()
	x, y := m.dialogAt(box)
	if at.X < x || at.X >= x+lipgloss.Width(box) || at.Y < y || at.Y >= y+lipgloss.Height(box) {
		m.dialog = dialogNone
		return nil
	}
	row := at.Y - y - field - 1 // below the text field
	if m.height >= 4 {
		row-- // and the blank row
	}
	if i := p.top + row; row >= 0 && row < m.pickerRows() && i < len(p.shown) {
		p.sel = i
		m.dialog = dialogNone
		return p.items[p.shown[i]].run(m)
	}
	return nil
}

func (m *Model) pickerLines(width int) []string {
	p := &m.picker
	lines := []string{term.Fit("› "+p.input.View(), width)}
	if m.height >= 4 {
		lines = append(lines, "")
	}
	if len(p.shown) == 0 {
		return append(lines, m.theme.Muted.Render(term.Fit(p.empty, width)))
	}
	rows := m.pickerRows()
	p.move(0, rows)
	for i := p.top; i < min(p.top+rows, len(p.shown)); i++ {
		it := p.items[p.shown[i]]
		// The detail may take at most half, and only what the label leaves.
		detail := it.detail
		room := width - lipgloss.Width(it.label) - 4
		if it.link {
			room = max(room, width/2)
		}
		if lipgloss.Width(detail) > room {
			if it.link { // the start names the server
				detail = " " + term.Fit(detail, room-2) + "…"
			} else {
				detail = ""
			}
		}
		mark := "  "
		if i == p.sel {
			mark = "› "
		}
		left := term.Fit(mark+it.label, width-lipgloss.Width(detail))
		if i == p.sel {
			lines = append(lines, m.theme.Selection.Render(left+detail))
		} else {
			lines = append(lines, left+m.theme.Muted.Render(detail))
		}
	}
	return lines
}

func (m *Model) palette() tea.Cmd {
	var items []item
	for _, c := range commands {
		items = append(items, item{label: c.key.Help().Desc, detail: c.key.Help().Key, run: c.run})
	}
	return m.pick("Commands", "No such command", items)
}

type headingsMsg struct {
	id, doc int
	items   []item
	lines   []int
	more    bool
	err     error
}

func (m *Model) outline() tea.Cmd {
	focus := m.pick("Go to heading", "Looking for headings…", nil)
	id, doc, text := m.picker.id, m.doc, m.ed.Text()
	return tea.Batch(focus, func() tea.Msg {
		list, err := preview.Headings(context.Background(), text)
		return outlineItems(id, doc, list, err)
	})
}

func outlineItems(id, doc int, list []preview.Heading, err error) headingsMsg {
	msg := headingsMsg{id: id, doc: doc, err: err, more: len(list) > maxEntries}
	for _, h := range list[:min(len(list), maxEntries)] {
		line := h.Line
		msg.lines = append(msg.lines, line)
		msg.items = append(msg.items, item{
			label:  strings.Repeat("  ", max(0, h.Level-1)) + oneLine(h.Text),
			detail: lineLabel(line),
			run:    func(m *Model) tea.Cmd { return m.goTo(line) },
		})
	}
	return msg
}

func (m *Model) outlineReady(msg headingsMsg) {
	p := &m.picker
	if m.dialog != dialogPicker || msg.id != p.id || msg.doc != m.doc {
		return
	}
	p.empty = "No headings"
	if msg.err != nil {
		p.empty = "The headings could not be read"
	} else if msg.more {
		p.title += " (first 5,000 only)"
	}
	p.items = msg.items
	p.filter()
	if p.input.Value() != "" {
		return
	}
	// Start at the heading the reader is in.
	line := m.pv.TopLine()
	if m.mode == modeEdit {
		line = m.ed.Position().Line
	}
	for i, l := range msg.lines {
		if l <= line {
			p.sel = i
		}
	}
}

func (m *Model) goTo(line int) tea.Cmd {
	if m.mode == modeEdit {
		m.ed.GoTo(line)
	} else if m.pendingLine >= 0 {
		m.pendingLine = line
	} else {
		m.pv.ScrollToLine(line)
	}
	return nil
}

type filesMsg struct {
	id    int
	dir   string
	dirs  []string
	text  []string
	links map[string]string // where files that are links lead
	more  bool
	err   error
}

// openFile shows the recent files and the folder of the current one.
func (m *Model) openFile() tea.Cmd {
	if cmd, ok := m.takeDrop(); ok {
		return cmd
	}
	dir := "."
	if m.atHome {
		dir = m.home.dir
	} else if m.file.Path != "" {
		dir = filepath.Dir(m.file.Path)
	}
	return m.browse(dir, true)
}

func (m *Model) browse(dir string, recent bool) tea.Cmd {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return m.say(err.Error(), true)
	}
	focus := m.pick("Open: "+oneLine(shorten(abs, 50)), "Reading the folder…", nil)
	m.picker.enter = func(m *Model, text string) tea.Cmd {
		folder := strings.HasSuffix(text, "/") || strings.HasSuffix(text, `\`)
		if !filepath.IsAbs(text) {
			text = filepath.Join(abs, text)
		}
		if folder {
			return m.browse(text, false)
		}
		return m.load(text, false)
	}
	id, store := m.picker.id, m.store
	return tea.Batch(focus, func() tea.Msg {
		msg := recentMsg{id: id, dir: abs}
		if recent {
			msg.paths = store.Recent()
		}
		return msg
	})
}

// recentMsg arrives before the folder is read, which may take a while.
type recentMsg struct {
	id    int
	dir   string
	paths []string
}

func (m *Model) recentReady(msg recentMsg) tea.Cmd {
	p := &m.picker
	if m.dialog != dialogPicker || msg.id != p.id {
		return nil
	}
	for _, path := range msg.paths {
		if m.file.Path != "" && platform.SamePath(path, m.file.Path) {
			continue
		}
		p.items = append(p.items, item{
			label:  oneLine(filepath.Base(path)),
			detail: oneLine("recent · " + shorten(filepath.Dir(path), 36)),
			path:   path,
			run:    func(m *Model) tea.Cmd { return m.load(path, true) },
		})
	}
	p.refilter()
	return func() tea.Msg {
		files := filesMsg{id: msg.id, dir: msg.dir}
		files.dirs, files.text, files.links, files.more, files.err = list(msg.dir)
		return files
	}
}

// list returns the folders and the Markdown and text files in dir. Files can be
// links, maybe to a server, so it also says where they lead, without going there.
func list(dir string) (dirs, files []string, links map[string]string, more bool, err error) {
	links = map[string]string{}
	f, err := os.Open(dir)
	if err != nil {
		return nil, nil, nil, false, err
	}
	defer f.Close()
	entries, err := f.ReadDir(maxEntries)
	more = len(entries) == maxEntries
	for _, e := range entries {
		switch name := e.Name(); {
		case strings.HasPrefix(name, "."):
		case e.IsDir():
			dirs = append(dirs, name)
		case platform.IsTextName(name):
			files = append(files, name)
			if !e.Type().IsRegular() {
				target, err := os.Readlink(filepath.Join(dir, name))
				if err != nil {
					target = "unknown"
				}
				links[name] = target
			}
		}
	}
	if err == io.EOF {
		err = nil
	}
	fold := func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) }
	slices.SortFunc(dirs, fold)
	slices.SortFunc(files, fold)
	return dirs, files, links, more, err
}

func (m *Model) filesReady(msg filesMsg) {
	p := &m.picker
	if m.dialog != dialogPicker || msg.id != p.id {
		return
	}
	p.empty = "No match; Enter opens the path you typed"
	if msg.err != nil {
		p.empty = oneLine("Cannot read this folder: " + msg.err.Error())
	}
	folder := func(label, path string) item {
		return item{label: label, detail: "folder", run: func(m *Model) tea.Cmd { return m.browse(path, false) }}
	}
	for _, name := range msg.text {
		path := filepath.Join(msg.dir, name)
		if slices.ContainsFunc(p.items, func(it item) bool { return it.path != "" && platform.SamePath(it.path, path) }) {
			continue
		}
		detail := ""
		to, link := msg.links[name]
		if link {
			detail = oneLine("link to " + to)
		}
		p.items = append(p.items, item{label: oneLine(name), detail: detail, link: link, run: func(m *Model) tea.Cmd { return m.load(path, true) }})
	}
	if up := filepath.Dir(msg.dir); up != msg.dir {
		p.items = append(p.items, folder("..", up))
	}
	for _, name := range msg.dirs {
		p.items = append(p.items, folder(oneLine(name)+string(filepath.Separator), filepath.Join(msg.dir, name)))
	}
	if msg.more {
		p.title += " (first files only)"
	}
	p.refilter()
}

// shorten keeps the end of a path, which says the most.
func shorten(path string, width int) string {
	r := []rune(path)
	if len(r) <= width {
		return path
	}
	return "…" + string(r[len(r)-width+1:])
}
