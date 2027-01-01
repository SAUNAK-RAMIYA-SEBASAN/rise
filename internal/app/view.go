package app

import (
	"fmt"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/editor"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

func bind(help, desc string, k ...string) key.Binding {
	return key.NewBinding(key.WithKeys(k...), key.WithHelp(help, desc))
}

// keys and commands are the only places shortcuts are defined. The help screen
// and the command palette read them too.
var keys = struct {
	Quit, PreviewHelp, Reading, Copy, Cut, Paste key.Binding
}{
	Quit:        bind("Ctrl+Q", "Quit", "ctrl+q"),
	PreviewHelp: bind("?", "Show this help", "?"),
	Reading:     bind("R", "Reading view: hide or show the bars", "r", "R"),
	Copy:        bind("Ctrl+C", "Copy", "ctrl+c"),
	Cut:         bind("Ctrl+X", "Cut", "ctrl+x"),
	Paste:       bind("Ctrl+V", "Paste", "ctrl+v"),
}

type command struct {
	key key.Binding // without keys, it is only in the palette
	run func(m *Model) tea.Cmd
}

var commands []command

func init() { // not a literal: the palette refers back to commands
	commands = []command{
		{bind("Ctrl+E", "Switch between Edit and Preview", "ctrl+e"), func(m *Model) tea.Cmd { m.toggle(1 - m.mode); return nil }},
		{bind("Ctrl+S", "Save", "ctrl+s"), (*Model).save},
		{bind("", "Save as"), func(m *Model) tea.Cmd { return m.askName("") }},
		{bind("Ctrl+O", "Open a file or a recent file", "ctrl+o"), (*Model).openFile},
		{bind("Ctrl+N", "New tab", "ctrl+n"), (*Model).newTab},
		{bind("Ctrl+W", "Close tab", "ctrl+w"), func(m *Model) tea.Cmd { return m.leave(after{close: m.tab}) }},
		{bind("Ctrl+PgDn", "Next tab; Alt+1 to 9 picks one", "ctrl+pgdown"), func(m *Model) tea.Cmd { return m.step(1) }},
		{bind("Ctrl+PgUp", "Previous tab", "ctrl+pgup"), func(m *Model) tea.Cmd { return m.step(-1) }},
		{bind("Ctrl+F", "Find", "ctrl+f"), func(m *Model) tea.Cmd { return m.openFind(false) }},
		{bind("Ctrl+R", "Find and replace", "ctrl+r"), func(m *Model) tea.Cmd { return m.openFind(true) }},
		{bind("Ctrl+T", "Align the table at the cursor", "ctrl+t"), (*Model).alignTable},
		{bind("Ctrl+L", "Go to heading", "ctrl+l"), (*Model).outline},
		{bind("Ctrl+P", "All commands", "ctrl+p"), (*Model).palette},
		{bind("", "Reading view"), (*Model).toggleReading},
		{bind("", "Turn line numbers on or off"), func(m *Model) tea.Cmd {
			on := !m.config.LineNumbers
			return m.change(func(c *config.Config) { c.LineNumbers = on })
		}},
		{bind("", "Turn colors on or off"), func(m *Model) tea.Cmd {
			on := !m.config.Colors
			return m.change(func(c *config.Config) { c.Colors = on })
		}},
		{bind("", "Turn images on or off"), func(m *Model) tea.Cmd {
			on := !m.config.Images
			return m.change(func(c *config.Config) { c.Images = on })
		}},
		{bind("", "Turn auto-save on or off"), func(m *Model) tea.Cmd {
			on := !m.config.AutoSave
			state := "off"
			if on {
				state = "on"
			}
			return tea.Batch(m.say("Auto-save is "+state, false), m.change(func(c *config.Config) { c.AutoSave = on }))
		}},
		{bind("", "Turn reopening the last tabs on or off"), func(m *Model) tea.Cmd {
			on := !m.config.RestoreTabs
			state := "off"
			if on {
				state = "on"
			}
			return tea.Batch(m.say("Reopening the last tabs is "+state, false), m.change(func(c *config.Config) { c.RestoreTabs = on }))
		}},
		{bind("", "Open the settings file"), (*Model).openConfig},
		{bind("Ctrl+G", "Show this help", "ctrl+g", "f1"), (*Model).help},
		{keys.Quit, func(m *Model) tea.Cmd { return m.leave(after{quit: true}) }},
	}
}

// helpGroups lists every shortcut. The two views handle most of theirs
// themselves, so those are only described here.
func helpGroups() []helpGroup {
	var main []key.Binding
	for _, c := range commands {
		if c.key.Help().Key != "" {
			main = append(main, c.key)
		}
	}
	return []helpGroup{
		{"Anywhere", main},
		{"Edit", []key.Binding{
			bind("Ctrl+Z / Ctrl+Y", "Undo / redo"), keys.Copy, keys.Cut, keys.Paste,
			bind("Ctrl+A", "Select all"),
			bind("Shift+move", "Select"),
			bind("Ctrl+←/→", "Move by word"),
			bind("Home / End", "Start / end of row"),
			bind("Ctrl+Home/End", "Start / end of file"),
			bind("Enter", "In a list, starts the next item"),
		}},
		{"Preview", []key.Binding{
			keys.PreviewHelp, keys.Reading,
			bind("Tab", "Next link, check box or [copy]"),
			bind("Shift+Tab", "The one before"),
			bind("Enter", "Open, tick or copy the selected one"),
			bind("↑ ↓ PgUp PgDn", "Scroll"),
			bind("Esc", "Back to the file list, if rise began with it"),
		}},
		{"File list, when rise starts without a file", []key.Binding{
			homeKeys.Open, homeKeys.Find, homeKeys.Last, homeKeys.New, homeKeys.Back,
			bind("↑ ↓ PgUp PgDn", "Choose a file"),
		}},
	}
}

type helpGroup struct {
	title string
	keys  []key.Binding
}

type stats struct {
	words, crlf, lf int
}

func measure(text string) stats {
	var s stats
	in := false
	prev := byte(0)
	for i := 0; i < len(text); {
		c := text[i]
		r, n := rune(c), 1
		if c >= utf8.RuneSelf {
			r, n = utf8.DecodeRuneInString(text[i:])
		}
		if c == '\n' {
			if prev == '\r' {
				s.crlf++
			} else {
				s.lf++
			}
		}
		if unicode.IsSpace(r) {
			in = false
		} else if !in && (unicode.IsLetter(r) || unicode.IsNumber(r)) {
			in = true
			s.words++
		}
		prev = c
		i += n
	}
	return s
}

func (s stats) ending() string {
	switch {
	case s.crlf > 0 && s.lf > 0:
		return "Mixed"
	case s.crlf > 0:
		return "CRLF"
	case s.lf > 0:
		return "LF"
	}
	return "No line ends"
}

// oneLine makes untrusted text, such as a file name, safe for a bar.
func oneLine(s string) string {
	return term.Safe(strings.NewReplacer("\n", " ", "\t", " ").Replace(s))
}

type togglePart struct {
	x     int
	label string
	mode  mode
	other bool // a click always switches
}

func (m *Model) toggleParts() []togglePart {
	const edit, prev = " Edit ", " Preview "
	full := len(edit) + len(prev) + 3 // brackets and separator
	if m.width >= full {
		x := (m.width-full)/2 + 1
		return []togglePart{{x: x, label: edit, mode: modeEdit}, {x: x + len(edit) + 1, label: prev, mode: modePreview}}
	}
	label := edit
	if m.mode == modePreview {
		label = prev
	}
	if m.width < len(label) {
		label = strings.TrimSpace(label)
	}
	return []togglePart{{x: max(0, (m.width-len(label))/2), label: label, mode: m.mode, other: true}}
}

// toggleStart is the column where the toggle begins.
func (m *Model) toggleStart() int {
	parts := m.toggleParts()
	if len(parts) == 2 {
		return parts[0].x - 1 // the bracket
	}
	return parts[0].x
}

type tabSpot struct {
	from, to int
	tab      *tab
}

// tabName is the file's name, with its folder if another tab has the same.
func (m *Model) tabName(t *tab) string {
	if t.file.Path == "" {
		return "Untitled"
	}
	name := filepath.Base(t.file.Path)
	for _, o := range m.tabs {
		if o != t && o.file.Path != "" && strings.EqualFold(filepath.Base(o.file.Path), name) {
			name = filepath.Join(filepath.Base(filepath.Dir(t.file.Path)), name)
			break
		}
	}
	return oneLine(name)
}

// tabBar draws the tabs into width cells. The current one is always visible;
// the others follow while they fit.
func (m *Model) tabBar(width int) (string, []tabSpot) {
	const longest = 24
	label := func(t *tab) string {
		name := m.tabName(t)
		if lipgloss.Width(name) > longest {
			name = term.Fit(name, longest-1) + "…"
		}
		if t.unsaved() {
			name = "● " + name
		}
		return " " + name + " "
	}
	at := slices.Index(m.tabs, m.tab)
	first, last := at, at
	used := lipgloss.Width(label(m.tab)) + 2 // room for the arrows
	if len(m.tabs) == 1 {
		used -= 2
	}
	for grown := true; grown; {
		grown = false
		if last+1 < len(m.tabs) {
			if w := lipgloss.Width(label(m.tabs[last+1])) + 1; used+w <= width {
				last, used, grown = last+1, used+w, true
			}
		}
		if first > 0 {
			if w := lipgloss.Width(label(m.tabs[first-1])) + 1; used+w <= width {
				first, used, grown = first-1, used+w, true
			}
		}
	}
	var b strings.Builder
	var spots []tabSpot
	x := 0
	if first > 0 {
		b.WriteString("‹")
		x++
	}
	for i := first; i <= last; i++ {
		t := m.tabs[i]
		if i > first {
			b.WriteString(m.theme.Muted.Render("│"))
			x++
		}
		text := label(t)
		if room := width - x; lipgloss.Width(text) > room { // only the current tab
			text = term.Fit(text, max(0, room-1)) + "…"
			if room <= 0 {
				text = ""
			}
		}
		w := lipgloss.Width(text)
		spots = append(spots, tabSpot{min(x, width), min(x+w, width), t})
		style := m.theme.Muted
		if t == m.tab {
			style = m.theme.Strong
			if len(m.tabs) > 1 {
				style = style.Underline(true)
			}
		}
		b.WriteString(style.Render(text))
		x += w
	}
	if last < len(m.tabs)-1 {
		b.WriteString("›")
	}
	return term.Fit(b.String(), width), spots
}

func (m *Model) topBar() string {
	parts := m.toggleParts()
	var mid strings.Builder
	start := m.toggleStart()
	if len(parts) == 2 {
		style := func(on mode) lipgloss.Style {
			if m.mode == on {
				return m.theme.Active
			}
			return m.theme.Bar
		}
		mid.WriteString("[" + style(modeEdit).Render(parts[0].label) + "|" + style(modePreview).Render(parts[1].label) + "]")
	} else {
		mid.WriteString(m.theme.Active.Render(parts[0].label))
	}
	left, _ := m.tabBar(start)
	state := "Saved"
	switch {
	case m.saving:
		state = "Saving…"
	case m.loading:
		state = "Opening…"
	case m.mode == modePreview && m.rendering:
		state = "Rendering…"
	case m.conflict:
		state = "Changed on disk"
	case m.gone:
		state = "Deleted on disk"
	case m.ed.Dirty():
		state = "Unsaved"
	case !m.file.Exists:
		state = "New file"
	}
	line := left + mid.String()
	if gap := m.width - lipgloss.Width(line) - lipgloss.Width(state) - 1; gap > 0 {
		line += strings.Repeat(" ", gap) + m.theme.Muted.Render(state)
	}
	return term.Fit(line, m.width)
}

func (m *Model) hasHelpButton() bool { return m.width >= 12 }

func (m *Model) bottomBar() string {
	button := ""
	if m.hasHelpButton() {
		button = m.theme.Active.Render(" ? ")
	}
	room := m.width - lipgloss.Width(button)
	if m.notice.text != "" {
		style := m.theme.Text
		if m.notice.bad {
			style = m.theme.Error
		}
		return term.Fit(term.Fit(" "+style.Render(m.notice.text), room)+button, m.width)
	}
	// The hints matter most, above all the key that opens the help. Add them,
	// then the details, while they fit.
	help := "Ctrl+G help"
	if m.mode == modePreview {
		help = "? help"
	}
	hints := []string{help, "Ctrl+E switch", "Ctrl+P commands", "Ctrl+S save"}
	if m.home != nil && (m.mode == modePreview || m.nothingYet()) && m.dialog == dialogNone {
		hints = slices.Insert(hints, 1, "Esc files")
	}
	details := []string{plural(m.stats.words, "word", "words"), m.stats.ending(), m.file.Format.String()}
	left, right := "", ""
	for i := range hints {
		if lipgloss.Width(left)+lipgloss.Width(right)+len(hints[i])+4 < room {
			right += hints[i] + "  "
		}
		if i < len(details) && lipgloss.Width(left)+lipgloss.Width(right)+len(details[i])+4 < room {
			if left != "" {
				left += " ·"
			}
			left += " " + details[i]
		}
	}
	line := term.Fit(left, room-lipgloss.Width(right)) + m.theme.Muted.Render(right)
	return term.Fit(term.Fit(line, room)+button, m.width)
}

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.ReportFocus = true
	v.WindowTitle = "rise"
	if m.file.Path != "" && !m.atHome {
		v.WindowTitle = oneLine(filepath.Base(m.file.Path)) + " - rise"
	}
	if m.width == 0 || m.height == 0 {
		return v
	}
	top, _ := m.body()
	var content string
	if m.atHome {
		content, v.Cursor = m.homeView()
	} else if content = m.ed.View(); m.mode == modePreview {
		content = m.pv.View()
		if m.rendered && m.pv.Empty() && m.ed.Size() > 0 {
			// Only definitions of links, for example. It must not look like an
			// empty file.
			rows := strings.Split(content, "\n")
			rows[0] = term.Fit(" "+m.theme.Muted.Render("Nothing to show here. Ctrl+E shows the text"), m.width)
			content = strings.Join(rows, "\n")
		}
		v.Images = m.pv.Pictures(0, top)
	} else if x, y, ok := m.ed.Cursor(); ok && m.dialog == dialogNone {
		v.Cursor = tea.NewCursor(x, y+top)
	}
	if m.bars() && !m.atHome {
		rows := []string{m.topBar(), content}
		if m.find.open {
			find, x, y := m.findBar()
			rows = append(rows, find...)
			if m.dialog == dialogNone && m.find.active() != nil {
				v.Cursor = nil
				if row := m.height - m.footer() + y; row < m.height {
					v.Cursor = tea.NewCursor(x, row)
				}
			}
		}
		rows = append(rows, m.bottomBar())
		content = strings.Join(rows[:2+m.footer()], "\n")
	}
	if m.dialog == dialogDiff {
		v.Images, v.Cursor = nil, nil
		content = m.diffPage()
	} else if m.dialog != dialogNone {
		box, cx, cy := m.dialogBox()
		x, y := m.dialogAt(box)
		v.Images = around(v.Images, image.Rect(x, y, x+lipgloss.Width(box), y+lipgloss.Height(box)))
		content = lipgloss.NewCompositor(
			lipgloss.NewLayer(content), lipgloss.NewLayer(box).X(x).Y(y).Z(1),
		).Render()
		v.Cursor = nil
		if m.dialog == dialogSaveAs || m.dialog == dialogPicker {
			v.Cursor = tea.NewCursor(x+cx, y+cy)
		}
	}
	v.SetContent(content)
	return v
}

// dialogAt is where the dialog's top-left corner goes.
func (m *Model) dialogAt(box string) (x, y int) {
	return max(0, (m.width-lipgloss.Width(box))/2), max(0, (m.height-lipgloss.Height(box))/2)
}

// dialogBox draws the open dialog, never larger than the screen, and returns
// where its text cursor belongs.
func (m *Model) dialogBox() (box string, cx, cy int) {
	var title string
	var lines []string
	switch m.dialog {
	case dialogHelp:
		title = "Keyboard shortcuts"
		for i, g := range helpGroups() {
			if i > 0 {
				lines = append(lines, "")
			}
			lines = append(lines, m.theme.Heading.Render(g.title))
			for _, k := range g.keys {
				lines = append(lines, term.Fit(k.Help().Key, 17)+k.Help().Desc)
			}
		}
		lines = append(lines, "", m.theme.Muted.Render("Esc closes this"))
	case dialogUnsaved:
		title = "Unsaved changes"
		lines = []string{"Save " + shorten(m.tabName(m.tab), 40) + " first?", "", "S  Save", "D  Discard changes", "Esc  Go back"}
	case dialogConflict:
		title = shorten(m.tabName(m.tab), 40) + " was changed by another program"
		lines = []string{"O  Overwrite it with your version", "R  Reload it; Ctrl+Z brings yours back", "A  Save yours under another name", "V  View the differences", "Esc  Go back"}
		if m.mode == modePreview {
			lines[1] = "R  Reload it; Ctrl+Z in Edit brings yours back"
		}
		if m.then != (after{}) {
			lines[1] = "R  Reload it and drop your changes"
		}
	case dialogRecover:
		title = "Unsaved text was found"
		lines = append(m.recoverLines(), "", "R  Restore", "V  View the differences", "D  Delete for good", "Esc  Ask again next time")
	case dialogWait:
		title = "Saving…"
		lines = []string{"Esc  Go back"}
		if m.loading {
			title = "Opening…"
		} else if m.then.quit {
			if m.slow {
				lines = append(lines, forceQuit)
			}
		}
	case dialogSaveAs:
		title = "Save as"
		lines = []string{m.input.View(), "", m.theme.Muted.Render("Enter saves, Esc cancels")}
		if m.inputErr != "" {
			lines[1] = m.theme.Error.Render(m.inputErr)
		}
	}
	if m.dialog == dialogPicker {
		title = m.picker.title
		lines = m.pickerLines(max(0, min(pickerWidth, m.width-4)))
	}
	// Short windows lose the blank rows first, then the border, then the title,
	// so that the keys and the selected entry stay visible.
	border, gap := true, m.dialog != dialogPicker
	switch {
	case m.dialog == dialogPicker:
		border = m.height >= 6
		if m.height < 4 {
			title = ""
		}
	case m.dialog == dialogHelp:
		if m.height < 6 {
			border, gap, title = false, false, ""
		}
	case len(lines)+4 > m.height:
		gap = false
		lines = slices.DeleteFunc(lines, func(l string) bool { return l == "" })
		border = len(lines)+3 <= m.height
		if len(lines)+1 > m.height {
			title = ""
			if short := shortAnswers[m.dialog]; short != "" {
				lines = []string{short}
			}
		}
	}
	space := m.width
	if border {
		space -= 4
	}
	inner := lipgloss.Width(title)
	for _, l := range lines {
		inner = max(inner, lipgloss.Width(l))
	}
	if m.dialog == dialogSaveAs {
		inner = max(inner, m.input.Width()+1)
	}
	inner = max(0, min(inner, space))
	var out []string
	if title != "" {
		out = append(out, term.Fit(m.theme.Strong.Render(title), inner))
	}
	if gap {
		out = append(out, strings.Repeat(" ", inner))
	}
	rows := m.height - len(out)
	if border {
		rows -= 2
	}
	rows = max(0, rows)
	if m.dialog == dialogHelp {
		m.helpTop = max(0, min(m.helpTop, len(lines)-rows))
		lines = lines[m.helpTop:]
	}
	cy = len(out) // the row of the text field
	for _, l := range lines[:min(len(lines), rows)] {
		out = append(out, term.Fit(l, inner))
	}
	box = strings.Join(out, "\n")
	if border {
		box = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1).Render(box)
		cx, cy = 2, cy+1
	}
	if lipgloss.Width(box) > m.width { // not even room for the border
		cut := strings.Split(box, "\n")
		for i := range cut {
			cut[i] = term.Fit(cut[i], m.width)
		}
		box = strings.Join(cut, "\n")
	}
	in := m.input
	if m.dialog == dialogPicker {
		in, cx = m.picker.input, cx+2
	}
	if c := in.Cursor(); c != nil {
		cx += c.X
	}
	return box, max(0, min(cx, m.width-1)), max(0, min(cy, m.height-1))
}

const forceQuit = "Ctrl+Q  Quit, may lose this save"

// shortAnswers stand in for a question that does not fit the window.
var shortAnswers = map[dialog]string{
	dialogUnsaved:  "S save, D discard, Esc back",
	dialogConflict: "O overwrite, R reload, A save as, V view, Esc",
	dialogRecover:  "R restore, V view, D delete, Esc later",
}

// readable reports whether the answers of the open question are on the screen.
// If not, only Esc works.
func (m *Model) readable() bool {
	rows := 5 // with the title, without the border
	if m.dialog == dialogConflict {
		rows = 6
	}
	if m.dialog == dialogRecover {
		rows = len(m.recoverLines()) + 5
	}
	return m.height >= rows && m.width >= 22 || m.height >= 1 && m.width >= len(shortAnswers[m.dialog])
}

func lineLabel(line int) string { return fmt.Sprintf("line %d", line+1) }

// change applies a setting and keeps it. Changes are written one at a time,
// since commands have no order.
func (m *Model) change(f func(*config.Config)) tea.Cmd {
	for _, t := range m.tabs {
		if m.isSettings(t) && t.ed.Dirty() {
			return m.say("Save the settings file first", true)
		}
	}
	c := m.config
	f(&c)
	m.configure(c)
	m.changes = append(m.changes, f)
	if len(m.changes) > 1 {
		return nil
	}
	return m.writeChange()
}

type configSavedMsg struct {
	err  error
	file *fileio.File // the settings file as it is now
}

func (m *Model) isSettings(t *tab) bool {
	return t.file.Path != "" && platform.SamePath(t.file.Path, m.store.Path())
}

func (m *Model) writeChange() tea.Cmd {
	store, f := m.store, m.changes[0]
	return func() tea.Msg {
		msg := configSavedMsg{err: store.Update(f)}
		if msg.err == nil && store.Path() != "" {
			msg.file, _ = fileio.Load(store.Path())
		}
		return msg
	}
}

func (m *Model) configSaved(msg configSavedMsg) tea.Cmd {
	m.changes = m.changes[1:]
	var cmd tea.Cmd
	if msg.err != nil {
		cmd = m.say("Changed for now only: "+msg.err.Error(), true)
	}
	for _, t := range m.tabs {
		if msg.file == nil || !m.isSettings(t) {
			continue
		}
		if t.ed.Dirty() {
			cmd = m.say("The settings file has changed on disk since you opened it", true)
			continue
		}
		// Show what was written, or saving this tab would undo it.
		t.ed = editor.New(msg.file.Text, m.theme)
		t.file = msg.file
		t.file.Text = ""
		t.looked, t.gone, t.conflict = t.file.Disk, false, false
		t.dropPreview(m)
		m.resize()
		cmd = tea.Batch(cmd, t.count())
	}
	if len(m.changes) > 0 {
		return tea.Batch(cmd, m.writeChange())
	}
	if m.dialog == dialogWait && !m.loading && m.then.quit {
		m.dialog = dialogNone
		cmd = tea.Batch(cmd, m.advance())
	}
	return cmd
}

func (m *Model) openConfig() tea.Cmd {
	path, c := m.store.Path(), m.config
	if path == "" {
		return m.say("There is no settings folder on this system", true)
	}
	for _, t := range m.tabs {
		if platform.SamePath(t.file.Path, path) {
			m.choose(t)
			return nil
		}
	}
	load, id := m.load(path, true), m.loadID
	return func() tea.Msg {
		if err := m.store.Create(c); err != nil {
			return loadedMsg{err: err, id: id, path: path}
		}
		return load()
	}
}
