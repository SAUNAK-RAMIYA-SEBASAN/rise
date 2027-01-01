package app

import (
	"os"
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// tick turns a check box on or off that was clicked in Preview. Its offset is
// one of the text as it was rendered. Other boxes ticked since do not move it.
func (m *Model) tick(offset int) tea.Cmd {
	if v := m.ed.Version(); m.mode != modePreview || v != m.shownVer && v != m.tickedVer {
		return m.say("The preview is being updated; try again", false)
	}
	if !m.ed.ToggleTask(offset) {
		return m.say("This check box cannot be changed here", true)
	}
	m.tickedVer = m.ed.Version()
	return nil
}

// copyCode copies a code block from Preview. Characters that nobody can see are
// left out: in a shell they could do something else than what the block shows.
func (m *Model) copyCode(text string) tea.Cmd {
	if m.clipBusy {
		return nil
	}
	m.clip = visible(strings.ReplaceAll(term.Clean(text), "\r\n", "\n"))
	return tea.Batch(m.say("Copied the code", false), m.toClipboard())
}

func (m *Model) alignTable() tea.Cmd {
	if m.mode != modeEdit {
		return m.say("Tables can be aligned in Edit; Ctrl+E switches", false)
	}
	v := m.ed.Version()
	switch {
	case !m.ed.AlignTable():
		return m.say("Put the cursor in a table first", true)
	case m.ed.Version() == v:
		return m.say("This table is aligned already", false)
	}
	return nil
}

// openMedia starts the user's player for a video or sound next to the file.
func (m *Model) openMedia(target string) tea.Cmd {
	dir := filepath.Dir(m.file.Path)
	return func() tea.Msg {
		if err := openMedia(dir, target); err != nil {
			return noticeMsg{"Not opened: " + err.Error(), true}
		}
		return noticeMsg{"Opened in your player", false}
	}
}

var openMedia = platform.OpenMedia // tests replace it

// Dropped files. A terminal writes the path of a dropped file as if it were
// pasted, so nothing tells the two apart. In Preview, where pasting does
// nothing, the file opens. In Edit the text goes in as usual, and a message
// says how to open the file instead.

const dropHint = "Ctrl+O opens this file instead"

type dropMsg struct {
	doc     int
	mode    mode
	version uint64
	inputs  int
	home    bool
	paths   []string
}

// pasted looks whether a pasted text names files.
func (m *Model) pasted(text string) tea.Cmd {
	paths := platform.DroppedFiles(text)
	if len(paths) == 0 {
		return nil
	}
	msg := dropMsg{doc: m.doc, mode: m.mode, version: m.ed.Version(), inputs: m.inputs, home: m.atHome}
	return func() tea.Msg {
		for _, p := range paths {
			if platform.ThroughLink(p) {
				continue
			}
			if info, err := os.Lstat(p); err == nil && info.Mode().IsRegular() { // a link may lead to a server
				msg.paths = append(msg.paths, p)
			}
		}
		if len(msg.paths) == 0 {
			return nil
		}
		return msg
	}
}

func (m *Model) dropReady(msg dropMsg) tea.Cmd {
	if m.dialog != dialogNone || msg.doc != m.doc || msg.mode != m.mode || msg.version != m.ed.Version() || msg.inputs != m.inputs || msg.home != m.atHome {
		return nil // the user has moved on
	}
	if m.atHome || m.mode == modePreview { // nothing went into a text
		return m.loadAll(msg.paths)
	}
	m.drop = msg
	return m.say(dropHint, false)
}

// takeDrop opens the dropped files if the hint is still on the screen.
func (m *Model) takeDrop() (tea.Cmd, bool) {
	d := m.drop
	m.drop = dropMsg{}
	if len(d.paths) == 0 || m.notice.text != dropHint || m.footer() <= m.find.rows() || m.width < len(dropHint)+4 || d.doc != m.doc || d.version != m.ed.Version() || m.mode != modeEdit || m.atHome {
		return nil, false
	}
	m.ed.Undo() // the path that went into the text
	return m.loadAll(d.paths), true
}

// loadAll opens one file after the other.
func (m *Model) loadAll(paths []string) tea.Cmd {
	var cmds []tea.Cmd
	for len(paths) > 0 {
		path := paths[0]
		paths = paths[1:]
		cmds = append(cmds, m.load(path, true))
		if m.loading {
			m.queue = paths
			break
		}
	}
	return tea.Batch(cmds...)
}
