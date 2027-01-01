package app

import (
	"errors"
	"fmt"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/recovery"
)

// This file protects the user's text: it notices what other programs do to the
// open files, keeps recovery copies, and saves by itself if that is turned on.
//
// Nothing here opens a question by itself while the user works, since the next
// key typed would answer it. A tab is only marked, and saving asks.

const (
	checkEvery    = 3 * time.Second
	backupTick    = time.Second      // runs only while a copy is out of date
	backupPause   = 2 * time.Second  // copy when typing has stopped for so long,
	backupMost    = 10 * time.Second // or at the latest after this
	backupLarge   = 30 * time.Second // for large texts, and after a failure
	largeText     = 1 << 20
	autoSaveAfter = 1500 * time.Millisecond
)

type (
	checkTickMsg  struct{}
	backupTickMsg struct{}
	autoSaveMsg   struct {
		doc     int
		version uint64
	}
	checkedMsg []checked
	checked    struct {
		doc   int
		path  string
		known fileio.State // what the tab believed when the check began
		now   fileio.State
		file  *fileio.File // the new contents, if the tab can simply take them
		err   error
	}
	backedMsg struct {
		written map[int]uint64
		removed []int
		err     error
	}
	restoredMsg struct {
		id    int
		items []restored
	}
	restored struct {
		copy recovery.Copy
		text string
		file *fileio.File
		note string
		err  error
	}
)

// unsaved reports whether closing t would lose text.
func (t *tab) unsaved() bool { return t.ed.Dirty() || t.gone }

// believed is what the disk should hold for a save to go ahead.
func (t *tab) believed() fileio.State {
	if t.gone || !t.file.Exists {
		return fileio.State{}
	}
	return t.file.Disk
}

// Disk changes

// checkFiles compares the open files with the disk, one round at a time.
func (m *Model) checkFiles() tea.Cmd {
	if m.checking {
		return nil
	}
	type job struct {
		checked
		looked fileio.State
		take   bool
	}
	var jobs []job
	for _, t := range m.tabs {
		if t.file.Path != "" && t.file.Exists && !t.saving {
			jobs = append(jobs, job{checked{doc: t.doc, path: t.file.Path, known: t.file.Disk}, t.looked, !t.ed.Dirty()})
		}
	}
	if len(jobs) == 0 {
		return nil
	}
	m.checking = true
	return func() tea.Msg {
		var out checkedMsg
		for _, j := range jobs {
			last := j.looked
			if !last.Exists {
				last = j.known
			}
			j.now, j.err = fileio.Look(j.path, last)
			if j.err == nil && j.take && j.now.Exists && !j.now.Same(j.known) {
				if f, err := fileio.Load(j.path); err == nil && f.Exists {
					j.file, j.now = f, f.Disk
				}
			}
			out = append(out, j.checked)
		}
		return out
	}
}

func (m *Model) filesChecked(msg checkedMsg) tea.Cmd {
	m.checking = false
	var cmds []tea.Cmd
	for _, c := range msg {
		t := m.byDoc(c.doc)
		// A save or a reload since then knows better.
		if t == nil || c.err != nil || t.saving || t.file.Path != c.path || t.file.Disk != c.known {
			continue
		}
		cmds = append(cmds, m.diskIs(t, c.now, c.file))
		if d := m.diff; m.dialog == dialogDiff && d.back == dialogConflict && d.ready && !d.again && t == m.tab && !c.now.Same(d.disk) {
			cmds = append(cmds, m.compareAgain())
		}
	}
	return tea.Batch(cmds...)
}

// diskIs takes note of what the disk holds for t. file is the same in full, if
// it has been read.
func (m *Model) diskIs(t *tab, now fileio.State, file *fileio.File) tea.Cmd {
	t.looked = now
	name := shorten(m.tabName(t), 40)
	switch {
	case !now.Exists:
		if t.gone {
			return nil
		}
		t.gone, t.conflict = true, false
		return m.say(name+" was deleted or moved. Saving creates it again", true)
	case now.Same(t.file.Disk):
		t.gone, t.conflict = false, false
		return nil
	case file != nil && !t.ed.Dirty() && !(m.isSettings(t) && len(m.changes) > 0):
		cmd := m.takeFile(t, file)
		return tea.Batch(cmd, m.say(name+" was changed by another program and is up to date again", false))
	}
	news := !t.conflict || !now.Same(t.seen)
	t.gone, t.conflict, t.seen = false, true, now
	if !news {
		return nil
	}
	return m.say(name+" was changed by another program. "+saveKey+" asks what to do", true)
}

const saveKey = "Ctrl+S"

// takeFile replaces the text of t with what is on the disk, as one undo step.
func (m *Model) takeFile(t *tab, file *fileio.File) tea.Cmd {
	onlyRead := t.listed && t.ed.Version() == t.listedVer
	t.ed.SetText(file.Text)
	t.ed.MarkSaved(t.ed.Version())
	file.Text = ""
	file.Path = t.file.Path
	if onlyRead { // otherwise undo still holds text of the user
		t.listedVer = t.ed.Version()
	}
	t.file, t.looked = file, file.Disk
	t.gone, t.conflict, t.taken, t.restored = false, false, false, false
	if t == m.tab {
		m.pv.SetSourceLines(m.ed.LineCount())
	}
	cmd := t.count()
	if m.isSettings(t) {
		cmd = tea.Batch(cmd, m.reload())
	}
	return cmd
}

// askConflict lets the user choose between two versions of the current file.
func (m *Model) askConflict() tea.Cmd {
	m.dialog, m.asked = dialogConflict, m.seen
	m.question++
	return nil
}

func (m *Model) conflictKey(s string, held bool) tea.Cmd {
	if s == "esc" && held {
		return nil // it was for the page with the differences
	}
	if s == "esc" {
		m.giveUp()
		return nil
	}
	if held || !m.readable() {
		return nil
	}
	switch s {
	case "o", "O":
		if !m.asked.Same(m.seen) {
			m.asked = m.seen
			return m.say("The file has changed once more; V shows it", true)
		}
		m.dialog = dialogNone
		// Not a version that came after the question: nobody was asked about it.
		cmd := m.write(m.tab, m.file.Path, m.asked)
		if m.then != (after{}) {
			cmd = tea.Batch(cmd, m.wait())
		}
		return cmd
	case "r", "R":
		t, path := m.tab, m.file.Path
		m.loading = true
		m.loadID++
		id := m.loadID
		return tea.Batch(m.wait(), func() tea.Msg {
			f, err := fileio.Load(path)
			if err == nil && !f.Exists {
				err = errGone
			}
			return loadedMsg{file: f, err: err, id: id, path: path, into: t}
		})
	case "a", "A":
		return m.askName("")
	case "v", "V":
		return m.showDiff(0)
	}
	return nil
}

// reloaded ends the R of conflictKey.
func (m *Model) reloaded(msg loadedMsg) tea.Cmd {
	if msg.err != nil {
		m.giveUp()
		return m.say("Not reloaded: "+msg.err.Error(), true)
	}
	cmd := m.takeFile(msg.into, msg.file)
	if m.then != (after{}) {
		return tea.Batch(cmd, m.advance())
	}
	if m.mode == modePreview {
		return tea.Batch(cmd, m.say("Reloaded. Ctrl+Z in Edit brings your version back", false))
	}
	return tea.Batch(cmd, m.say("Reloaded. Ctrl+Z brings your version back", false))
}

// Auto-save

// mayAutoSave reports whether t can be saved without asking anything. Half a
// setting would not be valid, so that file is left to the user.
func (m *Model) mayAutoSave(t *tab) bool {
	return m.config.AutoSave && t.file.Path != "" && t.file.Exists && t.ed.Dirty() &&
		!t.gone && !t.conflict && !t.taken && !t.restored && !m.isSettings(t)
}

func (m *Model) autoSave(msg autoSaveMsg) tea.Cmd {
	t := m.byDoc(msg.doc)
	if t == nil || t.ed.Version() != msg.version || !m.mayAutoSave(t) {
		return nil
	}
	if t.saving || m.dialog != dialogNone {
		t.autoVer = 0 // try again later
		return nil
	}
	cmd := m.write(t, t.file.Path, t.believed())
	t.quiet = true
	return cmd
}

// Recovery copies

// Protect makes the program keep recovery copies in root, and offers the ones
// that are there already. Call it before the program runs, and Finish after.
func (m *Model) Protect(root string) {
	m.rec = recovery.New(root)
	m.found = recovery.Find(root)
	if len(m.found.Copies) > 0 {
		m.dialog = dialogRecover
	}
}

// Finish keeps a copy of every text that is still unsaved, unless the user
// chose to discard it. It returns how many it kept.
func (m *Model) Finish() (kept int) {
	m.typeKept()
	rec := m.rec.Take() // a backup may still be running
	defer m.keepSession()
	failed := false
	var needed []int
	for _, t := range m.tabs {
		c, text := m.copyOf(t)
		if !t.unsaved() || m.quitting && t.dropped || text == "" && c.Path == "" {
			continue
		}
		needed = append(needed, t.doc) // if writing fails, an older copy is better than none
		if rec.Write(t.doc, c, text) == nil {
			kept++
		} else {
			failed = true
		}
	}
	rec.Only(needed...) // also those of closed tabs go
	if !failed {
		m.found.Delete(m.restoring...)
	}
	rec.Close()
	m.found.Release()
	return kept
}

func (m *Model) copyOf(t *tab) (recovery.Copy, string) {
	return recovery.Copy{Path: t.file.Path, Format: t.file.Format, Disk: t.believed(), Time: m.now()}, t.ed.Text()
}

// protect runs after every message. It starts whatever has become due.
func (m *Model) protect() tea.Cmd {
	if m.quitting {
		return nil
	}
	var cmds []tea.Cmd
	due := false
	for _, t := range m.tabs {
		v := t.ed.Version()
		if t.autoVer != v && m.mayAutoSave(t) {
			t.autoVer = v
			cmds = append(cmds, m.later(autoSaveAfter, autoSaveMsg{t.doc, v}))
		}
		if t.changedVer != v {
			t.changedVer, t.changedAt = v, m.now()
		}
		if !t.unsaved() || m.copies[t.doc] == v {
			t.dueAt = time.Time{}
			continue
		}
		due = true
		if t.dueAt.IsZero() {
			t.dueAt = m.now()
		}
	}
	if m.rec.Enabled() {
		if due && !m.backupDue {
			m.backupDue = true
			cmds = append(cmds, m.later(backupTick, backupTickMsg{}))
		}
		for doc := range m.copies {
			if t := m.byDoc(doc); t == nil || !t.unsaved() {
				cmds = append(cmds, m.backup(nil)) // an outdated copy must not be offered
				break
			}
		}
	}
	return tea.Batch(cmds...)
}

// ripe returns which tabs should get their copy now.
func (m *Model) ripe() func(*tab) bool {
	now := m.now()
	return func(t *tab) bool {
		if t.ed.Size() > largeText || m.backupBad {
			return now.Sub(t.dueAt) >= backupLarge
		}
		return now.Sub(t.changedAt) >= backupPause || now.Sub(t.dueAt) >= backupMost
	}
}

// backup deletes copies that are no longer needed and writes new ones for the
// tabs that write chooses, or for none if it is nil. Only one runs at a time,
// so they cannot overtake each other.
func (m *Model) backup(write func(*tab) bool) tea.Cmd {
	if m.backing {
		return nil
	}
	type job struct {
		doc     int
		version uint64
		copy    recovery.Copy
		text    string
	}
	var jobs []job
	msg := backedMsg{written: map[int]uint64{}}
	for doc := range m.copies {
		if t := m.byDoc(doc); t == nil || !t.unsaved() {
			msg.removed = append(msg.removed, doc)
		}
	}
	for _, t := range m.tabs {
		if v := t.ed.Version(); write != nil && t.unsaved() && m.copies[t.doc] != v && write(t) {
			t.dueAt = time.Time{}
			c, text := m.copyOf(t)
			jobs = append(jobs, job{t.doc, v, c, text})
		}
	}
	if len(jobs) == 0 && len(msg.removed) == 0 {
		return nil
	}
	m.backing = true
	rec := m.rec
	return func() tea.Msg {
		for _, doc := range msg.removed {
			msg.err = errors.Join(msg.err, rec.Remove(doc))
		}
		for _, j := range jobs {
			if err := rec.Write(j.doc, j.copy, j.text); err != nil {
				msg.err = errors.Join(msg.err, err)
			} else {
				msg.written[j.doc] = j.version
			}
		}
		return msg
	}
}

func (m *Model) backed(msg backedMsg) tea.Cmd {
	m.backing = false
	for _, doc := range msg.removed {
		delete(m.copies, doc)
	}
	for doc, v := range msg.written {
		m.copies[doc] = v
	}
	if msg.err != nil {
		if m.backupBad {
			return nil
		}
		m.backupBad = true // say it once, not every 30 seconds
		return m.say("Recovery copies cannot be written: "+msg.err.Error(), true)
	}
	m.backupBad = false
	// The restored texts have copies of their own now.
	safe := true
	for _, t := range m.tabs {
		safe = safe && (!t.unsaved() || m.copies[t.doc] != 0)
	}
	if safe && len(m.restoring) > 0 {
		found, old := m.found, m.restoring
		m.restoring = nil
		return func() tea.Msg { found.Delete(old...); return nil }
	}
	return nil
}

func (m *Model) recoverKey(s string, held bool) tea.Cmd {
	if s == "esc" && held {
		return nil // it was for the page with the differences
	}
	if s == "esc" {
		m.dialog = dialogNone
		return nil
	}
	if held || !m.readable() {
		return nil
	}
	copies := m.found.Copies
	switch s {
	case "d", "D":
		m.dialog = dialogNone
		found := m.found
		return func() tea.Msg { found.Delete(copies...); return nil }
	case "v", "V":
		return m.showDiff(0)
	case "r", "R", "enter":
		m.loading = true
		m.loadID++
		id := m.loadID
		return tea.Batch(m.wait(), func() tea.Msg {
			msg := restoredMsg{id: id}
			for _, c := range copies {
				msg.items = append(msg.items, readCopy(c))
			}
			return msg
		})
	}
	return nil
}

func readCopy(c recovery.Copy) restored {
	r := restored{copy: c, file: &fileio.File{Format: c.Format}}
	if r.text, r.err = c.Text(); r.err != nil || c.Path == "" {
		return r
	}
	f, err := fileio.Load(c.Path)
	if err != nil {
		r.note = filepath.Base(c.Path) + " cannot be opened, so its text is in a new tab"
		return r
	}
	if !f.Exists {
		f.Format = c.Format
	}
	r.file = f
	return r
}

func (m *Model) restore(msg restoredMsg) tea.Cmd {
	if msg.id != m.loadID || !m.loading {
		return nil
	}
	m.loading, m.dialog = false, dialogNone
	var cmds []tea.Cmd
	var first *tab
	back, note := 0, ""
	for _, r := range msg.items {
		if r.err != nil {
			note = "One text could not be read: " + r.err.Error()
			continue // its copy stays
		}
		var t *tab
		for _, o := range m.tabs {
			if r.file.Path != "" && o.file.Path != "" && platform.SamePath(o.file.Path, r.file.Path) {
				t = o
			}
		}
		if t != nil && t.unsaved() {
			// Two copies of one file: the newer one is in already.
			t = nil
			r.file = &fileio.File{Format: r.copy.Format}
			note = "An older version of " + filepath.Base(r.copy.Path) + " is in a new tab"
		}
		if t == nil {
			t = m.add(r.file)
		}
		t.ed.SetText(r.text) // undo leads back to what is on the disk
		t.restored = t.ed.Dirty()
		if t.restored && t.mode == modePreview { // it is work in progress
			if t == m.tab {
				m.toggle(modeEdit)
			} else {
				t.mode = modeEdit
			}
		}
		if t.ed.Dirty() && t.file.Exists && !t.file.Disk.Same(r.copy.Disk) {
			// The file has changed since, so saving must ask.
			t.conflict, t.seen, t.looked = true, t.file.Disk, t.file.Disk
			t.file.Disk = r.copy.Disk
		}
		if r.note != "" {
			note = r.note
		}
		if first == nil && t.ed.Dirty() {
			first = t
		}
		if t.ed.Dirty() {
			back++
		}
		cmds = append(cmds, t.count())
		m.restoring = append(m.restoring, r.copy)
	}
	if first != nil {
		old := m.tab
		m.choose(first)
		if old != first && old.blank() {
			m.remove(old)
		}
	}
	switch {
	case note != "":
		cmds = append(cmds, m.say(note, true))
	case back == 0:
		cmds = append(cmds, m.say("Nothing to restore: the files already hold these texts", false))
	default:
		cmds = append(cmds, m.say("Restored "+plural(back, "text", "texts")+". Save to keep it", false))
	}
	return tea.Batch(append(cmds, m.backup(func(*tab) bool { return true }))...)
}

// recoverLines lists what was found. Few enough to fit most windows.
func (m *Model) recoverLines() []string {
	const most = 5
	var lines []string
	for i, c := range m.found.Copies {
		if i == most {
			lines = append(lines, fmt.Sprintf("and %d more", len(m.found.Copies)-most))
			break
		}
		name := "Untitled"
		if c.Path != "" {
			name = filepath.Base(c.Path)
		}
		lines = append(lines, oneLine(shorten(name, 30))+m.theme.Muted.Render("  "+c.Time.Local().Format("2 Jan 15:04")))
	}
	return lines
}
