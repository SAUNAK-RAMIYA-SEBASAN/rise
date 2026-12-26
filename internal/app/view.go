package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"rise/internal/term"
)

func bind(help, desc string, k ...string) key.Binding {
	return key.NewBinding(key.WithKeys(k...), key.WithHelp(help, desc))
}

// keys is the only place shortcuts are defined; the help screen reads it too.
var keys = struct {
	Save, Quit, Toggle, Help, PreviewHelp, Reading, Copy, Cut, Paste key.Binding
}{
	Save:        bind("Ctrl+S", "Save", "ctrl+s"),
	Quit:        bind("Ctrl+Q", "Quit", "ctrl+q"),
	Toggle:      bind("Ctrl+E", "Switch between Edit and Preview", "ctrl+e"),
	Help:        bind("F1", "Show this help", "f1"),
	PreviewHelp: bind("?", "Show this help", "?"),
	Reading:     bind("R", "Reading view: hide or show the bars", "r", "R"),
	Copy:        bind("Ctrl+C", "Copy", "ctrl+c"),
	Cut:         bind("Ctrl+X", "Cut", "ctrl+x"),
	Paste:       bind("Ctrl+V", "Paste", "ctrl+v"),
}

// The two views handle these themselves, so they are only described here.
var helpGroups = []struct {
	title string
	keys  []key.Binding
}{
	{"Anywhere", []key.Binding{keys.Toggle, keys.Save, keys.Quit, keys.Help}},
	{"Edit", []key.Binding{
		bind("Ctrl+Z / Ctrl+Y", "Undo / redo"), keys.Copy, keys.Cut, keys.Paste,
		bind("Ctrl+A", "Select all"),
		bind("Shift+move", "Select"),
		bind("Ctrl+←/→", "Move by word"),
		bind("Home / End", "Start / end of row"),
		bind("Ctrl+Home/End", "Start / end of file"),
	}},
	{"Preview", []key.Binding{
		keys.PreviewHelp, keys.Reading,
		bind("Tab", "Next link; Shift+Tab goes back"),
		bind("Enter", "Open the selected link"),
		bind("↑ ↓ PgUp PgDn", "Scroll"),
	}},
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

func (m *Model) topBar() string {
	parts := m.toggleParts()
	var mid strings.Builder
	start := parts[0].x
	if len(parts) == 2 {
		start--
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
	name := "Untitled"
	if m.file.Path != "" {
		name = oneLine(filepath.Base(m.file.Path))
	}
	if m.ed.Dirty() {
		name = "● " + name
	}
	left := term.Fit(" "+name, max(0, start-1))
	if lipgloss.Width(" "+name) > start-1 && start > 4 {
		left = term.Fit(" "+name, start-2) + "…"
	}
	state := "Saved"
	switch {
	case m.saving:
		state = "Saving…"
	case m.loading:
		state = "Opening…"
	case m.mode == modePreview && m.rendering:
		state = "Rendering…"
	case m.ed.Dirty():
		state = "Unsaved"
	case !m.file.Exists:
		state = "New file"
	}
	line := term.Fit(left, start) + mid.String()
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
	pos := m.ed.Position()
	left := fmt.Sprintf(" Ln %d, Col %d", pos.Line+1, pos.Col+1)
	if m.mode == modePreview {
		left = fmt.Sprintf(" Line %d of %d", m.pv.TopLine()+1, m.ed.LineCount())
	}
	// Add details from most to least useful while they still fit.
	details := []string{
		fmt.Sprintf("%d words", m.stats.words), m.stats.ending(), m.file.Format.String(),
	}
	for _, d := range details {
		if lipgloss.Width(left)+3+len(d) >= room {
			break
		}
		left += " · " + d
	}
	hints := ""
	for _, h := range []string{"Ctrl+E switch", "Ctrl+S save", "Ctrl+Q quit"} {
		if lipgloss.Width(left)+lipgloss.Width(hints)+len(h)+4 >= room {
			break
		}
		hints += h + "  "
	}
	line := term.Fit(left, room-lipgloss.Width(hints)) + m.theme.Muted.Render(hints)
	return term.Fit(term.Fit(line, room)+button, m.width)
}

// View implements tea.Model.
func (m *Model) View() tea.View {
	v := tea.NewView("")
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	v.WindowTitle = "rise"
	if m.file.Path != "" {
		v.WindowTitle = oneLine(filepath.Base(m.file.Path)) + " - rise"
	}
	if m.width == 0 || m.height == 0 {
		return v
	}
	top, _ := m.body()
	content := m.ed.View()
	if m.mode == modePreview {
		content = m.pv.View()
	} else if x, y, ok := m.ed.Cursor(); ok && m.dialog == dialogNone {
		v.Cursor = tea.NewCursor(x, y+top)
	}
	if m.bars() {
		content = m.topBar() + "\n" + content + "\n" + m.bottomBar()
	}
	if m.dialog != dialogNone {
		box, cx, cy := m.dialogBox()
		x, y := max(0, (m.width-lipgloss.Width(box))/2), max(0, (m.height-lipgloss.Height(box))/2)
		content = lipgloss.NewCompositor(
			lipgloss.NewLayer(content), lipgloss.NewLayer(box).X(x).Y(y).Z(1),
		).Render()
		if m.dialog == dialogSaveAs {
			v.Cursor = tea.NewCursor(x+cx, y+cy)
		}
	}
	v.SetContent(content)
	return v
}

// dialogBox draws the open dialog, never larger than the screen, and returns
// where its text cursor belongs.
func (m *Model) dialogBox() (box string, cx, cy int) {
	var title string
	var lines []string
	switch m.dialog {
	case dialogHelp:
		title = "Keyboard shortcuts"
		for i, g := range helpGroups {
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
		lines = []string{"Save them first?", "", "S  Save", "D  Discard changes", "Esc  Go back"}
	case dialogWait:
		title = "Saving…"
		lines = []string{"Esc  Go back"}
		if m.loading {
			title = "Opening…"
		} else if m.then.quit {
			lines = append(lines, "Ctrl+Q  Quit without waiting; this save may be lost")
		}
	case dialogSaveAs:
		title = "Save as"
		lines = []string{m.input.View(), "", m.theme.Muted.Render("Enter saves, Esc cancels")}
		if m.inputErr != "" {
			lines[1] = m.theme.Error.Render(m.inputErr)
		}
	}
	inner := lipgloss.Width(title)
	for _, l := range lines {
		inner = max(inner, lipgloss.Width(l))
	}
	if m.dialog == dialogSaveAs {
		inner = max(inner, m.input.Width()+1)
	}
	inner = max(0, min(inner, m.width-4))
	rows := max(0, m.height-4) // border, title and the line under it
	if m.dialog == dialogHelp {
		m.helpTop = max(0, min(m.helpTop, len(lines)-rows))
		lines = lines[m.helpTop:]
	}
	lines = lines[:min(len(lines), rows)]
	out := []string{term.Fit(m.theme.Strong.Render(title), inner), strings.Repeat(" ", inner)}
	for _, l := range lines {
		out = append(out, term.Fit(l, inner))
	}
	box = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1).Render(strings.Join(out, "\n"))
	if w := lipgloss.Width(box); w > m.width || lipgloss.Height(box) > m.height {
		cut := strings.Split(box, "\n")
		cut = cut[:min(len(cut), m.height)]
		for i := range cut {
			cut[i] = term.Fit(cut[i], min(w, m.width))
		}
		box = strings.Join(cut, "\n")
	}
	if c := m.input.Cursor(); c != nil {
		cx = c.X
	}
	return box, min(cx+2, max(0, m.width-1)), 3
}
