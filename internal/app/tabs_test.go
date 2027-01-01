package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
)

func openMany(t *testing.T, names ...string) (*Model, string) {
	t.Helper()
	dir := t.TempDir()
	var files []*fileio.File
	for _, n := range names {
		p := filepath.Join(dir, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("text of "+n), 0o644)
		f, err := fileio.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	m := newModel(files...)
	run(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	return m, dir
}

func TestTabsKeepTheirState(t *testing.T) {
	m, _ := openMany(t, "a.md", "b.md", "c.md")
	press(t, m, "1", "ctrl+pgdown", "2", "ctrl+e", "alt+1")
	if m.ed.Text() != "1text of a.md" || m.mode != modeEdit {
		t.Fatalf("first tab holds %q", m.ed.Text())
	}
	press(t, m, "ctrl+z")
	if m.ed.Text() != "text of a.md" || m.tabs[1].ed.Text() != "2text of b.md" {
		t.Fatal("undo is not separate")
	}
	press(t, m, "ctrl+pgdown")
	if m.mode != modePreview || !m.rendered {
		t.Fatal("the second tab lost its view")
	}
	press(t, m, "ctrl+pgdown", "ctrl+pgdown")
	if m.tab != m.tabs[0] {
		t.Fatal("tabs do not wrap round")
	}
	press(t, m, "alt+9")
	if m.tab != m.tabs[0] {
		t.Fatal("a tab that does not exist was chosen")
	}
}

func TestCloseAndQuitAskForEachTab(t *testing.T) {
	m, dir := openMany(t, "a.md", "b.md", "c.md")
	press(t, m, "1", "alt+3", "3", "alt+2")
	if press(t, m, "ctrl+q") || m.dialog != dialogUnsaved || m.tab != m.tabs[0] {
		t.Fatal("did not ask about the first tab")
	}
	if press(t, m, "s") || m.dialog != dialogUnsaved || m.tab != m.tabs[2] {
		t.Fatal("did not ask about the third tab")
	}
	press(t, m, "esc")
	if len(m.tabs) != 3 || disk(t, filepath.Join(dir, "a.md")) != "1text of a.md" {
		t.Fatal("cancelling went wrong")
	}
	press(t, m, "ctrl+w")
	if m.dialog != dialogUnsaved {
		t.Fatal("closing did not ask")
	}
	press(t, m, "d")
	if len(m.tabs) != 2 || disk(t, filepath.Join(dir, "c.md")) != "text of c.md" {
		t.Fatal("discarding went wrong")
	}
	press(t, m, "ctrl+w", "ctrl+w")
	if len(m.tabs) != 1 || m.file.Path != "" {
		t.Fatal("closing the last tab must leave an empty one")
	}
	if !press(t, m, "ctrl+q") {
		t.Fatal("did not quit")
	}
}

// Discarding in one tab must not count for a later question.
func TestDiscardIsForgottenAfterCancel(t *testing.T) {
	m, _ := openMany(t, "a.md", "b.md")
	press(t, m, "1", "alt+2", "2", "ctrl+q", "d", "esc")
	if press(t, m, "ctrl+q", "d") || m.dialog != dialogUnsaved {
		t.Fatal("only one question was asked")
	}
	press(t, m, "esc")
	if m.tabs[0].dropped || m.tabs[1].dropped {
		t.Fatal("still marked as discarded")
	}
}

func TestSaveInAnotherTab(t *testing.T) {
	m, dir := openMany(t, "a.md", "b.md")
	press(t, m, "1")
	save := m.save()
	press(t, m, "2", "ctrl+s", "alt+2", "x")
	run(t, m, save())
	if got := disk(t, filepath.Join(dir, "a.md")); got != "12text of a.md" || m.tabs[0].ed.Dirty() {
		t.Fatalf("saved %q", got)
	}
	if m.tab != m.tabs[1] || !m.ed.Dirty() || disk(t, filepath.Join(dir, "b.md")) != "text of b.md" {
		t.Fatal("the save touched the wrong tab")
	}
}

func TestSameFileOpensOnce(t *testing.T) {
	m, dir := openMany(t, "a.md", "b.md")
	run(t, m, m.load(filepath.Join(dir, ".", "a.md"), true))
	run(t, m, m.load(filepath.Join(dir, "b.md"), true))
	if len(m.tabs) != 2 || m.tab != m.tabs[1] {
		t.Fatal("a file was opened twice")
	}
	run(t, m, m.load(filepath.Join(dir, "gone.md"), true))
	if len(m.tabs) != 2 || !strings.Contains(screen(m), "no longer exists") {
		t.Fatal("a missing file was opened")
	}
}

func TestScrollSurvivesTabSwitch(t *testing.T) {
	m, dir := openMany(t, "a.md", "b.md")
	long := filepath.Join(dir, "long.md")
	os.WriteFile(long, []byte(strings.Repeat("para\n\n", 300)), 0o644)
	run(t, m, m.load(long, true))
	m.pv.ScrollToLine(200)
	at := m.pv.TopLine()
	press(t, m, "alt+1", "alt+3")
	if got := m.pv.TopLine(); at < 190 || got != at {
		t.Fatalf("preview went from line %d to %d", at, got)
	}
	press(t, m, "ctrl+e")
	if got := m.ed.TopLine(); got < at-1 || got > at+1 {
		t.Fatalf("editor is at line %d, not %d", got, at)
	}
}

func TestTabBar(t *testing.T) {
	m, _ := openMany(t, "a.md", "x/same.md", "y/same.md", "a very long file name that goes on.md", "漢字漢字.md")
	press(t, m, "1")
	if s := screen(m); !strings.Contains(s, "● a.md") {
		t.Fatalf("no mark for unsaved changes: %q", s[:100])
	}
	if a, b := m.tabName(m.tabs[1]), m.tabName(m.tabs[2]); a == b {
		t.Fatalf("both are called %q", a)
	}
	for w := range 101 {
		for _, u := range m.tabs {
			m.choose(u)
			bar, spots := m.tabBar(w)
			if got := lipgloss.Width(bar); got != w {
				t.Fatalf("bar is %d wide, want %d", got, w)
			}
			found := false
			for _, s := range spots {
				found = found || s.tab == u
				if s.to > w || s.from > s.to {
					t.Fatalf("a tab reaches from %d to %d of %d", s.from, s.to, w)
				}
			}
			if !found {
				t.Fatalf("the current tab is hidden at width %d", w)
			}
		}
	}
	m.choose(m.tabs[0])
	_, spots := m.tabBar(m.toggleStart())
	run(t, m, tea.MouseClickMsg{X: spots[1].from + 1, Y: 0, Button: tea.MouseLeft})
	if m.tab != spots[1].tab {
		t.Fatal("clicking a tab did nothing")
	}
}

func TestOpenDialog(t *testing.T) {
	m, dir := openMany(t, "a.md", "notes.txt", "sub/deep.md", "prog.exe")
	m.store = &config.Store{Dir: t.TempDir()}
	m.store.Touch(filepath.Join(dir, "sub", "deep.md"), true)
	m.store.Touch(filepath.Join(dir, "notes.txt"), true)
	m.choose(m.tabs[0])
	for len(m.tabs) > 1 {
		m.remove(m.tabs[1])
	}
	press(t, m, "ctrl+o")
	s := screen(m)
	for _, want := range []string{"deep.md", "recent", "notes.txt", "sub" + string(filepath.Separator), ".."} {
		if !strings.Contains(s, want) {
			t.Errorf("%q is missing", want)
		}
	}
	if strings.Count(s, "notes.txt") != 1 {
		t.Error("a file is listed twice")
	}
	if strings.Contains(s, "prog.exe") {
		t.Error("a program is listed")
	}
	press(t, m, "n", "o", "t", "enter")
	if filepath.Base(m.file.Path) != "notes.txt" || len(m.tabs) != 2 {
		t.Fatalf("opened %q", m.file.Path)
	}
	press(t, m, "ctrl+o")
	run(t, m, tea.PasteMsg{Content: `"` + filepath.Join(dir, "sub", "deep.md") + "\"\r\n"})
	press(t, m, "enter")
	if filepath.Base(m.file.Path) != "deep.md" {
		t.Fatalf("a pasted path opened %q", m.file.Path)
	}
	if r := m.store.Recent(); len(r) != 2 || filepath.Base(r[0]) != "deep.md" {
		t.Fatalf("recent files: %q", r)
	}
}

func TestPalette(t *testing.T) {
	m, _ := open(t, "x")
	press(t, m, "ctrl+p", "l", "i", "n", "e", " ", "n", "u", "m", "enter")
	if m.config.LineNumbers || m.dialog != dialogNone {
		t.Fatal("the command did not run")
	}
	press(t, m, "ctrl+p", "z", "z", "z", "enter")
	if m.dialog != dialogPicker || !strings.Contains(screen(m), "No such command") {
		t.Fatal("no message without a match")
	}
	press(t, m, "esc", "Q")
	if m.ed.Text() != "Qx" {
		t.Fatalf("%q", m.ed.Text())
	}
	for _, c := range commands {
		if c.key.Help().Desc == "" || c.run == nil {
			t.Error("a command has no text or does nothing")
		}
	}
}

func TestDialogsFitEverySize(t *testing.T) {
	m, _ := openMany(t, "a.md", "b.md")
	for _, k := range []string{"ctrl+p", "ctrl+o", "ctrl+l", "ctrl+g", "ctrl+f", "ctrl+r"} {
		press(t, m, k)
		for _, w := range []int{1, 5, 12, 40, 200} {
			for _, h := range []int{1, 2, 3, 4, 5, 8, 24} {
				run(t, m, tea.WindowSizeMsg{Width: w, Height: h})
				v := m.View()
				if gw, gh := lipgloss.Width(v.Content), lipgloss.Height(v.Content); gw > w || gh > h {
					t.Fatalf("%s: %dx%d on a %dx%d screen", k, gw, gh, w, h)
				}
				if c := v.Cursor; c != nil && (c.X < 0 || c.Y < 0 || c.X >= w || c.Y >= h) {
					t.Fatalf("%s: cursor at %d,%d of %dx%d", k, c.X, c.Y, w, h)
				}
			}
		}
		press(t, m, "esc")
	}
}

func TestSettingsFile(t *testing.T) {
	m, _ := open(t, "x")
	m.store = &config.Store{Dir: filepath.Join(t.TempDir(), "rise")}
	run(t, m, m.openConfig())
	if !m.file.Exists || !strings.Contains(m.ed.Text(), "text_width") {
		t.Fatalf("opened %q", m.ed.Text())
	}
	press(t, m, "ctrl+a")
	run(t, m, tea.PasteMsg{Content: `{"line_numbers": false}`})
	press(t, m, "ctrl+s")
	if m.config.LineNumbers || !m.config.Colors {
		t.Fatalf("not applied after saving: %+v", m.config)
	}
	press(t, m, "z", "ctrl+s")
	if !strings.Contains(screen(m), "settings not used") {
		t.Fatal("a damaged file was accepted silently")
	}
}

// Looking for a far link takes several steps, which the app has to pass on.
func TestTabFindsFarLink(t *testing.T) {
	m, dir := openMany(t, "a.md")
	far := filepath.Join(dir, "far.md")
	text := "[r]: a.md\n\n" + strings.Repeat("Some [words] in brackets, mail @ home.\n\n", 60_000) + "The [r] link.\n"
	os.WriteFile(far, []byte(text), 0o644)
	run(t, m, m.load(far, true))
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	steps := 0
	for cmd != nil && steps < 10_000 {
		steps++
		var msg tea.Msg = cmd()
		if b, ok := msg.(tea.BatchMsg); ok && len(b) == 1 {
			msg = b[0]()
		}
		_, cmd = m.Update(msg)
	}
	t.Logf("%d steps", steps)
	press(t, m, "enter")
	if filepath.Base(m.file.Path) != "a.md" {
		t.Fatalf("Tab and Enter led to %q after %d steps", m.file.Path, steps)
	}
}
