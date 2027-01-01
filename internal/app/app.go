// Package app is the program's screen: it joins the editor, the preview, the
// bars and the dialogs, and carries out commands such as save and quit.
package app

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/editor"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/picture"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/preview"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/recovery"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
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
	dialogPicker
	dialogConflict // two versions of the current file
	dialogRecover  // copies left by a crash
	dialogDiff     // the differences that one of the last two is about, on a whole page
	dialogWait     // blocks editing until a save or load that m.then or m.loading needs is done
)

// after is what to do once unsaved changes are dealt with.
type after struct {
	quit  bool
	close *tab
}

type (
	savedMsg struct {
		doc     int
		path    string
		version uint64
		disk    fileio.State // as saved, or what stood in the way
		err     error
	}
	loadedMsg struct {
		file *fileio.File
		err  error
		id   int
		path string
		same *tab // the file is open there already
		into *tab // reload it there
	}
	renderedMsg struct {
		tab int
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

// tab is one open file.
type tab struct {
	file    *fileio.File
	doc     int // unique for the life of the program
	mode    mode
	ed      *editor.Editor
	pv      *preview.Preview
	stats   stats
	counted uint64

	renderID     int
	cancel       context.CancelFunc
	rendering    bool
	rendered     bool // the preview holds a document for this file
	renderedVer  uint64
	renderedOpt  options
	failed       bool   // that render failed; do not repeat it
	shownVer     uint64 // the version the preview shows
	tickedVer    uint64 // the same, but with the check boxes ticked since
	pendingLine  int    // where to scroll once the render arrives, or -1
	previewStart int    // the preview's top line when it was last opened
	moved        bool   // the reader has gone elsewhere, so the caret has to follow

	saving   bool
	savingV  uint64
	savingOn fileio.State // what the running save expects on the disk
	again    bool         // save once more when the current save ends
	taken    bool         // the file's name turned out to exist, so ask for another
	dropped  bool         // the user chose to discard its changes, while m.then is set
	quiet    bool         // the running save was not asked for by the user
	restored bool         // from a recovery copy, so only the user may save it
	autoVer  uint64       // the version an auto-save is planned for

	changedVer uint64    // the newest version protect has seen
	changedAt  time.Time // when it saw it
	dueAt      time.Time // since when the recovery copy is out of date

	looked   fileio.State // the disk when it was last checked
	gone     bool         // the file was deleted
	conflict bool         // the disk holds seen, which is not what this tab is based on
	seen     fileio.State
	asked    fileio.State // the version that the open question is about
	given    bool         // the user chose not to wait for its save, while m.then is set

	listed    bool   // opened from the file list
	listedVer uint64 // the version it had then
	noText    bool   // and there was nothing to read
}

// Model is the whole program. The current tab is embedded.
type Model struct {
	*tab
	tabs    []*tab
	lastDoc int

	theme         term.Theme
	later         func(time.Duration, tea.Msg) tea.Cmd // sends a message after a delay
	store         *config.Store
	config        config.Config
	width, height int
	reading       bool      // preview without the bars
	home          *home     // the file list; nil if rise was started with a file
	atHome        bool      // it is on the screen
	diff          *diffView // while dialogDiff is open
	diffs         int
	cache         *preview.Cache

	pictures   *picture.Store
	picturing  bool // one is being loaded
	screenCaps tea.ImageSupportMsg
	noColor    bool

	dialog         dialog
	then           after
	input          textinput.Model
	inputErr       string
	helpTop        int
	picker         picker
	find           finder
	question       int    // counts the unsaved-changes questions
	lastKey        string // to tell a held key from a new press
	lastAt         time.Time
	clickX, clickY int // the last click in Preview
	clickAt        time.Time
	lastClick      clicked
	waiting        waiting
	heldTime       time.Duration // the longest pause before a held key repeats
	repeatTime     time.Duration // and the longest one between two repeats
	inputs         int           // key presses and clicks so far
	noWait         bool          // the user chose not to wait for the settings, while m.then is set
	now            func() time.Time
	waitID         int
	slow           bool                   // the wait takes so long that giving up is offered
	changes        []func(*config.Config) // settings still to be written
	rec            *recovery.Session
	found          *recovery.Found
	restoring      []recovery.Copy // restored, but without a copy of their own yet
	copies         map[int]uint64  // the version each tab's copy holds
	backing        bool            // copies are being written
	backupDue      bool            // a timer runs for the next ones
	backupBad      bool            // the last ones failed, and the user knows
	checking       bool            // the disk is being looked at
	quitting       bool            // decided; nothing may change any more
	loading        bool
	loadID         int // a load that was given up has an older id
	dragging       bool
	queue          []string      // files to open after the one that is loading
	drop           dropMsg       // files whose path was just pasted
	piped          bool          // started with the output of another program
	missed         []config.Spot // tabs of the last time that could not be opened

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

// New returns the program showing files in tabs, or an untitled one.
func New(store *config.Store, files ...*fileio.File) *Model {
	th := term.NewTheme()
	m := &Model{theme: th, later: later, now: time.Now, store: store, cache: preview.NewCache(), input: newInput(th),
		pictures: picture.NewStore(), screenCaps: tea.ImageSupportMsg{CellWidth: 10, CellHeight: 20}}
	var err error
	if m.config, err = store.Load(); err != nil {
		m.notice = noticeMsg{oneLine(err.Error()), true}
	}
	m.Keyboard(0, 0)
	m.Protect("")
	m.copies = map[int]uint64{}
	m.picker.input = newInput(th)
	m.find.query, m.find.with = newInput(th), newInput(th)
	if len(files) == 0 {
		files = []*fileio.File{{}}
	}
	for _, f := range files {
		m.add(f)
	}
	m.choose(m.tabs[0])
	return m
}

func newInput(th term.Theme) textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	in.CharLimit = 4096 // a pasted megabyte would freeze every key press
	in.SetVirtualCursor(false)
	plain := textinput.StyleState{Text: th.Text, Placeholder: th.Muted, Suggestion: th.Muted, Prompt: th.Text}
	in.SetStyles(textinput.Styles{Focused: plain, Blurred: plain})
	return in
}

func later(d time.Duration, msg tea.Msg) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return msg })
}

// Init implements tea.Model.
func (m *Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.later(checkEvery, checkTickMsg{})}
	if m.home != nil {
		cmds = append(cmds, m.searchHome())
	}
	var paths []string
	for _, t := range m.tabs {
		cmds = append(cmds, t.count())
		if t.file.Exists {
			paths = append(paths, t.file.Path)
		}
	}
	if m.notice.text != "" {
		cmds = append(cmds, m.later(6*time.Second, clearNoticeMsg(m.noticeID)))
	}
	return tea.Batch(append(cmds, func() tea.Msg {
		for _, p := range slices.Backward(paths) {
			m.store.Touch(p, true)
		}
		return nil
	})...)
}

func (m *Model) bars() bool {
	return m.height >= 3 && !(m.reading && m.mode == modePreview && m.notice.text == "")
}

// footer is how many rows the find bar and the status bar take together. If
// there is no room for all of them, the status bar goes first.
func (m *Model) footer() int {
	if !m.bars() {
		return 0
	}
	return max(1, min(1+m.find.rows(), m.height-2))
}

// body returns the first row and the height of the area between the bars.
func (m *Model) body() (top, height int) {
	if m.bars() {
		return 1, m.height - 1 - m.footer()
	}
	return 0, m.height
}

func (m *Model) resize() {
	_, h := m.body()
	m.ed.SetSize(m.width, h)
	m.pv.SetSize(m.width, h)
	m.pv.SetSourceLines(m.ed.LineCount())
	m.input.SetWidth(max(1, min(60, m.width-6)))
	m.picker.input.SetWidth(max(1, min(pickerWidth, m.width-4)-2))
	m.find.setWidth(m.width)
	if m.home != nil {
		m.home.input.SetWidth(max(1, min(60, m.width-10)))
	}
}

// Update implements tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	version, doc := m.ed.Version(), m.doc
	cmd := m.receive(msg)
	if m.doc == doc && m.ed.Version() != version {
		m.pv.SetSourceLines(m.ed.LineCount())
		cmd = tea.Batch(cmd, m.later(400*time.Millisecond, countTickMsg{doc, m.ed.Version()}))
	}
	return m, tea.Batch(cmd, m.render(), m.loadPicture(), m.protect())
}

// receive handles a message, and input that was kept back before it.
func (m *Model) receive(msg tea.Msg) tea.Cmd {
	if m.quitting {
		return nil
	}
	msgs, cmd := m.sort(msg)
	cmds := []tea.Cmd{cmd}
	before := m.place()
	for _, msg := range msgs {
		switch msg.(type) {
		case tea.KeyPressMsg, tea.PasteMsg, tea.MouseMsg:
			if m.dialog != dialogNone && m.place() != before {
				continue // the one before it has brought up a question
			}
		}
		cmds = append(cmds, m.inTurn(msg))
	}
	return tea.Batch(cmds...)
}

// inTurn handles msg unless the clipboard is in use.
func (m *Model) inTurn(msg tea.Msg) tea.Cmd {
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
		dialog, question := m.dialog, m.question
		cmd = tea.Batch(cmd, m.update(next))
		if m.dialog != dialogNone && (m.dialog != dialog || m.question != question) {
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
		if in := m.activeInput(); in != nil {
			return tea.Batch(cmd, m.pasteInput(text))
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
		return m.loaded(msg)

	case renderedMsg:
		t := m.byDoc(msg.tab)
		if t == nil || msg.id != t.renderID {
			return nil
		}
		t.rendering = false
		if msg.err != nil {
			t.failed = true
			return m.say("Preview failed: "+msg.err.Error(), true)
		}
		t.rendered, t.shownVer = true, t.renderedVer
		t.pv.SetDocument(msg.doc)
		if t.pendingLine >= 0 {
			t.pv.ScrollToLine(t.pendingLine)
			t.pendingLine = -1
			t.previewStart = t.pv.TopLine()
		}

	case headingsMsg:
		m.outlineReady(msg)
	case recentMsg:
		return m.recentReady(msg)
	case configMsg:
		if msg.err != nil {
			return m.say(msg.err.Error(), true)
		}
		m.configure(msg.config)
	case filesMsg:
		m.filesReady(msg)
	case homeMsg:
		return m.filesFound(msg)
	case diffMsg:
		return m.diffReady(msg)
	case lastMsg:
		return m.lastReady(msg)

	case tea.FocusMsg:
		m.pictures.Recheck()
		return m.checkFiles()
	case tea.ImageSupportMsg:
		if msg.CellWidth > 0 && msg.CellHeight > 0 {
			m.screenCaps = msg
		}
	case tea.ColorProfileMsg:
		if msg.Profile <= colorprofile.Ascii {
			m.noColor = true
			return tea.RequestImageSupport
		}
		m.noColor = false
	case pictureMsg:
		m.picturing = false
		m.pv.PicturesChanged()
	case checkTickMsg:
		return tea.Batch(m.checkFiles(), m.later(checkEvery, checkTickMsg{}))
	case checkedMsg:
		return m.filesChecked(msg)
	case autoSaveMsg:
		return m.autoSave(msg)
	case backupTickMsg:
		m.backupDue = false
		return m.backup(m.ripe())
	case backedMsg:
		return m.backed(msg)
	case restoredMsg:
		return m.restore(msg)

	case countTickMsg:
		if t := m.byDoc(msg.doc); t != nil && msg.version == t.ed.Version() {
			return t.count()
		}
	case countedMsg:
		if t := m.byDoc(msg.doc); t != nil {
			t.stats, t.counted = msg.stats, msg.version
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
			m.resize()
		}

	case preview.OpenLinkMsg:
		if m.dialog == dialogNone && msg.From == m.pv { // it must not replace a question
			return m.openLink(msg.URL)
		}
	case preview.TickMsg:
		if m.dialog == dialogNone && msg.From == m.pv {
			return m.tick(msg.Offset)
		}
	case preview.CopyMsg:
		if m.dialog == dialogNone && msg.From == m.pv {
			return m.copyCode(msg.Text)
		}
	case dropMsg:
		return m.dropReady(msg)
	case preview.SeekMsg:
		return m.pv.Update(msg) // goes on looking for the next link
	case linkMsg:
		if m.dialog == dialogNone && msg.doc == m.doc && msg.inputs == m.inputs {
			return m.linkReady(msg)
		}
	case slowMsg:
		m.slow = m.slow || int(msg) == m.waitID
	case configSavedMsg:
		return m.configSaved(msg)

	case tea.KeyPressMsg:
		return m.keyPress(msg)
	case tea.PasteMsg:
		// Between WezTerm and a program, Windows adds one for each Shift.
		if msg.Content = strings.ReplaceAll(msg.Content, "\x00", ""); msg.Content == "" {
			return nil // it must not delete the selection
		}
		if m.activeInput() != nil {
			return m.pasteInput(msg.Content)
		}
		if m.dialog == dialogNone {
			if m.mode == modeEdit && !m.atHome {
				msg.Content = term.Clean(msg.Content)
				m.ed.Update(msg)
			}
			return m.pasted(msg.Content)
		}
	case tea.MouseMsg:
		return m.mouse(msg)
	default:
		if in := m.activeInput(); in != nil {
			var cmd tea.Cmd
			*in, cmd = in.Update(msg)
			return cmd
		}
	}
	return nil
}

// activeInput is the text field that has the keyboard, if any.
func (m *Model) activeInput() *textinput.Model {
	switch m.dialog {
	case dialogSaveAs:
		return &m.input
	case dialogPicker:
		return &m.picker.input
	case dialogNone:
		if m.atHome {
			if m.home.finding {
				return &m.home.input
			}
			return nil
		}
		if m.bars() {
			return m.find.active()
		}
	}
	return nil
}

func (m *Model) homeInput() *textinput.Model {
	if m.home == nil {
		return nil
	}
	return &m.home.input
}

// updateInput sends msg to the active text field and acts on the new text.
// Characters that could disguise a name or reach the terminal are left out.
func (m *Model) updateInput(msg tea.Msg) tea.Cmd {
	in := m.activeInput()
	before := in.Value()
	if in == &m.find.query && m.find.fresh {
		switch msg := msg.(type) {
		case tea.PasteMsg:
			in.SetValue("")
		case tea.KeyPressMsg:
			if s := msg.String(); msg.Text != "" || s == "backspace" || s == "delete" {
				in.SetValue("")
			}
		}
		m.find.fresh = false
	}
	var cmd tea.Cmd
	*in, cmd = in.Update(msg)
	if v := in.Value(); visible(v) != v {
		in.SetValue(visible(v))
	}
	if in.Value() != before {
		switch in {
		case &m.picker.input:
			m.picker.filter()
		case m.homeInput():
			m.home.filter()
		case &m.find.query:
			m.search()
		}
	}
	return cmd
}

func (m *Model) pasteInput(text string) tea.Cmd {
	if m.dialog != dialogNone {
		// A path the way Explorer copies it is in quotes.
		text = strings.TrimSpace(strings.Trim(strings.TrimSpace(text), `"`))
	}
	if first, _, more := strings.Cut(text, "\n"); more {
		text = strings.TrimSuffix(first, "\r")
	}
	return m.updateInput(tea.PasteMsg{Content: text})
}

func visible(s string) string { return term.Strip(s) }

func (m *Model) keyPress(msg tea.KeyPressMsg) tea.Cmd {
	// A key held a little too long must not answer a question that has just
	// appeared. Not every terminal says that a key is repeating.
	now, name := m.now(), msg.String()
	held := msg.IsRepeat || name == m.lastKey && now.Sub(m.lastAt) < m.heldTime
	m.lastKey, m.lastAt = name, now
	m.clickAt = time.Time{}
	m.inputs++
	switch m.dialog {
	case dialogHelp:
		switch msg.String() {
		case "esc", "?", "f1", "ctrl+g", "enter", "q":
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
			if held || !m.readable() {
				return nil
			}
			m.dialog = dialogNone
			if !m.unsaved() { // the file has come back in the meantime
				return m.advance()
			}
			cmd := m.save()
			switch {
			case m.saving:
				cmd = tea.Batch(cmd, m.wait())
			case m.dialog == dialogNone: // it cannot be saved now
				m.giveUp()
			}
			return cmd
		case "d", "D":
			if held || !m.readable() {
				return nil
			}
			m.dialog, m.dropped = dialogNone, true
			return m.advance()
		case "esc", "c", "C":
			m.giveUp()
		}
		return nil
	case dialogConflict:
		return m.conflictKey(name, held)
	case dialogRecover:
		return m.recoverKey(name, held)
	case dialogDiff:
		return m.diffKey(name, held)
	case dialogPicker:
		return m.pickerKey(msg)
	case dialogWait:
		switch {
		case msg.String() == "esc":
			m.giveUp()
		case key.Matches(msg, keys.Quit) && m.then.quit && m.slow && m.width >= len(forceQuit)+4 && m.height >= 2:
			// These saves may never end. Other tabs are still asked about.
			for _, t := range m.tabs {
				t.given = t.saving
			}
			m.noWait = true
			return m.advance()
		}
		return nil
	case dialogSaveAs:
		switch msg.String() {
		case "esc":
			m.giveUp()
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

	if m.atHome {
		return m.homeKey(msg, held)
	}
	if cmd, done := m.findKey(msg); done {
		return cmd
	}
	for _, c := range commands {
		if key.Matches(msg, c.key) {
			return c.run(m)
		}
	}
	if s := msg.String(); len(s) == 5 && strings.HasPrefix(s, "alt+") && s[4] >= '1' && s[4] <= '9' {
		if i := int(s[4] - '1'); i < len(m.tabs) {
			m.choose(m.tabs[i])
		}
		return nil
	}
	if m.mode == modePreview {
		switch {
		case key.Matches(msg, keys.PreviewHelp):
			return m.help()
		case key.Matches(msg, keys.Reading), m.reading && msg.String() == "esc":
			return m.toggleReading()
		case m.home != nil && name == "esc":
			return m.goHome()
		}
		if held && name == "enter" {
			return nil // or a held key would start one program after the other
		}
		return m.pv.Update(msg)
	}
	switch {
	case name == "esc" && m.nothingYet():
		if held {
			return nil
		}
		return m.goHome()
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
	return m.toClipboard()
}

// toClipboard puts m.clip on the system's clipboard.
func (m *Model) toClipboard() tea.Cmd {
	text := m.clip
	return m.useClipboard(false, func() clipMsg {
		err := platform.WriteClipboard(text)
		return clipMsg{err: err, seq: platform.ClipboardSequence()}
	})
}

// clicked says when a click came and what was on the screen.
type clicked struct {
	at     time.Time
	x, y   int
	doc    int
	home   bool
	dialog dialog
}

func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	p := msg.Mouse()
	_, click := msg.(tea.MouseClickMsg)
	click = click && p.Button == tea.MouseLeft
	if click {
		m.inputs++
		// The second half of a double click must not hit what the first one has
		// brought up. In the top row, clicks are meant to follow each other.
		now := clicked{m.now(), p.X, p.Y, m.doc, m.atHome, m.dialog}
		last := m.lastClick
		if now.at.Sub(last.at) < 500*time.Millisecond && p.Y > 0 && (now.doc != last.doc || now.home != last.home || now.dialog != last.dialog) {
			if max(p.X-last.x, last.x-p.X) <= 1 && p.Y == last.y {
				m.lastClick.at = now.at // the third one must not either
			}
			return nil
		}
		m.lastClick = now
		if p.Y == 0 && m.dialog == dialogNone && !m.atHome {
			defer func() { m.lastClick = clicked{now.at, p.X, p.Y, m.doc, m.atHome, m.dialog} }()
		}
	}
	wheel := 0
	if _, ok := msg.(tea.MouseWheelMsg); ok {
		m.clickAt = time.Time{} // something else is under the pointer now
		switch p.Button {
		case tea.MouseWheelUp:
			wheel = -3
		case tea.MouseWheelDown:
			wheel = 3
		}
	}
	if _, ok := msg.(tea.MouseReleaseMsg); ok && m.dialog != dialogNone {
		m.dragging = false
	}
	switch m.dialog {
	case dialogNone:
	case dialogHelp:
		m.helpTop += wheel
		if click {
			m.dialog = dialogNone
		}
		return nil
	case dialogPicker:
		return m.pickerMouse(p, click, wheel)
	case dialogDiff:
		if wheel != 0 {
			m.diffScroll(wheel)
		}
		return nil
	default:
		return nil
	}
	if m.atHome {
		return m.homeMouse(p, click, wheel)
	}
	top, h := m.body()
	if !m.dragging && (p.Y < top || p.Y >= top+h) {
		if click {
			return m.clickBar(p.X, p.Y)
		}
		return nil
	}
	if click {
		m.dragging = true
		m.find.blur()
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
		if click {
			again := p.X == m.clickX && p.Y == m.clickY && m.now().Sub(m.clickAt) < 500*time.Millisecond
			m.clickX, m.clickY, m.clickAt = p.X, p.Y, m.now()
			if again {
				return nil // a double click must not open a link twice
			}
		}
		return m.pv.Update(inner)
	}
	return m.ed.Update(inner)
}

func (m *Model) clickBar(x, y int) tea.Cmd {
	if y != 0 {
		if row := y - (m.height - m.footer()); row < m.find.rows() {
			if m.find.focus < 0 {
				m.find.from = m.ed.Position()
			}
			if m.footer() < m.find.rows() { // only the active row is drawn
				row = max(0, m.find.focus)
			}
			return m.find.focusOn(row)
		}
		if m.hasHelpButton() && x >= m.width-3 {
			return m.help()
		}
		return nil
	}
	for _, part := range m.toggleParts() {
		if x >= part.x && x < part.x+lipgloss.Width(part.label) {
			if part.other || part.mode != m.mode {
				m.toggle(1 - m.mode)
			}
			return nil
		}
	}
	_, spots := m.tabBar(m.toggleStart())
	for _, s := range spots {
		if x >= s.from && x < s.to {
			m.choose(s.tab)
		}
	}
	return nil
}

func (m *Model) help() tea.Cmd {
	m.dialog, m.helpTop = dialogHelp, 0
	return nil
}

func (m *Model) toggleReading() tea.Cmd {
	if m.mode != modePreview {
		m.toggle(modePreview)
		m.reading = true
	} else {
		m.reading = !m.reading
	}
	m.resize()
	return nil
}

// toggle switches views and keeps the same place in the text.
func (m *Model) toggle(to mode) {
	if to == m.mode {
		return
	}
	m.dragging = false
	m.mode = to
	if to == modePreview {
		m.closeFind()
	}
	m.resize()
	if to == modePreview {
		m.pictures.Recheck()
		line := m.ed.TopLine()
		m.pendingLine = line
		if m.rendered && m.renderedVer == m.ed.Version() && m.renderedOpt == m.options() {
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
		m.moved = true
	}
	// Whatever is typed now belongs to what is on the screen. Without the
	// reader moving, the caret stays where the user left it.
	if _, _, ok := m.ed.Cursor(); m.moved && !ok && m.width > 0 {
		top := m.ed.TopLine()
		m.ed.Place(editor.Position{Line: top}, top)
	}
	m.moved = false
}

// options are the settings a rendered document depends on.
type options struct {
	Width, MaxText int
	Highlight      bool
	NoColor        bool
	Pictures       picture.Source // zero if images are shown as text
}

func (m *Model) options() options {
	return options{m.pv.ContentWidth(), m.config.TextWidth, m.config.Colors, m.noColor, m.pictureSource()}
}

// render starts a background render if the visible preview is out of date.
func (m *Model) render() tea.Cmd {
	if m.mode != modePreview || m.width == 0 || m.height == 0 {
		return nil
	}
	v, opt := m.ed.Version(), m.options()
	if (m.rendered || m.rendering || m.failed) && m.renderedVer == v && m.renderedOpt == opt {
		return nil
	}
	if m.cancel != nil {
		m.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.renderID++
	m.failed = false
	m.rendering, m.renderedVer, m.renderedOpt = true, v, opt
	doc, id, text, cache := m.doc, m.renderID, m.ed.Text(), m.cache
	full := preview.Options{Width: opt.Width, MaxText: opt.MaxText, Highlight: opt.Highlight, NoColor: opt.NoColor, Theme: m.theme}
	if opt.Pictures.Store != nil {
		full.Pictures = &opt.Pictures
	}
	return func() tea.Msg {
		defer cancel()
		d, err := preview.Render(ctx, text, full, cache)
		return renderedMsg{doc, id, d, err}
	}
}

func (m *tab) count() tea.Cmd {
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
	m.resize() // reading view shows the bars for it
	return m.later(wait, clearNoticeMsg(m.noticeID))
}
