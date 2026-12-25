// Package app is the program's screen: it joins the editor, the preview, the
// bars and the dialogs, and carries out commands such as save and quit.
package app

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"rise/internal/editor"
	"rise/internal/fileio"
	"rise/internal/platform"
	"rise/internal/preview"
	"rise/internal/term"
)

type mode int

const (
	modeEdit mode = iota
	modePreview
)

type dialog int

const (
	dialogNone dialog = iota
	dialogHelp
	dialogUnsaved // save, discard or cancel before m.then
	dialogSaveAs
)

// after is what to do once unsaved changes are dealt with.
type after struct {
	quit bool
	open string
}

type (
	savedMsg struct {
		doc     int
		path    string
		version uint64
		err     error
	}
	loadedMsg struct {
		file *fileio.File
		err  error
	}
	renderedMsg struct {
		id  int
		doc *preview.Document
		err error
	}
	countTickMsg struct {
		doc     int
		version uint64
	}
	countedMsg struct {
		doc     int
		version uint64
		stats   stats
	}
	pastedMsg struct {
		doc  int
		text string
		err  error
	}
	noticeMsg struct {
		text string
		bad  bool
	}
	clearNoticeMsg int
)

// Model is the whole program.
type Model struct {
	theme         term.Theme
	width, height int
	mode          mode
	reading       bool // preview without the bars

	file    *fileio.File
	doc     int // changes whenever another file is opened
	ed      *editor.Editor
	pv      *preview.Preview
	stats   stats
	counted uint64

	cache        *preview.Cache
	renderID     int
	cancel       context.CancelFunc
	rendering    bool
	rendered     bool // the preview holds a document for this file
	renderedVer  uint64
	renderedW    int
	pendingLine  int // where to scroll once the render arrives, or -1
	previewStart int // the preview's top line when it was last opened

	dialog   dialog
	then     after
	input    textinput.Model
	inputErr string
	helpTop  int
	saving   bool
	loading  bool
	dragging bool

	clip     string
	notice   noticeMsg
	noticeID int
}

// New returns the program showing file, which has no path if untitled.
func New(file *fileio.File) *Model {
	th := term.NewTheme()
	in := textinput.New()
	in.Prompt = ""
	in.SetVirtualCursor(false)
	plain := textinput.StyleState{Text: th.Text, Placeholder: th.Muted, Suggestion: th.Muted, Prompt: th.Text}
	in.SetStyles(textinput.Styles{Focused: plain, Blurred: plain})
	m := &Model{theme: th, cache: preview.NewCache(), input: in, pendingLine: -1}
	m.show(file)
	return m
}

func (m *Model) show(file *fileio.File) {
	if m.cancel != nil {
		m.cancel()
		m.cancel = nil
	}
	m.renderID++
	m.doc++
	m.file = file
	m.ed = editor.New(file.Text, m.theme)
	m.file.Text = "" // the editor owns the text now
	m.pv = preview.New(m.theme)
	m.rendered, m.rendering = false, false
	m.pendingLine, m.previewStart = 0, 0
	m.stats, m.counted = stats{}, 0
	m.dragging = false
	m.resize()
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	return m.count()
}

func (m *Model) bars() bool { return m.height >= 3 && !(m.reading && m.mode == modePreview) }

// body returns the first row and the height of the area between the bars.
func (m *Model) body() (top, height int) {
	if m.bars() {
		return 1, m.height - 2
	}
	return 0, m.height
}

func (m *Model) resize() {
	_, h := m.body()
	m.ed.SetSize(m.width, h)
	m.pv.SetSize(m.width, h)
	m.input.SetWidth(max(1, min(60, m.width-6)))
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	version, doc := m.ed.Version(), m.doc
	cmd := m.update(msg)
	if m.doc == doc && m.ed.Version() != version {
		v := m.ed.Version()
		cmd = tea.Batch(cmd, tea.Tick(400*time.Millisecond, func(time.Time) tea.Msg {
			return countTickMsg{doc, v}
		}))
	}
	return m, tea.Batch(cmd, m.render())
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = max(msg.Width, 0), max(msg.Height, 0)
		m.resize()

	case savedMsg:
		m.saving = false
		if msg.doc != m.doc {
			return nil
		}
		if msg.err != nil {
			m.then = after{}
			if errors.Is(msg.err, fileio.ErrExists) && !m.file.Exists {
				return m.askName(msg.err.Error())
			}
			return m.say("Not saved: "+msg.err.Error(), true)
		}
		m.file.Path, m.file.Exists = msg.path, true
		m.ed.MarkSaved(msg.version)
		return tea.Batch(m.say("Saved", false), m.proceed())

	case loadedMsg:
		m.loading = false
		if msg.err != nil {
			return m.say("Not opened: "+msg.err.Error(), true)
		}
		// Something may have been typed while the file was loading.
		if m.ed.Dirty() {
			return m.say("Not opened: this file has unsaved changes", true)
		}
		m.show(msg.file)
		return m.count()

	case renderedMsg:
		if msg.id != m.renderID {
			return nil
		}
		m.rendering = false
		if msg.err != nil {
			return m.say("Preview failed: "+msg.err.Error(), true)
		}
		m.rendered = true
		m.pv.SetDocument(msg.doc)
		if m.pendingLine >= 0 {
			m.pv.ScrollToLine(m.pendingLine)
			m.pendingLine = -1
			m.previewStart = m.pv.TopLine()
		}

	case countTickMsg:
		if msg.doc == m.doc && msg.version == m.ed.Version() {
			return m.count()
		}
	case countedMsg:
		if msg.doc == m.doc {
			m.stats, m.counted = msg.stats, msg.version
		}

	case pastedMsg:
		if msg.doc != m.doc || m.mode != modeEdit || m.dialog != dialogNone {
			return nil
		}
		text := msg.text
		if msg.err != nil {
			text = m.clip
		}
		if text != "" {
			m.ed.Insert(text)
		}
	case noticeMsg:
		return m.say(msg.text, msg.bad)
	case clearNoticeMsg:
		if int(msg) == m.noticeID {
			m.notice = noticeMsg{}
		}

	case preview.OpenLinkMsg:
		return m.openLink(msg.URL)

	case tea.KeyPressMsg:
		return m.keyPress(msg)
	case tea.PasteMsg:
		if m.dialog == dialogSaveAs {
			msg.Content = strings.TrimSpace(strings.Trim(strings.TrimSpace(msg.Content), `"`))
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			return cmd
		}
		if m.dialog == dialogNone && m.mode == modeEdit {
			return m.ed.Update(msg)
		}
	case tea.MouseMsg:
		return m.mouse(msg)
	default:
		if m.dialog == dialogSaveAs {
			var cmd tea.Cmd
			m.input, cmd = m.input.Update(msg)
			return cmd
		}
	}
	return nil
}

func (m *Model) keyPress(msg tea.KeyPressMsg) tea.Cmd {
	switch m.dialog {
	case dialogHelp:
		switch msg.String() {
		case "esc", "?", "f1", "enter", "q":
			m.dialog = dialogNone
		case "up":
			m.helpTop--
		case "down":
			m.helpTop++
		case "pgup":
			m.helpTop -= 10
		case "pgdown", "space":
			m.helpTop += 10
		case "ctrl+q":
			m.dialog = dialogNone
			return m.leave(after{quit: true})
		}
		return nil
	case dialogUnsaved:
		switch msg.String() {
		case "s", "S", "enter", "ctrl+s":
			m.dialog = dialogNone
			return m.save()
		case "d", "D":
			m.dialog = dialogNone
			return m.finish()
		case "esc", "c", "C":
			m.dialog, m.then = dialogNone, after{}
		}
		return nil
	case dialogSaveAs:
		switch msg.String() {
		case "esc":
			m.dialog, m.then = dialogNone, after{}
			return nil
		case "enter":
			return m.saveAs(m.input.Value())
		}
		m.inputErr = ""
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		return cmd
	}

	switch {
	case key.Matches(msg, keys.Save):
		return m.save()
	case key.Matches(msg, keys.Quit):
		return m.leave(after{quit: true})
	case key.Matches(msg, keys.Toggle):
		m.toggle(1 - m.mode)
		return nil
	case key.Matches(msg, keys.Help):
		m.dialog, m.helpTop = dialogHelp, 0
		return nil
	}
	if m.mode == modePreview {
		switch {
		case key.Matches(msg, keys.PreviewHelp):
			m.dialog, m.helpTop = dialogHelp, 0
			return nil
		case key.Matches(msg, keys.Reading), m.reading && msg.String() == "esc":
			m.reading = !m.reading
			m.resize()
			return nil
		}
		return m.pv.Update(msg)
	}
	switch {
	case key.Matches(msg, keys.Copy):
		return m.copy()
	case key.Matches(msg, keys.Cut):
		cmd := m.copy()
		if cmd != nil {
			m.ed.DeleteSelection()
		}
		return cmd
	case key.Matches(msg, keys.Paste):
		doc := m.doc
		return func() tea.Msg {
			text, err := platform.ReadClipboard()
			return pastedMsg{doc, text, err}
		}
	}
	return m.ed.Update(msg)
}

func (m *Model) copy() tea.Cmd {
	text := m.ed.SelectedText()
	if text == "" {
		return nil
	}
	m.clip = text
	return func() tea.Msg {
		err := platform.WriteClipboard(text)
		if errors.Is(err, platform.ErrUnsupported) {
			return tea.SetClipboard(text)()
		}
		if err != nil {
			return noticeMsg{"Copied inside rise only: " + err.Error(), true}
		}
		return nil
	}
}

func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	p := msg.Mouse()
	_, click := msg.(tea.MouseClickMsg)
	if m.dialog != dialogNone {
		if _, ok := msg.(tea.MouseWheelMsg); ok && m.dialog == dialogHelp {
			if p.Button == tea.MouseWheelUp {
				m.helpTop -= 3
			} else if p.Button == tea.MouseWheelDown {
				m.helpTop += 3
			}
		} else if click && m.dialog == dialogHelp {
			m.dialog = dialogNone
		}
		return nil
	}
	top, h := m.body()
	if !m.dragging && (p.Y < top || p.Y >= top+h) {
		if click && p.Button == tea.MouseLeft {
			m.clickBar(p.X, p.Y)
		}
		return nil
	}
	if click {
		m.dragging = true
	}
	p.Y -= top
	var inner tea.Msg
	switch msg.(type) {
	case tea.MouseClickMsg:
		inner = tea.MouseClickMsg(p)
	case tea.MouseReleaseMsg:
		m.dragging = false
		inner = tea.MouseReleaseMsg(p)
	case tea.MouseMotionMsg:
		inner = tea.MouseMotionMsg(p)
	case tea.MouseWheelMsg:
		inner = tea.MouseWheelMsg(p)
	default:
		return nil
	}
	if m.mode == modePreview {
		return m.pv.Update(inner)
	}
	return m.ed.Update(inner)
}

func (m *Model) clickBar(x, y int) {
	if y != 0 {
		if m.hasHelpButton() && x >= m.width-3 {
			m.dialog, m.helpTop = dialogHelp, 0
		}
		return
	}
	for _, part := range m.toggleParts() {
		if x >= part.x && x < part.x+lipgloss.Width(part.label) {
			if part.other {
				m.toggle(1 - m.mode)
			} else {
				m.toggle(part.mode)
			}
			return
		}
	}
}

// toggle switches views and keeps the same place in the text.
func (m *Model) toggle(to mode) {
	if to == m.mode {
		return
	}
	m.dragging = false
	m.mode = to
	m.resize()
	if to == modePreview {
		line := m.ed.TopLine()
		m.pendingLine = line
		if m.rendered && m.renderedVer == m.ed.Version() && m.renderedW == m.pv.ContentWidth() {
			m.pv.ScrollToLine(line)
			m.pendingLine = -1
			m.previewStart = m.pv.TopLine()
		}
		return
	}
	// Blocks round the position, so leave the editor alone if the reader
	// never moved.
	if m.pendingLine < 0 && m.pv.TopLine() != m.previewStart {
		m.ed.ScrollToLine(m.pv.TopLine())
	}
}

// render starts a background render if the visible preview is out of date.
func (m *Model) render() tea.Cmd {
	if m.mode != modePreview || m.width == 0 || m.height == 0 {
		return nil
	}
	v, w := m.ed.Version(), m.pv.ContentWidth()
	if (m.rendered || m.rendering) && m.renderedVer == v && m.renderedW == w {
		return nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.renderID++
	m.rendering, m.renderedVer, m.renderedW = true, v, w
	id, text, cache, opt := m.renderID, m.ed.Text(), m.cache, preview.Options{Width: w, Theme: m.theme}
	return func() tea.Msg {
		defer cancel()
		doc, err := preview.Render(ctx, text, opt, cache)
		return renderedMsg{id, doc, err}
	}
}

func (m *Model) count() tea.Cmd {
	doc, v, text := m.doc, m.ed.Version(), m.ed.Text()
	return func() tea.Msg { return countedMsg{doc, v, measure(text)} }
}

func (m *Model) say(text string, bad bool) tea.Cmd {
	m.notice = noticeMsg{oneLine(text), bad}
	m.noticeID++
	id := m.noticeID
	wait := 3 * time.Second
	if bad {
		wait = 10 * time.Second
	}
	return tea.Tick(wait, func(time.Time) tea.Msg { return clearNoticeMsg(id) })
}

func (m *Model) save() tea.Cmd {
	if m.saving {
		return nil // m.then, if set, is carried out when that save ends
	}
	if m.file.Path == "" {
		return m.askName("")
	}
	if m.file.Exists && !m.ed.Dirty() {
		return tea.Batch(m.say("Nothing to save", false), m.proceed())
	}
	return m.write(m.file.Path, !m.file.Exists)
}

func (m *Model) write(path string, create bool) tea.Cmd {
	m.saving = true
	doc, v, text, format := m.doc, m.ed.Version(), m.ed.Text(), m.file.Format
	return func() tea.Msg {
		return savedMsg{doc, path, v, fileio.Save(path, text, format, create)}
	}
}

func (m *Model) askName(problem string) tea.Cmd {
	m.dialog, m.inputErr = dialogSaveAs, oneLine(problem)
	m.input.SetValue(m.file.Path)
	m.input.CursorEnd()
	return m.input.Focus()
}

func (m *Model) saveAs(name string) tea.Cmd {
	name = strings.TrimSpace(name)
	if name == "" {
		m.inputErr = "Type a file name"
		return nil
	}
	if filepath.Ext(name) == "" {
		name += ".md"
	}
	path, err := filepath.Abs(name)
	if err != nil {
		m.inputErr = oneLine(err.Error())
		return nil
	}
	m.dialog = dialogNone
	m.file.Path, m.file.Exists = "", false
	return m.write(path, true)
}

// leave carries out a, asking first if that would lose changes.
func (m *Model) leave(a after) tea.Cmd {
	m.then = a
	if m.ed.Dirty() {
		m.dialog = dialogUnsaved
		return nil
	}
	if m.saving {
		return nil
	}
	return m.finish()
}

// proceed continues with m.then after a save, unless there are newer edits.
func (m *Model) proceed() tea.Cmd {
	if m.then == (after{}) {
		return nil
	}
	if m.ed.Dirty() {
		m.dialog = dialogUnsaved
		return nil
	}
	return m.finish()
}

func (m *Model) finish() tea.Cmd {
	a := m.then
	m.then = after{}
	switch {
	case a.quit:
		return tea.Quit
	case a.open != "":
		m.loading = true
		if m.ed.Dirty() { // the user chose to discard
			m.show(&fileio.File{})
		}
		return func() tea.Msg {
			f, err := fileio.Load(a.open)
			return loadedMsg{f, err}
		}
	}
	return nil
}

func (m *Model) openLink(target string) tea.Cmd {
	if platform.WebURL(target) != "" {
		return func() tea.Msg {
			if err := platform.OpenURL(target); err != nil {
				return noticeMsg{"Link not opened: " + err.Error(), true}
			}
			return noticeMsg{"Opened in your default app", false}
		}
	}
	if m.file.Path == "" {
		return m.say("Save this file before opening relative links", true)
	}
	path, err := platform.LocalFile(filepath.Dir(m.file.Path), target)
	if err != nil {
		return m.say("Link not opened: "+err.Error(), true)
	}
	if path == m.file.Path {
		return m.say("That link points to this file", false)
	}
	return m.leave(after{open: path})
}
