package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/editor"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/preview"
)

// add opens file in a new tab at the end, without showing it.
// firstMode is the view a file opens in. Most are opened to be read, but there
// is nothing to read in a new one, and only Markdown looks right in Preview.
func firstMode(file *fileio.File) mode {
	if file.Exists && platform.IsMarkdownName(file.Path) && strings.TrimSpace(file.Text) != "" {
		return modePreview
	}
	return modeEdit
}

func (m *Model) add(file *fileio.File) *tab {
	m.lastDoc++
	first := firstMode(file)
	t := &tab{mode: first, file: file, doc: m.lastDoc, ed: editor.New(file.Text, m.theme), pv: preview.New(m.theme)}
	file.Text = "" // the editor owns the text now
	m.tabs = append(m.tabs, t)
	t.apply(m)
	return t
}

// apply passes the settings on to the views.
func (t *tab) apply(m *Model) {
	t.ed.SetLineNumbers(m.config.LineNumbers)
	t.ed.SetHighlight(m.config.Colors)
	t.pv.SetLineNumbers(m.config.LineNumbers)
}

// dropPreview frees the rendered document of a tab that is not visible.
func (t *tab) dropPreview(m *Model) {
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	t.renderID++
	if t.rendered && t.pendingLine < 0 {
		t.pendingLine = t.pv.TopLine()
		if t.mode == modePreview && t.pendingLine != t.previewStart {
			// Edit follows the scrolling, as it would on a toggle.
			t.ed.ScrollToLine(t.pendingLine)
			t.moved = true
		}
	}
	t.rendered, t.rendering, t.failed = false, false, false
	t.shownVer, t.tickedVer = 0, 0
	t.pv = preview.New(m.theme)
	t.apply(m)
}

// choose shows t.
func (m *Model) choose(t *tab) {
	m.atHome = false
	if m.tab == t {
		return
	}
	if m.tab != nil {
		m.ed.SetQuery(editor.Query{})
		m.dropPreview(m)
	}
	m.tab = t
	m.dragging = false
	m.find.from = t.ed.Position()
	if m.mode == modePreview {
		m.closeFind()
	} else if m.find.open {
		m.ed.SetQuery(m.find.current())
	}
	m.resize()
}

func (m *Model) byDoc(doc int) *tab {
	for _, t := range m.tabs {
		if t.doc == doc {
			return t
		}
	}
	return nil
}

func (m *Model) step(by int) tea.Cmd {
	i := slices.Index(m.tabs, m.tab)
	m.choose(m.tabs[(i+by+len(m.tabs))%len(m.tabs)])
	return nil
}

func (m *Model) newTab() tea.Cmd {
	m.choose(m.add(&fileio.File{}))
	return m.count()
}

// remove takes t away. There is always one tab left, and without files the list
// is shown, if there is one.
func (m *Model) remove(t *tab) tea.Cmd {
	i := slices.Index(m.tabs, t)
	if i < 0 {
		return nil
	}
	if t.cancel != nil {
		t.cancel()
	}
	last := len(m.tabs) == 1
	if last {
		m.add(&fileio.File{})
	}
	next := i + 1
	if next == len(m.tabs) {
		next = i - 1
	}
	if m.tab == t {
		m.choose(m.tabs[next])
	}
	m.tabs = slices.Delete(m.tabs, i, i+1)
	if last && m.home != nil {
		m.atHome = true
		return m.searchHome()
	}
	return nil
}

func (m *Model) remember(f *fileio.File, keep bool) tea.Cmd {
	if f.Path == "" || !f.Exists && keep {
		return nil
	}
	store, path := m.store, f.Path
	return func() tea.Msg {
		store.Touch(path, keep) // losing this list is not worth a message
		return nil
	}
}

func (m *Model) save() tea.Cmd {
	if m.isSettings(m.tab) && len(m.changes) > 0 {
		return m.say("Settings are being written; save again in a moment", true)
	}
	if m.saving {
		// Newer edits are saved when this save ends.
		m.again, m.quiet = m.ed.Version() != m.savingV, false
		return nil
	}
	if m.file.Path == "" || m.taken {
		return m.askName("")
	}
	if m.conflict {
		return m.askConflict()
	}
	if m.file.Exists && !m.unsaved() {
		return m.say("Nothing to save", false)
	}
	return m.write(m.tab, m.file.Path, m.believed())
}

// write saves t to path if the disk still holds known.
func (m *Model) write(t *tab, path string, known fileio.State) tea.Cmd {
	t.saving, t.savingV, t.savingOn, t.given, t.quiet = true, t.ed.Version(), known, false, false
	doc, v, text, format := t.doc, t.savingV, t.ed.Text(), t.file.Format
	return func() tea.Msg {
		disk, err := fileio.Save(path, text, format, known)
		return savedMsg{doc, path, v, disk, err}
	}
}

func (m *Model) saved(msg savedMsg) tea.Cmd {
	t := m.byDoc(msg.doc)
	if t == nil {
		return nil
	}
	t.saving = false
	again := t.again && !t.dropped
	t.again = false
	// A wait is over only if this was the save it was for.
	waiting := m.dialog == dialogWait && !m.loading && (m.then != (after{}) || t == m.tab)
	if waiting {
		m.dialog = dialogNone
	}
	own := t.file.Exists && t.file.Path != "" && platform.SamePath(msg.path, t.file.Path)
	if own && (errors.Is(msg.err, fileio.ErrChanged) || t.gone && errors.Is(msg.err, fileio.ErrExists)) {
		return m.refused(t, msg.disk, waiting)
	}
	if msg.err != nil {
		if waiting {
			m.giveUp()
		}
		if errors.Is(msg.err, fileio.ErrExists) {
			t.taken = !t.file.Exists && platform.SamePath(msg.path, t.file.Path)
			if waiting {
				m.choose(t)
				cmd := m.askName(msg.err.Error())
				m.input.SetValue(visible(msg.path)) // to correct, not retype
				m.input.CursorEnd()
				return cmd
			}
		}
		return m.say("Not saved: "+msg.err.Error(), true)
	}
	t.file.Path, t.file.Exists, t.taken = msg.path, true, false
	t.file.Disk, t.looked, t.gone, t.conflict, t.restored = msg.disk, msg.disk, false, false, false
	t.ed.MarkSaved(msg.version)
	cmd := m.remember(t.file, true)
	if platform.SamePath(msg.path, m.store.Path()) {
		cmd = tea.Batch(cmd, m.reload())
	}
	switch {
	case again && t.ed.Dirty():
		cmd = tea.Batch(cmd, m.write(t, t.file.Path, t.believed()))
		if waiting {
			cmd = tea.Batch(cmd, m.wait())
		}
		return cmd
	case waiting:
		if m.then != (after{}) {
			return tea.Batch(cmd, m.advance())
		}
	case m.dialog == dialogUnsaved && t == m.tab && !t.unsaved():
		m.dialog = dialogNone
		return tea.Batch(cmd, m.advance())
	}
	if t.quiet {
		return cmd
	}
	return tea.Batch(cmd, m.say("Saved", false))
}

// refused handles a save that found another version, or no file, on the disk.
func (m *Model) refused(t *tab, disk fileio.State, waiting bool) tea.Cmd {
	cmd := m.diskIs(t, disk, nil)
	if !t.conflict { // it is gone, or back as it was, so saving is safe after all
		if t.quiet && t.gone { // only the user may create it again
			if waiting {
				cmd = tea.Batch(cmd, m.advance())
			}
			return cmd
		}
		if t.believed().Same(t.savingOn) { // nothing new, so it would fail again
			if waiting {
				m.giveUp()
			}
			return m.say("Not saved: something else has this name now. Use Save as", true)
		}
		cmd = m.write(t, t.file.Path, t.believed())
		if waiting {
			cmd = tea.Batch(cmd, m.wait())
		}
		return cmd
	}
	if waiting {
		m.choose(t)
		return m.askConflict()
	}
	return cmd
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
	if os.IsPathSeparator(name[len(name)-1]) {
		m.inputErr = "That is a folder; add a file name"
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
	if m.saving {
		m.inputErr = "Still saving; try again in a moment"
		return nil
	}
	known := fileio.State{}
	for _, t := range m.tabs {
		if t.file.Path == "" || !platform.SamePath(t.file.Path, path) {
			continue
		}
		if t != m.tab {
			m.inputErr = "That file is open in another tab"
			return nil
		}
		known = t.believed()
	}
	// The name may be taken, and then the question returns.
	return tea.Batch(m.write(m.tab, path, known), m.wait())
}

// leave carries out a, asking first about every change it would lose. While
// it is being decided a dialog blocks editing, so nothing typed in the
// meantime can be lost.
func (m *Model) leave(a after) tea.Cmd {
	m.giveUp()
	m.then = a
	return m.advance()
}

// giveUp cancels whatever a dialog was about.
func (m *Model) giveUp() {
	m.dialog, m.then, m.loading, m.noWait, m.queue = dialogNone, after{}, false, false, nil
	for _, t := range m.tabs {
		t.dropped, t.given = false, false
	}
}

// advance asks the next open question of m.then, waits for a running save, or
// carries it out. Quitting would cut a running save short.
func (m *Model) advance() tea.Cmd {
	if m.then == (after{}) {
		return nil
	}
	tabs := m.tabs
	if t := m.then.close; t != nil {
		tabs = []*tab{t}
	}
	wait := false
	for _, t := range tabs {
		covered := t.saving && (t.ed.Version() == t.savingV || t.again)
		if t.unsaved() && !t.dropped && !covered {
			m.choose(t)
			m.dialog = dialogUnsaved
			m.question++
			return nil
		}
		wait = wait || t.saving && !t.given
	}
	if wait || m.then.quit && len(m.changes) > 0 && !m.noWait {
		return m.wait()
	}
	a := m.then
	if a.quit {
		m.quitting = true
		return tea.Quit
	}
	m.giveUp()
	return m.remove(a.close)
}

// wait shows that something is running, and after a while offers a way out.
func (m *Model) wait() tea.Cmd {
	m.dialog, m.slow = dialogWait, false
	m.waitID++
	return m.later(2*time.Second, slowMsg(m.waitID))
}

type slowMsg int

// load opens path in a tab, or shows the tab that already has it. With must
// set, a file that does not exist is an error instead of a new file.
func (m *Model) load(path string, must bool) tea.Cmd {
	abs, err := filepath.Abs(path)
	if err != nil {
		return m.say("Not opened: "+err.Error(), true)
	}
	m.giveUp() // a dialog must not leave its plan behind
	open := map[*tab]string{}
	for _, t := range m.tabs {
		if t.file.Path != "" {
			open[t] = t.file.Path
		}
		if t.file.Path != "" && platform.SamePath(t.file.Path, abs) {
			m.choose(t)
			return m.remember(t.file, true)
		}
	}
	m.loading = true
	m.loadID++
	id := m.loadID
	return tea.Batch(m.wait(), func() tea.Msg {
		f, err := fileio.Load(abs)
		if err == nil && must && !f.Exists {
			err = errGone
		}
		msg := loadedMsg{file: f, err: err, id: id, path: abs}
		if err == nil {
			// The same file can have two paths, through a link for example.
			for t, path := range open {
				if platform.SameFile(path, abs) {
					msg.same = t
				}
			}
		}
		return msg
	})
}

var errGone = errors.New("the file no longer exists")

func (m *Model) loaded(msg loadedMsg) tea.Cmd {
	if msg.id != m.loadID || !m.loading {
		return nil
	}
	rest := m.queue
	m.queue = nil
	cmd := m.opened(msg)
	if len(rest) > 0 && m.dialog == dialogNone {
		cmd = tea.Batch(cmd, m.loadAll(rest))
	}
	return cmd
}

func (m *Model) opened(msg loadedMsg) tea.Cmd {
	m.loading, m.dialog = false, dialogNone
	if msg.into != nil {
		return m.reloaded(msg)
	}
	if msg.err != nil {
		cmd := m.say("Not opened: "+msg.err.Error(), true)
		if errors.Is(msg.err, errGone) {
			cmd = tea.Batch(cmd, m.remember(&fileio.File{Path: msg.path}, false))
		}
		return cmd
	}
	if msg.same != nil {
		m.choose(msg.same)
		return m.say("This file was already open under another path", false)
	}
	old := m.tab
	t := m.add(msg.file)
	if m.atHome {
		t.listed, t.listedVer, t.noText = true, t.ed.Version(), t.mode == modeEdit
	}
	m.choose(t)
	if old.blank() {
		m.remove(old) // an untouched untitled tab has served its purpose
	}
	return tea.Batch(m.count(), m.remember(t.file, true))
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
	if platform.MediaKind(target) != "" {
		return m.openMedia(target)
	}
	doc, inputs, dir := m.doc, m.inputs, filepath.Dir(m.file.Path)
	return func() tea.Msg {
		path, err := platform.LocalFile(dir, target)
		return linkMsg{doc, inputs, path, err}
	}
}

type linkMsg struct {
	doc    int
	inputs int // anything pressed since means the user has moved on
	path   string
	err    error
}

func (m *Model) linkReady(msg linkMsg) tea.Cmd {
	if msg.err != nil {
		return m.say("Link not opened: "+msg.err.Error(), true)
	}
	if platform.SamePath(msg.path, m.file.Path) {
		return m.say("That link points to this file", false)
	}
	return m.load(msg.path, true)
}

// reload reads the settings again and applies them everywhere.
func (m *Model) reload() tea.Cmd {
	return func() tea.Msg {
		c, err := m.store.Load()
		return configMsg{c, err}
	}
}

type configMsg struct {
	config config.Config
	err    error
}

func (m *Model) configure(c config.Config) {
	m.config = c
	for _, t := range m.tabs {
		t.apply(m)
	}
	m.resize()
}
