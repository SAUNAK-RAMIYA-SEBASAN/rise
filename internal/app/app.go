// Package app is the program's screen: it joins the editor, the preview, the
// bars and the dialogs, and carries out commands such as save and quit.
package app

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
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
	dialogWait // blocks editing until a save or load that m.then or m.loading needs is done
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
		id   int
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
	// clipMsg ends the clipboard operation with that id.
	clipMsg struct {
		id    int
		paste bool
		text  string
		seq   uint32
		err   error
	}
	clipTimeoutMsg int
	noticeMsg      struct {
		text string
		bad  bool
	}
	clearNoticeMsg int
)

// Model is the whole program.
type Model struct {
	theme         term.Theme
	later         func(time.Duration, tea.Msg) tea.Cmd // sends a message after a delay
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
	failed       bool // that render failed; do not repeat it
	pendingLine  int  // where to scroll once the render arrives, or -1
	previewStart int  // the preview's top line when it was last opened

	dialog   dialog
	then     after
	input    textinput.Model
	inputErr string
	helpTop  int
	quitting bool // decided; nothing may change any more
	saving   bool
	savingV  uint64
	again    bool // save once more when the current save ends
	discard  bool // carry out m.then without saving newer changes
	loading  bool
	loadID   int  // a load that was given up has an older id
	taken    bool // the file's name turned out to exist, so ask for another
	dragging bool

	// While the clipboard is in use, input waits in held, so that keys pressed
	// after a paste cannot overtake it.
	clipBusy  bool
	clipPaste bool // what the running operation is
	clipID    int
	held      []tea.Msg
	clip      string // the last text copied here
	clipOwn   bool   // the system refused clip, so prefer it while clipSeq is current
	clipSeq   uint32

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
	m := &Model{theme: th, later: later, cache: preview.NewCache(), input: in, pendingLine: -1}
	m.show(file)
	return m
}

func later(d time.Duration, msg tea.Msg) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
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
	m.rendered, m.rendering, m.failed = false, false, false
	m.again, m.discard, m.taken, m.loading = false, false, false, false
	m.then, m.dialog = after{}, dialogNone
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
	cmd := m.receive(msg)
	if m.doc == doc && m.ed.Version() != version {
		cmd = tea.Batch(cmd, m.later(400*time.Millisecond, countTickMsg{doc, m.ed.Version()}))
	}
	return m, tea.Batch(cmd, m.render())
}

// receive holds back input while the clipboard is in use.
func (m *Model) receive(msg tea.Msg) tea.Cmd {
	if m.quitting {
		return nil
	}
	if m.clipBusy {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
			m.held = append(m.held, msg)
			return nil
		}
	}
	cmd := m.update(msg)
	for !m.clipBusy && len(m.held) > 0 {
		next := m.held[0]
		m.held = m.held[1:]
		cmd = tea.Batch(cmd, m.update(next))
		if m.dialog != dialogNone {
			// These keys were not meant as answers to a dialog nobody has seen.
			m.held = nil
		}
	}
	return cmd
}

// useClipboard runs f in the background and holds input until it is done.
func (m *Model) useClipboard(paste bool, f func() clipMsg) tea.Cmd {
	m.clipBusy, m.clipPaste = true, paste
	m.clipID++
	id := m.clipID
	return tea.Batch(func() tea.Msg {
		msg := f()
		msg.id, msg.paste = id, paste
		return msg
	}, m.later(2*time.Second, clipTimeoutMsg(id)))
}

func (m *Model) clipDone(msg clipMsg) tea.Cmd {
	if !m.clipBusy || msg.id != m.clipID {
		return nil
	}
	m.clipBusy = false
	if msg.paste {
		text := msg.text
		var cmd tea.Cmd
		if msg.err != nil || m.clipOwn && msg.seq == m.clipSeq {
			text = m.clip
		}
		if msg.err != nil && !errors.Is(msg.err, platform.ErrUnsupported) {
			if text == "" {
				return m.say("Could not read the clipboard: "+msg.err.Error(), true)
			}
			cmd = m.say("Could not read the clipboard, so this is the last text copied in rise", true)
		}
		if text = term.Clean(text); text == "" {
			return cmd
		}
		if m.dialog == dialogSaveAs {
			return tea.Batch(cmd, m.pasteName(text))
		}
		m.ed.Insert(text)
		return cmd
	}
	m.clipOwn, m.clipSeq = msg.err != nil, msg.seq
	if errors.Is(msg.err, platform.ErrUnsupported) {
		return tea.SetClipboard(m.clip)
	}
	if msg.err != nil {
		return m.say("Copied inside rise only: "+msg.err.Error(), true)
	}
	return nil
}

func (m *Model) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = max(msg.Width, 0), max(msg.Height, 0)
		m.resize()

	case savedMsg:
		return m.saved(msg)

	case loadedMsg:
		if msg.id != m.loadID || !m.loading {
			return nil
		}
		m.loading, m.dialog = false, dialogNone
		if msg.err != nil {
			return m.say("Not opened: "+msg.err.Error(), true)
		}
		m.show(msg.file)
		return m.count()

	case renderedMsg:
		if msg.id != m.renderID {
			return nil
		}
		m.rendering = false
		if msg.err != nil {
			m.failed = true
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

	case clipMsg:
		return m.clipDone(msg)
	case clipTimeoutMsg:
		if !m.clipBusy || int(msg) != m.clipID {
			return nil
		}
		m.clipBusy = false
		// Do not wait again for every other clipboard key already pressed.
		m.held = slices.DeleteFunc(m.held, func(msg tea.Msg) bool {
			k, ok := msg.(tea.KeyPressMsg)
			return ok && key.Matches(k, keys.Copy, keys.Cut, keys.Paste)
		})
		if m.clipPaste {
			return m.say("Nothing pasted: the clipboard is not responding", true)
		}
		m.clipOwn, m.clipSeq = true, platform.ClipboardSequence()
		return m.say("Copied inside rise only: the clipboard is not responding", true)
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
			return m.pasteName(msg.Content)
		}
		if m.dialog == dialogNone && m.mode == modeEdit {
			msg.Content = term.Clean(msg.Content)
			return m.ed.Update(msg)
		}
	case tea.MouseMsg:
		return m.mouse(msg)
	default:
		if m.dialog == dialogSaveAs {
			return m.updateInput(msg)
		}
	}
	return nil
}

// updateInput keeps characters that could disguise a name out of the dialog.
func (m *Model) updateInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	if v := m.input.Value(); visible(v) != v {
		m.input.SetValue(visible(v))
	}
	return cmd
}

// pasteName accepts a path the way Explorer copies it, in quotes.
func (m *Model) pasteName(text string) tea.Cmd {
	text = strings.TrimSpace(strings.Trim(strings.TrimSpace(text), `"`))
	return m.updateInput(tea.PasteMsg{Content: text})
}

func visible(s string) string {
	return strings.Map(func(r rune) rune {
		if term.SafeRune(r) != r {
			return -1
		}
		return r
	}, s)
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
			cmd := m.save()
			if m.saving {
				m.dialog = dialogWait
			}
			return cmd
		case "d", "D":
			m.dialog, m.discard = dialogNone, true
			return m.finish()
		case "esc", "c", "C":
			m.dialog, m.then = dialogNone, after{}
		}
		return nil
	case dialogWait:
		switch {
		case msg.String() == "esc":
			m.dialog, m.then, m.discard = dialogNone, after{}, false
			m.loading = false
		case key.Matches(msg, keys.Quit) && m.then.quit:
			m.quitting = true // the save may never end
			return tea.Quit
		}
		return nil
	case dialogSaveAs:
		switch msg.String() {
		case "esc":
			m.dialog, m.then, m.discard = dialogNone, after{}, false
			return nil
		case "enter":
			return m.saveAs(m.input.Value())
		}
		if key.Matches(msg, keys.Paste) {
			return m.paste()
		}
		m.inputErr = ""
		return m.updateInput(msg)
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
		return m.paste()
	}
	msg.Text = term.Clean(msg.Text)
	return m.ed.Update(msg)
}

func (m *Model) paste() tea.Cmd {
	return m.useClipboard(true, func() clipMsg {
		text, err := platform.ReadClipboard()
		return clipMsg{text: text, err: err, seq: platform.ClipboardSequence()}
	})
}

func (m *Model) copy() tea.Cmd {
	text := m.ed.SelectedText()
	if text == "" {
		return nil
	}
	m.clip = text
	return m.useClipboard(false, func() clipMsg {
		err := platform.WriteClipboard(text)
		return clipMsg{err: err, seq: platform.ClipboardSequence()}
	})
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
	if (m.rendered || m.rendering || m.failed) && m.renderedVer == v && m.renderedW == w {
		return nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.renderID++
	m.failed = false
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
	wait := 3 * time.Second
	if bad {
		wait = 10 * time.Second
	}
	return m.later(wait, clearNoticeMsg(m.noticeID))
}

func (m *Model) save() tea.Cmd {
	if m.saving {
		// Newer edits are saved when this save ends.
		m.again = m.ed.Version() != m.savingV
		return nil
	}
	if m.file.Path == "" || m.taken {
		return m.askName("")
	}
	if m.file.Exists && !m.ed.Dirty() {
		return m.say("Nothing to save", false)
	}
	return m.write(m.file.Path, !m.file.Exists)
}

func (m *Model) write(path string, create bool) tea.Cmd {
	m.saving, m.savingV = true, m.ed.Version()
	if m.then != (after{}) {
		m.dialog = dialogWait
	}
	doc, v, text, format := m.doc, m.ed.Version(), m.ed.Text(), m.file.Format
	return func() tea.Msg {
		return savedMsg{doc, path, v, fileio.Save(path, text, format, create)}
	}
}

func (m *Model) saved(msg savedMsg) tea.Cmd {
	m.saving = false
	if msg.doc != m.doc {
		return nil
	}
	again, waiting := m.again && !m.discard, m.dialog == dialogWait
	m.again = false
	if waiting {
		m.dialog = dialogNone
	}
	if msg.err != nil {
		if m.dialog != dialogUnsaved { // that question still needs its answer
			m.then, m.discard = after{}, false
		}
		if errors.Is(msg.err, fileio.ErrExists) {
			m.taken = true
			if waiting {
				cmd := m.askName(msg.err.Error())
				m.input.SetValue(visible(msg.path)) // to correct, not retype
				m.input.CursorEnd()
				return cmd
			}
		}
		return m.say("Not saved: "+msg.err.Error(), true)
	}
	m.file.Path, m.file.Exists, m.taken = msg.path, true, false
	m.ed.MarkSaved(msg.version)
	switch {
	case again && m.ed.Dirty():
		return m.save()
	case waiting && m.then != (after{}):
		return m.finish()
	case m.dialog == dialogUnsaved && !m.ed.Dirty():
		m.dialog = dialogNone
		return m.finish()
	}
	return m.say("Saved", false)
}

func (m *Model) askName(problem string) tea.Cmd {
	m.dialog, m.inputErr = dialogSaveAs, oneLine(problem)
	m.input.SetValue(visible(m.file.Path))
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
	cmd := m.write(path, true)
	m.dialog = dialogWait // the name may be taken, and then the question returns
	return cmd
}

// leave carries out a, asking first if that would lose changes. Once it is
// decided, a dialog blocks editing until a is done, so nothing typed in the
// meantime can be lost.
func (m *Model) leave(a after) tea.Cmd {
	m.then, m.discard = a, false
	if m.ed.Dirty() && !(m.saving && m.ed.Version() == m.savingV) {
		m.dialog = dialogUnsaved
		return nil
	}
	return m.finish()
}

// finish carries out m.then. Quitting would cut a running save short, so it
// waits for that first.
func (m *Model) finish() tea.Cmd {
	if m.saving {
		m.dialog = dialogWait
		return nil
	}
	a := m.then
	m.then, m.discard = after{}, false
	switch {
	case a.quit:
		m.quitting = true
		return tea.Quit
	case a.open != "":
		m.loading, m.dialog = true, dialogWait
		m.loadID++
		id := m.loadID
		return func() tea.Msg {
			f, err := fileio.Load(a.open)
			return loadedMsg{f, err, id}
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
