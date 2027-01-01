package app

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/editor"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// finder is the find bar: one row, or two with replace.
type finder struct {
	open, replace bool
	focus         int // 0 for query, 1 for with, -1 when the text has the keyboard
	query, with   textinput.Model
	matchCase     bool
	fresh         bool            // the query was filled in, so typing replaces it
	from          editor.Position // where a search starts while typing
}

func (f *finder) rows() int {
	switch {
	case !f.open:
		return 0
	case f.replace:
		return 2
	}
	return 1
}

func (f *finder) current() editor.Query {
	return editor.Query{Text: f.query.Value(), MatchCase: f.matchCase}
}

func (f *finder) active() *textinput.Model {
	switch {
	case !f.open || f.focus < 0:
		return nil
	case f.focus == 1 && f.replace:
		return &f.with
	}
	return &f.query
}

func (f *finder) blur() { f.focus = -1 }

func (f *finder) focusOn(row int) tea.Cmd {
	f.focus, f.fresh = row, false
	f.query.Blur()
	f.with.Blur()
	return f.active().Focus()
}

func (f *finder) setWidth(width int) {
	w := max(1, min(40, width-findLabel-1))
	f.query.SetWidth(w)
	f.with.SetWidth(w)
}

const findLabel = 10 // cells before each field

func (m *Model) openFind(replace bool) tea.Cmd {
	if m.mode == modePreview {
		m.reading = false
		m.toggle(modeEdit)
	}
	f := &m.find
	if f.open && f.focus == 0 && !replace {
		m.ed.FindNext(true)
		return nil
	}
	if !f.open || f.focus < 0 {
		f.from = m.ed.Position()
	}
	if sel := m.ed.SelectedText(); sel != "" && len(sel) <= 200 && !strings.ContainsAny(sel, "\r\n") && visible(sel) == sel {
		f.query.SetValue(sel)
		f.query.CursorEnd()
	}
	f.open, f.replace = true, replace
	m.ed.SetQuery(f.current())
	m.resize()
	if replace && f.query.Value() != "" {
		return f.focusOn(1)
	}
	cmd := f.focusOn(0)
	f.fresh = f.query.Value() != ""
	return cmd
}

func (m *Model) closeFind() {
	if m.find.open {
		m.find.open = false
		m.find.blur()
		m.ed.SetQuery(editor.Query{})
		m.resize()
	}
}

// search looks again from where the search began, so that deleting a letter
// goes back to the earlier match.
func (m *Model) search() {
	m.ed.SetQuery(m.find.current())
	if m.find.query.Value() != "" {
		m.ed.FindFrom(m.find.from.Line, m.find.from.Col)
	}
}

// findKey handles keys while the find bar is open. It leaves commands such as
// save to the caller.
func (m *Model) findKey(msg tea.KeyPressMsg) (cmd tea.Cmd, done bool) {
	f := &m.find
	if !f.open || m.mode != modeEdit {
		return nil, false
	}
	s := msg.String()
	if !m.bars() && s != "esc" { // the bar is not on the screen
		return nil, false
	}
	switch s {
	case "esc":
		m.closeFind()
		return nil, true
	case "alt+c":
		f.matchCase = !f.matchCase
		m.search()
		return nil, true
	case "alt+a":
		if !f.replace || f.focus != 1 && m.footer() < f.rows() { // not drawn
			return nil, true
		}
		n := 0
		if f.query.Value() != "" {
			n = m.ed.ReplaceAll(term.Clean(f.with.Value()))
		}
		if _, total := m.ed.Matches(); n == 0 && total > 0 {
			return m.say("Nothing replaced: the text would become too large", true), true
		}
		return m.say(fmt.Sprintf("Replaced %d", n), false), true
	}
	if f.active() == nil {
		return nil, false
	}
	switch s {
	case "enter", "down":
		if f.query.Value() == "" {
			return nil, true
		}
		if s == "enter" && f.focus == 1 {
			m.ed.Replace(term.Clean(f.with.Value()))
		} else {
			m.ed.FindNext(true)
		}
		f.from = m.ed.Position()
		return nil, true
	case "shift+enter", "up":
		if f.query.Value() != "" {
			m.ed.FindNext(false)
			f.from = m.ed.Position()
		}
		return nil, true
	case "tab", "shift+tab":
		if f.replace {
			return f.focusOn(1 - f.focus), true
		}
		return nil, true
	case "ctrl+v":
		return m.paste(), true
	case "ctrl+w", "ctrl+backspace": // delete a word, not the tab
		return m.updateInput(msg), true
	}
	for _, c := range commands {
		for _, k := range c.key.Keys() {
			if k == s {
				return nil, false
			}
		}
	}
	if strings.HasPrefix(s, "alt+") && len(s) == 5 && s[4] >= '1' && s[4] <= '9' {
		return nil, false
	}
	msg.Text = term.Clean(msg.Text)
	return m.updateInput(msg), true
}

// findBar draws the rows of the bar and says where the text cursor is.
func (m *Model) findBar() (rows []string, x, y int) {
	f := &m.find
	draw := func(label string, in *textinput.Model, hint string) string {
		field := in.View()
		if in == &f.query && f.fresh {
			field = m.theme.Selection.Render(ansi.Strip(strings.TrimRight(field, " ")))
		}
		line := term.Fit(" "+label, findLabel) + term.Fit(field, in.Width()+1)
		if room := m.width - lipgloss.Width(line) - 2; room > 0 {
			for _, h := range strings.Split(hint, "|") {
				if lipgloss.Width(h)+2 > room {
					break
				}
				line += "  " + h
				room -= lipgloss.Width(h) + 2
			}
		}
		return term.Fit(line, m.width)
	}
	count := ""
	if f.query.Value() != "" {
		current, total := m.ed.Matches()
		switch {
		case total == 0:
			count = "No matches"
		case current == 0:
			count = plural(total, "match", "matches")
		default:
			count = fmt.Sprintf("%d of %d", current, total)
		}
	}
	matchCase := "Alt+C match case: off"
	if f.matchCase {
		matchCase = "Alt+C match case: on"
	}
	rows = append(rows, draw("Find", &f.query, strings.TrimPrefix(count+"|↑ ↓ move|"+matchCase+"|Esc close", "|")))
	if f.replace {
		rows = append(rows, draw("Replace", &f.with, "Enter replace|Alt+A all|Tab switch field"))
	}
	if in := f.active(); in != nil {
		if c := in.Cursor(); c != nil {
			x = min(findLabel+c.X, m.width-1)
		}
		y = max(f.focus, 0)
	}
	if m.footer() < len(rows) { // room for one, so show the one in use
		rows, y = rows[max(f.focus, 0):][:1], 0
	}
	return rows, x, y
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
