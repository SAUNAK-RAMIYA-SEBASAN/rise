package app

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
)

// What the review of the small update found.

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// fast makes the clock go on by only a little for each key.
func fast(m *Model, d time.Duration) {
	clock := time.Now().Add(time.Hour)
	m.now = func() time.Time { clock = clock.Add(d); return clock }
}

// The terminal says what it can do when rise starts. If that comes in pieces,
// the rest arrives as keys.
func TestLateAnswer(t *testing.T) {
	type unknown string // stands for the type that Bubble Tea sends
	keys := func(s string) (out []tea.Msg) {
		for _, r := range s {
			out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		return out
	}
	for _, c := range []struct {
		first, rest string
		want        string
	}{
		{"\x1b[?2026;2$", "yMy ", "My "},
		{"\x1b[?", "2026;2$yMy ", "My "},
		{"\x1b[?20", "26;2$y2$y", "2$y"},
		{"\x1b[?2026", ";x", ""},         // some other answer
		{"\x1b[?2026;2$y", "yes", "yes"}, // complete, so the keys are the user's
		{"\x1b[?2026", "1é1", "1é1"},     // not the rest of an answer
	} {
		m := newModel()
		fast(m, 10*time.Millisecond)
		run(t, m, unknown(c.first))
		for _, k := range keys(c.rest) {
			run(t, m, k)
		}
		if got := m.ed.Text(); got != c.want {
			t.Errorf("%q, then %q: typed %q, want %q", c.first, c.rest, got, c.want)
		}
	}
	// The rest never comes, so what was typed is not lost.
	m := newModel()
	var late tea.Msg
	m.later = func(_ time.Duration, msg tea.Msg) tea.Cmd {
		if _, ok := msg.(answerLate); ok {
			late = msg
		}
		return nil
	}
	run(t, m, unknown("\x1b_Gi=31;O"))
	for _, k := range keys("My text") {
		run(t, m, k)
	}
	run(t, m, late)
	run(t, m, late)
	if got := m.ed.Text(); got != "My text" {
		t.Errorf("typed text is lost: %q", got)
	}
	// Alt and a key are no answer.
	m = newModel()
	press(t, m, "alt+[", "m", "1", "alt+[", "?", "é")
	if got := m.ed.Text(); got != "m1?é" {
		t.Errorf("after Alt+[: %q", got)
	}
}

// A file dropped on the list, while an edited tab is hidden behind it.
func TestDropOnListKeepsText(t *testing.T) {
	m, dir := homeModel(t, nil, "a.md", "b.md")
	press(t, m, "n", "m", "i", "n", "e")
	hidden := m.tab
	press(t, m, "ctrl+e", "esc") // to the list; the tab stays, in Preview
	if !m.atHome {
		t.Fatal("setup: not at the list")
	}
	press(t, m, "esc", "ctrl+e") // back to it, and to Edit
	if m.atHome || m.mode != modeEdit {
		t.Fatal("setup: not in Edit")
	}
	// Open a file in a second tab through a link-free way: Ctrl+O and its path.
	press(t, m, "ctrl+e", "esc")      // list again
	press(t, m, "down", "enter")      // read b.md, which is listed
	m.choose(hidden)                  // Alt+1
	press(t, m, "ctrl+e")             // the edited tab is in Edit now
	press(t, m, "alt+2")              // back to the file that is read
	if m.tab == hidden || !m.listed { // setup
		t.Fatalf("setup: %q listed %v", m.file.Path, m.listed)
	}
	press(t, m, "esc") // closes it; the edited tab is behind the list, in Edit
	if !m.atHome || m.tab != hidden || m.mode != modeEdit {
		t.Fatalf("setup: home %v, hidden %v, mode %v", m.atHome, m.tab == hidden, m.mode)
	}
	run(t, m, tea.PasteMsg{Content: filepath.Join(dir, "a.md")})
	t.Logf("after the drop: home %v, notice %q", m.atHome, m.notice.text)
	press(t, m, "ctrl+o")
	if got := hidden.ed.Text(); got != "mine" {
		t.Errorf("text in the hidden tab is now %q", got)
	}
}

func TestDropOnList(t *testing.T) {
	m, dir := homeModel(t, nil, "a.md", "b.md")
	run(t, m, tea.PasteMsg{Content: filepath.Join(dir, "a.md")})
	if m.atHome {
		t.Errorf("a dropped file did not open; notice %q", m.notice.text)
	}
}

func TestDoubleClickInList(t *testing.T) {
	m, dir := homeModel(t, nil, "a.md", "b.md")
	write(t, filepath.Join(dir, "a.md"), strings.Repeat("- [ ] a box that is long enough\n", 30))
	fast(m, 50*time.Millisecond)
	for range 2 {
		run(t, m, tea.MouseClickMsg{X: 6, Y: 4, Button: tea.MouseLeft})
		run(t, m, tea.MouseReleaseMsg{X: 6, Y: 4, Button: tea.MouseLeft})
	}
	if m.atHome {
		t.Fatal("setup: nothing was opened")
	}
	if m.ed.Dirty() {
		t.Errorf("a double click in the list changed the file's text: %.40q", m.ed.Text())
	}
	n := 0
	old := openMedia
	defer func() { openMedia = old }()
	openMedia = func(string, string) error { n++; return nil }
	m, dir = homeModel(t, nil, "a.md", "b.md")
	write(t, filepath.Join(dir, "a.md"), strings.Repeat("[a video with a name](v.mp4)\n\n", 30))
	fast(m, 50*time.Millisecond)
	for _, y := range []int{4, 4} {
		run(t, m, tea.MouseClickMsg{X: 8, Y: y, Button: tea.MouseLeft})
	}
	if n > 0 {
		t.Error("a double click in the list started a video")
	}
}

func TestHeldKeysInList(t *testing.T) {
	m, _ := homeModel(t, nil, "a.md")
	fast(m, 30*time.Millisecond)
	press(t, m, "n", "n", "n", "n")
	if got := m.ed.Text(); got != "" {
		t.Errorf("a held N typed %q", got)
	}
	store := &config.Store{Dir: filepath.Join(t.TempDir(), "conf")}
	m, dir := homeModel(t, store, "a.md")
	store.SaveSession(config.Session{Tabs: []config.Spot{{Path: filepath.Join(dir, "a.md")}}})
	m = Home(store, dir)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	fast(m, 30*time.Millisecond)
	press(t, m, "t", "t", "t")
	if m.ed.Dirty() {
		t.Errorf("a held T typed into the file: %q", m.ed.Text())
	}
}

func TestHeldV(t *testing.T) {
	m, p := open(t, "base")
	press(t, m, "1")
	outside(t, p, "theirs")
	check(t, m)
	press(t, m, "ctrl+s")
	fast(m, 30*time.Millisecond)
	press(t, m, "v", "v", "v", "v")
	if m.dialog != dialogDiff {
		t.Errorf("a held V closed the page again: dialog %v", m.dialog)
	}
	// Nor does a version count as seen that was on the screen for a moment.
	press(t, m, "esc")
	m, p = open(t, "base")
	press(t, m, "1")
	outside(t, p, "second")
	check(t, m)
	press(t, m, "ctrl+s")
	outside(t, p, "the third version") // nobody has noticed it yet
	fast(m, 30*time.Millisecond)
	press(t, m, "v", "esc")
	fast(m, time.Second)
	press(t, m, "o")
	if disk(t, p) != "the third version" {
		t.Error("overwrote a version that was shown for 30 ms")
	}
}

// Reload, then Esc: the message promised that Ctrl+Z brings the text back.
func TestReloadThenEsc(t *testing.T) {
	m, dir := homeModel(t, nil, "a.md", "b.md")
	p := filepath.Join(dir, "a.md")
	press(t, m, "enter", "ctrl+e", "M", "I", "N", "E")
	outside(t, p, "theirs")
	check(t, m)
	press(t, m, "ctrl+s")
	if m.dialog != dialogConflict {
		t.Fatal("setup: no question")
	}
	press(t, m, "r")
	t.Logf("notice %q", m.notice.text)
	mine := m.tab
	press(t, m, "ctrl+e", "esc")
	if m.byDoc(mine.doc) == nil {
		t.Error("Esc closed the tab, and the text that Ctrl+Z was to bring back is gone")
	}
}

func TestNewNameFromList(t *testing.T) {
	m, dir := homeModel(t, nil, "a.md")
	press(t, m, "ctrl+o")
	run(t, m, tea.PasteMsg{Content: filepath.Join(dir, "brandnew.md")})
	press(t, m, "enter")
	if !strings.HasSuffix(m.file.Path, "brandnew.md") {
		t.Fatalf("setup: %q", m.file.Path)
	}
	if m.mode != modeEdit {
		t.Error("a new, empty file opens in Preview, where nothing can be typed")
	}
	if press(t, m, "esc"); !m.atHome || m.openTabs() != 0 {
		t.Error("Esc does not lead back before anything was typed")
	}
	press(t, m, "ctrl+o")
	run(t, m, tea.PasteMsg{Content: filepath.Join(dir, "brandnew.md")})
	press(t, m, "enter", "x", "esc")
	if m.atHome || m.ed.Text() != "x" {
		t.Error("Esc left a text that was typed")
	}
}

// A file that another program goes on writing.
func TestDiffKeepsPlace(t *testing.T) {
	m, p := open(t, strings.Repeat("line\n", 50))
	press(t, m, "x")
	outside(t, p, strings.Repeat("other\n", 60))
	check(t, m)
	press(t, m, "ctrl+s", "v")
	for range 30 {
		press(t, m, "down")
	}
	before := m.diff.top
	outside(t, p, strings.Repeat("other\n", 61))
	check(t, m)
	if m.diff.top != before {
		t.Errorf("the page jumped from %v to %v", before, m.diff.top)
	}
}

func TestEndingsShown(t *testing.T) {
	m, p := open(t, "a\r\nb\n")
	write(t, p, "a\nb\r\n")
	m.dialog, m.conflict = dialogConflict, true
	press(t, m, "v")
	if s := screen(m); strings.Contains(s, "Both versions are the same") {
		t.Error("says that both versions are the same, but the line endings differ")
	}
	m, p = open(t, "a\nb\nc\n")
	write(t, p, "a\r\nB\r\nc\r\n")
	m.dialog, m.conflict = dialogConflict, true
	press(t, m, "v")
	if s := screen(m); !strings.Contains(strings.ToLower(s), "ending") && !strings.Contains(s, "LF") {
		t.Errorf("one line and all line endings differ, and only the line is mentioned:\n%s", s)
	}
}

// A key that answers a question and is held a little too long.
func TestHeldAnswer(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Run("O", func(t *testing.T) {
		m, p := open(t, "base")
		press(t, m, "1")
		outside(t, p, "theirs")
		check(t, m)
		press(t, m, "ctrl+s")
		fast(m, 30*time.Millisecond)
		press(t, m, "o", "o", "o")
		if got := m.ed.Text(); got != "1base" {
			t.Errorf("typed into the file: %q", got)
		}
	})
	t.Run("R", func(t *testing.T) {
		m, p := open(t, "base")
		press(t, m, "1")
		outside(t, p, "theirs")
		check(t, m)
		press(t, m, "ctrl+s")
		fast(m, 30*time.Millisecond)
		press(t, m, "r", "r", "r")
		if got := m.ed.Text(); got != "theirs" {
			t.Errorf("typed into the file: %q", got)
		}
	})
	t.Run("D closes a tab", func(t *testing.T) {
		m, _ := openMany(t, "a.md", "b.md")
		press(t, m, "1", "ctrl+w")
		fast(m, 30*time.Millisecond)
		press(t, m, "d", "d", "d")
		for _, tb := range m.tabs {
			if tb.ed.Dirty() {
				t.Errorf("typed into another file: %q", tb.ed.Text())
			}
		}
	})
	t.Run("Enter in Save as", func(t *testing.T) {
		m := newModel()
		run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
		press(t, m, "x", "ctrl+s", "f", "i", "l", "e")
		fast(m, 30*time.Millisecond)
		press(t, m, "enter", "enter", "enter")
		if got := m.ed.Text(); got != "x" {
			t.Errorf("typed into the file: %q", got)
		}
	})
	t.Run("Enter on a new name from the list", func(t *testing.T) {
		m, dir := homeModel(t, nil, "a.md")
		press(t, m, "ctrl+o")
		run(t, m, tea.PasteMsg{Content: filepath.Join(dir, "brandnew.md")})
		fast(m, 30*time.Millisecond)
		press(t, m, "enter", "enter", "enter")
		if got := m.ed.Text(); got != "" {
			t.Errorf("typed into the file: %q", got)
		}
	})
}

// N, and then a text that begins with n, typed at a normal speed.
func TestLetterAfterN(t *testing.T) {
	m, _ := homeModel(t, nil, "a.md")
	fast(m, 300*time.Millisecond)
	press(t, m, "n", "n", "o", "t", "e")
	if got := m.ed.Text(); got != "note" {
		t.Errorf("typed note, got %q", got)
	}
}

// A click on a tab, then into its text.
func TestClickAfterTab(t *testing.T) {
	m, _ := openMany(t, "a.md", "b.md")
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	press(t, m, "alt+1")
	fast(m, 100*time.Millisecond) // the clock is read twice or so for each click
	first := m.tab
	x := strings.Index(strings.Split(screen(m), "\n")[0], "b.md")
	if x < 0 {
		t.Fatal(screen(m))
	}
	run(t, m, tea.MouseClickMsg{X: x + 1, Y: 0, Button: tea.MouseLeft})
	run(t, m, tea.MouseReleaseMsg{X: x + 1, Y: 0, Button: tea.MouseLeft})
	if m.tab == first {
		t.Fatal("setup: no other tab")
	}
	run(t, m, tea.MouseClickMsg{X: 12, Y: 1, Button: tea.MouseLeft})
	if m.ed.Position().Col == 0 {
		t.Error("the click into the text was ignored")
	}
	run(t, m, tea.MouseMotionMsg{X: 15, Y: 1, Button: tea.MouseLeft})
	run(t, m, tea.MouseReleaseMsg{X: 15, Y: 1, Button: tea.MouseLeft})
	if m.ed.SelectedText() == "" {
		t.Error("dragging from there selects nothing")
	}
}

// Three quick clicks on one file in the list.
func TestTripleClick(t *testing.T) {
	m, dir := homeModel(t, nil, "a.md", "b.md")
	write(t, filepath.Join(dir, "a.md"), strings.Repeat("- [ ] a box that is long enough\n", 30))
	fast(m, 50*time.Millisecond)
	for range 3 {
		run(t, m, tea.MouseClickMsg{X: 6, Y: 4, Button: tea.MouseLeft})
		run(t, m, tea.MouseReleaseMsg{X: 6, Y: 4, Button: tea.MouseLeft})
	}
	if m.ed.Dirty() {
		t.Error("the third click ticked a box")
	}
}

// Real bytes through the real program. The answers are what terminals send.
func TestRealAnswers(t *testing.T) {
	for _, c := range []struct {
		name   string
		pieces []string
		want   string
	}{
		{"cut before y", []string{"\x1b[?2026;2$", "y", "My "}, "My "},
		{"cut after ESC", []string{"\x1b", "[?2026;2$y", "My "}, "My "},
		{"cut in numbers", []string{"\x1b[?20", "26;2$y", "My "}, "My "},
		{"cut after CSI", []string{"\x1b[", "?2026;2$y", "My "}, "My "},
		{"cut after CSI ?", []string{"\x1b[?", "2026;2$y", "My "}, "My "},
		{"graphics, cut in text", []string{"\x1b_Gi=31;O", "K\x1b\\", "My "}, "My "},
		{"graphics, end comes in two", []string{"\x1b_Gi=31;O", "K\x1b", "\\", "My "}, "My "},
		{"graphics, cut after ESC", []string{"\x1b", "_Gi=31;OK\x1b\\", "My "}, "My "},
		{"version, cut after ESC", []string{"\x1b", "P>|Wez\x1b\\", "My "}, "My "},
		{"version, cut after P", []string{"\x1bP", ">|Wez\x1b\\", "My "}, "My "},
		{"version", []string{"\x1bP>|Wez", "Term 2024\x1b\\", "My "}, "My "},
		{"color with BEL", []string{"\x1b]11;rgb:00", "00/0000/0000\a", "My "}, "My "},
		{"mouse", []string{"\x1b[<35;1", "0;5M", "My "}, "My "},
		{"rest never comes", []string{"\x1b_Gi=31;O", "M", "y", " ", "t", "e", "x", "t"}, "My text"},
	} {
		r, w := io.Pipe()
		m := New(&config.Store{Dir: filepath.Join(t.TempDir(), "conf")})
		p := tea.NewProgram(m, tea.WithInput(r), tea.WithOutput(io.Discard), tea.WithWindowSize(80, 24))
		done := make(chan error, 1)
		go func() { _, err := p.Run(); done <- err }()
		for _, s := range c.pieces {
			time.Sleep(150 * time.Millisecond)
			io.WriteString(w, s)
		}
		time.Sleep(200 * time.Millisecond)
		p.Quit()
		w.Close()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Fatal("did not end")
		}
		if got := m.ed.Text(); got != c.want {
			t.Errorf("%-27s %q typed %q, want %q (mode %v, dialog %v)", c.name, c.pieces, got, c.want, m.mode, m.dialog)
		}
	}
}

// T, when one of the old tabs is open already under another path.
func TestSameFileLast(t *testing.T) {
	store := &config.Store{Dir: filepath.Join(t.TempDir(), "conf")}
	m, dir := homeModel(t, store, "a.md", "c.md")
	other := filepath.Join(t.TempDir(), "b.md")
	if err := os.Link(filepath.Join(dir, "a.md"), other); err != nil {
		t.Skip(err)
	}
	m.home.last = config.Session{Tabs: []config.Spot{{Path: other}, {Path: filepath.Join(dir, "c.md")}}}
	press(t, m, "enter") // a.md
	m.ed.Insert("mine")  // so that it stays open
	press(t, m, "esc", "t")
	if m.atHome || len(m.tabs) != 2 {
		t.Errorf("home %v, %d tabs", m.atHome, len(m.tabs))
	}
}

// New line endings while the page is scrolled down.
func TestEndingsWhileScrolled(t *testing.T) {
	m, p := open(t, strings.Repeat("line\n", 50))
	press(t, m, "x")
	outside(t, p, strings.Repeat("other\n", 60))
	check(t, m)
	press(t, m, "ctrl+s", "v")
	for range 30 {
		press(t, m, "down")
	}
	outside(t, p, strings.Repeat("other\r\n", 60))
	check(t, m)
	if s := screen(m); !strings.Contains(s, "ending") {
		t.Errorf("nothing tells that the line endings differ now; notice %q, top %v", m.notice.text, m.diff.top)
	}
}

// The writer empties the file for a moment before it writes it again.
func TestEmptyForAMoment(t *testing.T) {
	m, p := open(t, strings.Repeat("line\n", 50))
	press(t, m, "x")
	outside(t, p, strings.Repeat("other\n", 60))
	check(t, m)
	press(t, m, "ctrl+s", "v")
	for range 30 {
		press(t, m, "down")
	}
	before := m.diff.top
	outside(t, p, "")
	check(t, m)
	outside(t, p, strings.Repeat("other\n", 61))
	check(t, m)
	if m.diff.top != before {
		t.Errorf("from %v to %v", before, m.diff.top)
	}
}

// What a held key and a quick second press look like in time.
func TestHeldOrPressed(t *testing.T) {
	for _, c := range []struct {
		keys string
		gaps []int // in ms, before each key
		tick bool  // the time to wait ends after the last key
		want string
	}{
		{"nnnnn", []int{0, 500, 33, 33, 33}, true, ""},
		{"nnnnx", []int{0, 500, 33, 33, 200}, true, "x"},
		{"nnote", []int{0, 300, 120, 120, 120}, true, "note"},
		{"nnnx", []int{0, 300, 200, 200}, true, "nnx"},
		{"nn", []int{0, 400}, true, "n"},
		{"nn", []int{0, 900}, false, "n"},
	} {
		m, _ := homeModel(t, nil, "a.md")
		var ticks []tea.Msg
		m.later = func(_ time.Duration, msg tea.Msg) tea.Cmd { ticks = append(ticks, msg); return nil }
		clock := time.Now()
		m.now = func() time.Time { return clock }
		for i, k := range c.keys {
			clock = clock.Add(time.Duration(c.gaps[i]) * time.Millisecond)
			press(t, m, string(k))
		}
		if c.tick {
			for _, msg := range ticks {
				if _, ok := msg.(repeatLate); ok {
					run(t, m, msg)
				}
			}
		}
		if got := m.ed.Text(); got != c.want {
			t.Errorf("%q %v: %q, want %q", c.keys, c.gaps, got, c.want)
		}
	}
}

// Files open to be read, unless there is nothing to read.
func TestFirstView(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{"full.md": "# Hi\n\ntext\n", "empty.md": " \n", "main.go": "package main\n", "LICENSE": "MIT\n"} {
		write(t, filepath.Join(dir, name), text)
	}
	want := map[string]mode{"full.md": modePreview, "empty.md": modeEdit, "main.go": modeEdit, "LICENSE": modeEdit, "new.md": modeEdit}
	for name, first := range want {
		p := filepath.Join(dir, name)
		f, err := fileio.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		m := New(&config.Store{}, f) // on the command line
		m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
		run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
		if m.mode != first {
			t.Errorf("%s opens in view %v", name, m.mode)
		}
		for _, from := range []mode{modeEdit, modePreview} { // with Ctrl+O
			m = newModel()
			run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
			m.toggle(from)
			run(t, m, m.load(p, false))
			if m.mode != first || !strings.HasSuffix(m.file.Path, name) {
				t.Errorf("%s opens in view %v from view %v", name, m.mode, from)
			}
		}
	}
}
