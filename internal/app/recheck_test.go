package app

// These tests come from the second review of wave 2.

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/preview"
)

// A setting changed in the palette while the settings file is open in a tab.
func TestRecheckSettingsTabIsStale(t *testing.T) {
	store := &config.Store{Dir: t.TempDir()}
	m := New(store)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	run(t, m, m.openConfig())
	if !m.file.Exists {
		t.Fatal("setup")
	}
	run(t, m, m.change(func(c *config.Config) { c.LineNumbers = false }))
	text := strings.Replace(m.ed.Text(), "100", "60", 1) // the user edits the width
	press(t, m, "ctrl+a")
	run(t, m, tea.PasteMsg{Content: text})
	press(t, m, "ctrl+s")
	if got, _ := store.Load(); got.TextWidth != 60 || got.LineNumbers {
		t.Errorf("saving the settings file undid the change from the palette: %+v", got)
	}
}

func TestRecheckQuitDropsSettings(t *testing.T) {
	store := &config.Store{Dir: t.TempDir()}
	m := New(store)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	first := m.change(func(c *config.Config) { c.LineNumbers = false })
	m.change(func(c *config.Config) { c.Colors = false })
	quit := press(t, m, "ctrl+q")
	run(t, m, first) // even if the first write still ends, the next never starts
	if got, _ := store.Load(); quit && got.Colors {
		t.Errorf("quit with %d setting changes not written: %+v", len(m.changes), got)
	}
}

// a and c have saves that hang, b has changes. The user gives up on a and c,
// then a fails and is saved anew: that new save was never given up.
func TestRecheckGivenOutlivesItsSave(t *testing.T) {
	m, _ := files(t, "a.md", "b.md", "c.md")
	press(t, m, "1")
	m.save()
	press(t, m, "alt+3", "3")
	saveC := m.save()
	press(t, m, "alt+2", "2", "ctrl+q")
	press(t, m, "esc", "alt+2")
	// Reach the wait: b is saved at once, then a and c are waited for.
	press(t, m, "ctrl+s", "ctrl+q")
	if m.dialog != dialogWait {
		t.Fatalf("setup: dialog %d", m.dialog)
	}
	m.tabs[1].ed.Insert("x") // stands for b still having changes
	run(t, m, slowMsg(m.waitID))
	press(t, m, "ctrl+q")
	if m.dialog != dialogUnsaved || m.tab != m.tabs[1] {
		t.Fatalf("setup: dialog %d", m.dialog)
	}
	a := m.tabs[0]
	run(t, m, savedMsg{doc: a.doc, path: a.file.Path, version: a.savingV, err: errors.New("disk full")})
	press(t, m, "d")
	if m.dialog != dialogUnsaved || m.tab != a {
		t.Fatalf("setup: no question about a: dialog %d", m.dialog)
	}
	m.Update(char("s")) // the new save of a runs
	if m.dialog != dialogWait || !a.saving {
		t.Fatalf("setup: dialog %d", m.dialog)
	}
	quit := run(t, m, saveC())
	if quit && a.ed.Dirty() {
		t.Error("quits during the new save of a, which nobody gave up")
	}
}

func TestRecheckNoticeInReadingViewKeepsPlace(t *testing.T) {
	for _, top := range []int{0, 40, 99999} {
		m, dir := files(t, "a.md")
		long := filepath.Join(dir, "long.md")
		os.WriteFile(long, []byte(strings.Repeat("para\n\n", 100)), 0o644)
		run(t, m, m.load(long, true))
		m.ed.ScrollToLine(top)
		press(t, m, "ctrl+e", "r")
		pv, ed, id := m.pv.TopLine(), m.ed.TopLine(), m.renderID
		run(t, m, noticeMsg{"x", false})
		if !strings.Contains(screen(m), "[ Edit") {
			t.Fatal("setup")
		}
		run(t, m, clearNoticeMsg(m.noticeID))
		if m.renderID != id {
			t.Error("a notice renders the document again")
		}
		if got := m.pv.TopLine(); got != pv {
			t.Errorf("top %d: preview moved from line %d to %d", top, pv, got)
		}
		press(t, m, "r", "ctrl+e")
		if got := m.ed.TopLine(); got < ed-2 || got > ed+2 {
			t.Errorf("top %d: editor moved from line %d to %d", top, ed, got)
		}
	}
}

func TestRecheckSaveAsRows(t *testing.T) {
	for h := 1; h < 12; h++ {
		m := newModel(&fileio.File{})
		run(t, m, tea.WindowSizeMsg{Width: 40, Height: h})
		press(t, m, "h", "ctrl+s")
		for _, text := range []string{"", "name"} {
			m.input.SetValue(text)
			v := m.View()
			row := strings.Split(screen(m), "\n")[v.Cursor.Y]
			if strings.Contains(row, "Save as") || strings.Contains(row, "Enter saves") || !strings.Contains(row, text) {
				t.Errorf("height %d, text %q: the cursor is on %q", h, text, row)
			}
		}
	}
}

func TestRecheckHiddenKeys(t *testing.T) {
	// The forced quit may lose text, so it must be readable like D is.
	for _, size := range [][2]int{{80, 1}, {80, 2}, {30, 24}, {12, 24}} {
		m, _ := files(t, "a.md")
		press(t, m, "1")
		m.save()
		m.Update(ctrl('q'))
		run(t, m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		run(t, m, slowMsg(m.waitID))
		s := screen(m)
		if press(t, m, "ctrl+q") && !strings.Contains(s, "may lose this save") {
			t.Errorf("%dx%d: the forced quit works, but its warning is not on the screen", size[0], size[1])
		}
	}

	m, _ := files(t, "a.md")
	press(t, m, "ctrl+r", "t", "e", "x", "t")
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 3})
	before := m.ed.Text()
	s := screen(m)
	press(t, m, "alt+a")
	if m.ed.Text() != before && !strings.Contains(s, "Replace") {
		t.Errorf("height 3: Alt+A replaced all while the Replace row was not drawn: %q", m.ed.Text())
	}
}

// Enter on a link, then back to Edit and typing, before the link is checked.
func TestRecheckLinkAfterLeavingPreview(t *testing.T) {
	m, dir := files(t, "a.md")
	os.WriteFile(filepath.Join(dir, "c.md"), []byte("c"), 0o644)
	press(t, m, "ctrl+e")
	link := m.openLink("c.md")
	press(t, m, "ctrl+e", "h")
	_, cmd := m.Update(link())
	m.Update(char("e"))
	m.Update(char("y"))
	run(t, m, cmd)
	if !strings.HasPrefix(m.tabs[0].ed.Text(), "hey") {
		t.Errorf("letters typed in Edit are lost, and another tab is in front: %q, %q", m.tabs[0].ed.Text(), filepath.Base(m.file.Path))
	}
}

// Enter runs "Quit" from the palette; the same press repeats.
func TestRecheckHeldEnterSaves(t *testing.T) {
	m, dir := files(t, "a.md")
	press(t, m, "1", "ctrl+p", "q", "u", "i", "t")
	k := tea.KeyPressMsg{Code: tea.KeyEnter}
	run(t, m, k)
	if m.dialog != dialogUnsaved {
		t.Fatal("setup")
	}
	k.IsRepeat = true
	run(t, m, k)
	if got := diskOrNone(filepath.Join(dir, "a.md")); strings.HasPrefix(got, "1") {
		t.Error("holding Enter answers the question and overwrites the file")
	}
}

// Expected to pass: with real timers, load is a batch inside openConfig.
func TestRecheckLooksFine(t *testing.T) {
	store := &config.Store{Dir: t.TempDir()}
	m := New(store)
	m.later = func(_ time.Duration, msg tea.Msg) tea.Cmd { // the slow offer comes at once
		if _, ok := msg.(slowMsg); ok {
			return func() tea.Msg { return msg }
		}
		return nil
	}
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	run(t, m, m.openConfig())
	if m.dialog != dialogNone || m.file.Path != store.Path() {
		t.Error("settings file not opened")
	}

	// An old slow message must not count for a new wait.
	m, _ = files(t, "a.md")
	press(t, m, "1")
	m.save()
	m.Update(ctrl('q'))
	old := m.waitID
	press(t, m, "esc")
	m.Update(ctrl('q'))
	run(t, m, slowMsg(old))
	if m.slow || press(t, m, "ctrl+q") {
		t.Error("an old timer offers the forced quit")
	}
	run(t, m, slowMsg(m.waitID))
	press(t, m, "esc")
	if m.tab.given || m.tab.dropped || m.then != (after{}) {
		t.Error("marks outlive the cancelled quit")
	}

	// Save as onto the file's own name writes it.
	m, dir := files(t, "a.md")
	press(t, m, "1")
	run(t, m, m.askName(""))
	press(t, m, "enter")
	if m.ed.Dirty() || diskOrNone(filepath.Join(dir, "a.md")) != "1text of a.md\n" {
		t.Error("own name refused")
	}

	// A link found while a question is open changes nothing.
	press(t, m, "2", "ctrl+w")
	run(t, m, linkMsg{doc: m.doc, path: filepath.Join(dir, "a.md")})
	run(t, m, preview.OpenLinkMsg{URL: "a.md"})
	if m.dialog != dialogUnsaved || m.then.close != m.tab {
		t.Error("the question was replaced")
	}
}
