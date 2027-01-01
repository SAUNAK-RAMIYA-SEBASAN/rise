package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/editor"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/preview"
)

// real starts rise with files as main does, without the Edit of newModel.
func real(t *testing.T, store *config.Store, paths ...string) *Model {
	t.Helper()
	var files []*fileio.File
	for _, p := range paths {
		f, err := fileio.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	m := New(store, files...)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	clock := time.Now()
	m.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m
}

func long() string {
	var b strings.Builder
	for i := range 300 {
		b.WriteString("word number " + string(rune('a'+i%26)) + "\n\n")
	}
	return b.String()
}

// Read, scroll, Ctrl+E, type: where does the text go?
func TestViewTypeWhereRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.md")
	write(t, p, long())
	m := real(t, &config.Store{}, p)
	if m.mode != modePreview {
		t.Fatal("setup")
	}
	for range 10 {
		run(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	at := m.pv.TopLine()
	press(t, m, "ctrl+e")
	t.Logf("read at line %d, Edit shows %d, cursor at %v", at, m.ed.TopLine(), m.ed.Position())
	press(t, m, "X")
	if line := strings.Count(m.ed.Text()[:strings.Index(m.ed.Text(), "X")], "\n"); line < at || line > at+24 {
		t.Errorf("the letter went into line %d, and the view jumped to %d", line, m.ed.TopLine())
	}
}

func TestViewFindWhereRead(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.md")
	write(t, p, long())
	m := real(t, &config.Store{}, p)
	for range 10 {
		run(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	}
	at := m.pv.TopLine()
	press(t, m, "ctrl+f", "w", "o", "r", "d")
	if m.ed.Position().Line < at {
		t.Errorf("read at line %d, found at line %d", at, m.ed.Position().Line)
	}
}

// The list says that Esc goes back.
func TestViewEmptyFromList(t *testing.T) {
	m, dir := homeModel(t, nil, "a.md")
	write(t, filepath.Join(dir, "a.md"), "")
	press(t, m, "enter")
	t.Logf("mode %v, listed %v", m.mode, m.listed)
	press(t, m, "esc")
	if !m.atHome {
		t.Errorf("Esc does not go back from an empty file:\n%s", screen(m))
	}
}

// R in the question, asked from Preview.
func TestViewReloadInPreview(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.md")
	write(t, p, "- [ ] box\n")
	m := real(t, &config.Store{}, p)
	run(t, m, preview.TickMsg{Offset: 2, From: m.pv})
	mine := m.ed.Text()
	outside(t, p, "theirs")
	check(t, m)
	press(t, m, "ctrl+s", "r")
	notice := m.notice.text
	press(t, m, "ctrl+e", "ctrl+z")
	if m.ed.Text() != mine || !strings.Contains(notice, "in Edit") {
		t.Errorf("in Preview the message is %q, and Ctrl+Z gives %q instead of %q", notice, m.ed.Text(), mine)
	}
}

// A page that has nothing to show.
func TestViewBlankPage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.md")
	for src, blank := range map[string]bool{"[a]: https://x.y\n": true, "[^1]: note\n": true, "text\n": false} {
		write(t, p, src)
		m := real(t, &config.Store{}, p)
		if got := strings.Contains(screen(m), "Nothing to show here"); got != blank {
			t.Errorf("%q: says that there is nothing to show: %v", src, got)
		}
	}
}

// The caret follows the reader also through other tabs and a new start, but
// stays if nobody has scrolled.
func TestViewCaretFollows(t *testing.T) {
	dir := t.TempDir()
	store := &config.Store{Dir: filepath.Join(dir, "conf")}
	a, b := filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md")
	write(t, a, long())
	write(t, b, long())
	m := real(t, store, a, b)
	m.pv.ScrollToLine(200)
	press(t, m, "alt+2", "alt+1", "ctrl+e")
	if l := m.ed.Position().Line; l < 195 || l > 224 {
		t.Errorf("after another tab the caret is in line %d", l)
	}
	press(t, m, "ctrl+e")
	m.pv.ScrollToLine(100)
	m.Finish()
	m = Home(store, dir)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	press(t, m, "t", "ctrl+e")
	if l := m.ed.Position().Line; l < 95 || l > 124 {
		t.Errorf("after a new start the caret is in line %d", l)
	}
	m.ed.Place(editor.Position{Line: 6, Col: 2}, 150) // scrolled away with the wheel
	press(t, m, "ctrl+e", "ctrl+e")
	if at := m.ed.Position(); at != (editor.Position{Line: 6, Col: 2}) {
		t.Errorf("the caret moved to %v, though nobody scrolled in Preview", at)
	}
}

// Files only looked at, then T.
func TestViewSessionKeepsPreview(t *testing.T) {
	dir := t.TempDir()
	store := &config.Store{Dir: filepath.Join(dir, "conf")}
	a, b := filepath.Join(dir, "a.md"), filepath.Join(dir, "b.md")
	write(t, a, long())
	write(t, b, long())
	m := real(t, store, a, b)
	run(t, m, tea.KeyPressMsg{Code: tea.KeyPgDown})
	at := m.pv.TopLine()
	m.Finish()
	m = Home(store, dir)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	press(t, m, "t")
	if len(m.tabs) != 2 || m.mode != modePreview || m.pv.TopLine() != at || m.tabs[1].mode != modePreview {
		t.Errorf("%d tabs, mode %v, line %d instead of %d", len(m.tabs), m.mode, m.pv.TopLine(), at)
	}
}

// A crash with a Markdown file that was open in Preview again.
func TestViewRecovery(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "recovery")
	p := filepath.Join(dir, "a.md")
	write(t, p, "base\n")
	for _, same := range []bool{false, true} { // started with the same file, or without
		m := real(t, &config.Store{}, p)
		m.Protect(root)
		press(t, m, "ctrl+e", "1")
		backupNow(t, m)
		crash(m)
		m = real(t, &config.Store{}, p)
		if !same {
			m = New(&config.Store{})
			m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
			run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
		}
		m.Protect(root)
		screen(m)
		press(t, m, "r")
		if m.mode != modeEdit || m.ed.Text() != "1base\n" || !m.ed.Dirty() {
			t.Errorf("same %v: mode %v, %q", same, m.mode, m.ed.Text())
		}
		press(t, m, "ctrl+s")
		if disk(t, p) != "1base\n" {
			t.Errorf("same %v: saving gives %q", same, disk(t, p))
		}
		write(t, p, "base\n")
		m.Finish()
	}
}

// Keys pressed by somebody who expects Edit must not change the file.
func TestViewTypingInPreview(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.md")
	text := "- [ ] box\n\n[x](b.md)\n\n```\ncode\n```\n"
	write(t, p, text)
	os.WriteFile(filepath.Join(filepath.Dir(p), "b.md"), []byte("b"), 0o644)
	m := real(t, &config.Store{}, p)
	for _, r := range "Hello world, this is typed at once" {
		press(t, m, string(r))
	}
	run(t, m, tea.PasteMsg{Content: "pasted"})
	run(t, m, tea.KeyPressMsg{Code: tea.KeyBackspace})
	if m.ed.Text() != text || len(m.tabs) != 1 {
		t.Errorf("%q, %d tabs", m.ed.Text(), len(m.tabs))
	}
}

// "[I" typed fast by hand after Esc, and then a pause.
func TestViewFastBracket(t *testing.T) {
	for _, gap := range []time.Duration{40 * ms, 60 * ms} {
		m := newModel()
		s := newSim(t, m)
		s.send(tea.KeyPressMsg{Code: tea.KeyEscape})
		s.pass(500 * ms)
		s.key('[')
		s.pass(gap)
		s.key('I')
		s.pass(150 * ms)
		s.key('t')
		s.pass(2 * time.Second)
		if got := m.ed.Text(); got != "[It" {
			t.Errorf("%v between [ and I: got %q", gap, got)
		}
	}
}
