package app

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/editor"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
)

// This file reopens the tabs of the last time, when the user asks for them.

// reopenFor is how long to wait for the old files. One on a network
// drive that is gone could take much longer.
var reopenFor = 2 * time.Second

// maxFailed is how many times a file that cannot be opened is remembered. Its
// drive may only be unplugged.
const maxFailed = 5

var loadFile = fileio.Load

// lastMsg is what was read of the tabs of the last time.
type lastMsg struct {
	id     int
	files  []*fileio.File
	same   map[*fileio.File]*tab // had the file open already
	spots  []config.Spot         // where the reader was in each of them
	missed []config.Spot         // could not be opened
	news   int                   // of those, for the first time
	active int
}

// openLast opens the tabs that were open when the program last ended.
func (m *Model) openLast() tea.Cmd {
	old := m.home.last
	if len(old.Tabs) == 0 || m.home.used {
		return nil
	}
	m.loading = true
	m.loadID++
	id := m.loadID
	open := map[*tab]string{}
	for _, t := range m.tabs {
		if t.file.Path != "" {
			open[t] = t.file.Path
		}
	}
	return tea.Batch(m.wait(), func() tea.Msg {
		msg := readLast(old)
		msg.id = id
		// The same file can have two paths, through a link for example.
		msg.same = map[*fileio.File]*tab{}
		for _, f := range msg.files {
			for t, path := range open {
				if platform.SamePath(path, f.Path) || platform.SameFile(path, f.Path) {
					msg.same[f] = t // opened from the list in the meantime
				}
			}
		}
		return msg
	})
}

func readLast(old config.Session) lastMsg {
	old.Tabs = slices.Clone(old.Tabs)
	type result struct {
		file *fileio.File
		err  error
	}
	results := make([]chan result, len(old.Tabs))
	load := loadFile // a slow one may outlast this function
	for i, t := range old.Tabs {
		results[i] = make(chan result, 1)
		go func() {
			f, err := load(t.Path)
			results[i] <- result{f, err}
		}()
	}
	late := time.After(reopenFor)
	var files []*fileio.File
	var spots, missed []config.Spot
	active, news := 0, 0
	for i, t := range old.Tabs {
		var r result
		select {
		case r = <-results[i]:
		case <-late:
			late = closed // nor wait for the others
			select {
			case r = <-results[i]:
			default:
				r.err = errGone
			}
		}
		if r.err != nil {
			if t.Failed == 0 {
				news++ // say it once, not every time
			}
			if t.Failed++; t.Failed <= maxFailed {
				missed = append(missed, t)
			}
			continue
		}
		if !r.file.Exists {
			continue
		}
		if i <= old.Active {
			active = len(files)
		}
		files, spots = append(files, r.file), append(spots, t)
	}
	return lastMsg{files: files, spots: spots, missed: missed, news: news, active: active}
}

func (m *Model) lastReady(msg lastMsg) tea.Cmd {
	if msg.id != m.loadID || !m.loading {
		return nil
	}
	m.loading, m.dialog = false, dialogNone
	m.home.used, m.missed = true, msg.missed
	var cmds []tea.Cmd
	old := m.tab
	var show *tab
	for i, f := range msg.files {
		t := msg.same[f]
		if !slices.Contains(m.tabs, t) {
			t = nil
		}
		if t == nil {
			t = m.add(f)
			s := msg.spots[i]
			t.ed.Place(editor.Position{Line: s.Line, Col: s.Col}, s.Top)
			if s.Preview {
				t.mode, t.pendingLine, t.moved = modePreview, s.Top, true
			} else {
				t.mode = modeEdit // as it was left
			}
			cmds = append(cmds, t.count())
		}
		t.listed = false
		if i == msg.active {
			show = t
		}
	}
	if show != nil {
		m.choose(show)
		if old.blank() {
			m.remove(old)
		}
	}
	switch {
	case msg.news > 0:
		cmds = append(cmds, m.say(plural(msg.news, "file", "files")+" from the last time could not be opened", true))
	case show == nil:
		cmds = append(cmds, m.say("None of these files is there any more", true))
	}
	return tea.Batch(cmds...)
}

var closed = func() <-chan time.Time {
	c := make(chan time.Time)
	close(c)
	return c
}()

// Piped returns the program showing text that came from another program.
func Piped(store *config.Store, file *fileio.File) *Model {
	m := New(store, file)
	m.piped = true
	m.toggle(modePreview)
	return m
}

// keepSession writes down what openLast needs. A window that only shows piped
// text leaves the tabs of the last one alone.
func (m *Model) keepSession() {
	if !m.config.RestoreTabs {
		if len(m.store.Session().Tabs) > 0 { // nor leave a list of files behind
			m.store.SaveSession(config.Session{})
		}
		return
	}
	var s config.Session
	for _, t := range m.tabs {
		if t.file.Path == "" || !t.file.Exists || t.gone {
			continue
		}
		if t == m.tab {
			s.Active = len(s.Tabs)
		}
		at := t.ed.Position()
		spot := config.Spot{Path: t.file.Path, Line: at.Line, Col: at.Col, Top: t.ed.TopLine()}
		if t.mode == modePreview {
			spot.Preview, spot.Top = true, t.pendingLine
			if t.pendingLine < 0 {
				spot.Top = t.pv.TopLine()
			}
		}
		s.Tabs = append(s.Tabs, spot)
	}
	if (m.piped || m.home != nil && !m.home.used) && len(s.Tabs) == 0 {
		return
	}
	for _, t := range m.missed {
		if !slices.ContainsFunc(s.Tabs, func(o config.Spot) bool { return platform.SamePath(o.Path, t.Path) }) {
			s.Tabs = append(s.Tabs, t)
		}
	}
	m.store.SaveSession(s) // losing this is not worth a message
}
