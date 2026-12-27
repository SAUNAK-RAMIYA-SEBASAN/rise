package app

import (
	"slices"
	"time"

	"rise/internal/config"
	"rise/internal/editor"
	"rise/internal/fileio"
	"rise/internal/platform"
)

// This file reopens the tabs of the last time.

// reopenFor is how long the start may wait for the old files. One on a network
// drive that is gone could take much longer.
var reopenFor = 2 * time.Second

// maxFailed is how many starts a file that cannot be opened is remembered. Its
// drive may only be unplugged.
const maxFailed = 5

var loadFile = fileio.Load

// Resume returns the program with the tabs that were open when it last ended.
func Resume(store *config.Store) *Model {
	c, _ := store.Load() // the defaults if it is damaged, as New does
	old := store.Session()
	if !c.RestoreTabs || len(old.Tabs) == 0 {
		return New(store)
	}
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
				news++ // say it once, not at every start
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
	m := New(store, files...)
	m.missed = missed
	for i, s := range spots {
		t := m.tabs[i]
		t.ed.Place(editor.Position{Line: s.Line, Col: s.Col}, s.Top)
		if s.Preview {
			t.mode, t.pendingLine = modePreview, s.Top
		}
	}
	if len(files) > 0 {
		m.choose(m.tabs[active])
	}
	if news > 0 && m.notice.text == "" {
		m.notice = noticeMsg{plural(news, "file", "files") + " from the last time could not be opened", true}
	}
	return m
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

// keepSession writes down what Resume needs. A window that only shows piped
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
	if m.piped && len(s.Tabs) == 0 {
		return
	}
	for _, t := range m.missed {
		if !slices.ContainsFunc(s.Tabs, func(o config.Spot) bool { return platform.SamePath(o.Path, t.Path) }) {
			s.Tabs = append(s.Tabs, t)
		}
	}
	m.store.SaveSession(s) // losing this is not worth a message
}
