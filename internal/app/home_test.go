package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
)

// homeModel shows a list of files, the first one being the newest.
func homeModel(t *testing.T, store *config.Store, names ...string) (*Model, string) {
	t.Helper()
	dir := t.TempDir()
	for i, n := range names {
		p := filepath.Join(dir, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("# text of "+filepath.Base(n)), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-time.Duration(i) * 24 * time.Hour)
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	if store == nil {
		store = &config.Store{}
	}
	m := Home(store, dir)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	clock := time.Now()
	m.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	run(t, m, m.Init())
	return m, dir
}

func selected(m *Model) string {
	if f := m.home.selected(); f != nil {
		return f.label
	}
	return ""
}

func TestFileList(t *testing.T) {
	m, _ := homeModel(t, nil, "new.md", "sub/old.md", "older.md", "note.txt")
	s := screen(m)
	for _, want := range []string{"rise", "3 files", "┃ new.md", "sub/old.md", "yesterday", "2 days ago", "Enter open"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q is missing:\n%s", want, s)
		}
	}
	if strings.Contains(s, "note.txt") || strings.Contains(s, "last") || strings.Contains(s, "Edit |") {
		t.Errorf("too much:\n%s", s)
	}
	press(t, m, "down", "enter")
	if m.atHome || m.mode != modePreview || len(m.tabs) != 1 || !strings.Contains(screen(m), "text of old.md") || !strings.Contains(screen(m), "Esc files") {
		t.Fatalf("not open in Preview:\n%s", screen(m))
	}
	press(t, m, "esc")
	if !m.atHome || selected(m) != "sub/old.md" || m.openTabs() != 0 {
		t.Fatalf("not back at the file: %q, %d tabs", selected(m), m.openTabs())
	}
	// A file that was changed stays open.
	press(t, m, "enter", "ctrl+e", "x", "ctrl+e", "esc")
	if !m.atHome || m.openTabs() != 1 || !strings.Contains(screen(m), "Esc 1 open tab") {
		t.Fatalf("%d tabs:\n%s", m.openTabs(), screen(m))
	}
	press(t, m, "up", "enter", "esc")
	if m.openTabs() != 1 {
		t.Fatalf("%d tabs", m.openTabs())
	}
	press(t, m, "esc")
	if m.atHome || !m.ed.Dirty() {
		t.Fatal("not back at the open tab")
	}
	press(t, m, "esc")
	if press(t, m, "ctrl+q") || m.dialog != dialogUnsaved {
		t.Fatal("quit without a question")
	}
	if !press(t, m, "d") {
		t.Fatal("did not quit")
	}
}

func TestFindInFileList(t *testing.T) {
	m, _ := homeModel(t, nil, "apple.md", "b/plan.md", "people.md", "zebra.md")
	press(t, m, "/", "p", "l")
	if got := len(m.home.shown); got != 4-1 {
		t.Fatalf("%d files match", got)
	}
	press(t, m, "a")
	if len(m.home.shown) != 1 || selected(m) != "b/plan.md" {
		t.Fatalf("%d files match, %q", len(m.home.shown), selected(m))
	}
	if s := screen(m); !strings.Contains(s, "Find: pla") || m.View().Cursor == nil {
		t.Errorf("no text field:\n%s", s)
	}
	press(t, m, "q") // letters are text now, not keys
	if s := screen(m); !strings.Contains(s, "No file matches") {
		t.Errorf("no message:\n%s", s)
	}
	press(t, m, "enter")
	if !m.atHome {
		t.Fatal("something was opened")
	}
	press(t, m, "esc")
	if len(m.home.shown) != 4 || m.home.finding {
		t.Fatal("the search did not end")
	}
	run(t, m, tea.PasteMsg{Content: "text"})
	if m.ed.Text() != "" {
		t.Fatal("pasted into a tab that nobody can see")
	}
	press(t, m, "/", "z", "enter")
	if !strings.HasSuffix(m.file.Path, "zebra.md") {
		t.Fatalf("opened %q", m.file.Path)
	}
}

func TestEmptyFileList(t *testing.T) {
	m, _ := homeModel(t, nil)
	if s := screen(m); !strings.Contains(s, "No Markdown files here") || !strings.Contains(s, "N new file") {
		t.Fatalf("%s", s)
	}
	press(t, m, "enter", "up", "down", "left", "right", "esc", "/", "esc", "x")
	if !m.atHome || m.ed.Text() != "" {
		t.Fatal("left the page")
	}
	press(t, m, "n", "h", "i")
	if m.atHome || m.mode != modeEdit || m.ed.Text() != "hi" || len(m.tabs) != 1 {
		t.Fatalf("no new file: %q", m.ed.Text())
	}
	press(t, m, "ctrl+w", "d")
	if !m.atHome || len(m.tabs) != 1 {
		t.Fatal("closing the last tab does not lead back")
	}
	m, _ = homeModel(t, nil)
	m.home.dir = filepath.Join(m.home.dir, "gone")
	run(t, m, m.searchHome())
	if s := screen(m); !strings.Contains(s, "Cannot read this folder") {
		t.Fatalf("%s", s)
	}
}

func TestLastTabsFromList(t *testing.T) {
	store := &config.Store{Dir: filepath.Join(t.TempDir(), "conf")}
	m, dir := homeModel(t, store, "a.md", "b.md", "c.md")
	store.SaveSession(config.Session{Tabs: []config.Spot{{Path: filepath.Join(dir, "a.md")}, {Path: filepath.Join(dir, "b.md")}}, Active: 1})
	m = Home(store, dir)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, tea.WindowSizeMsg{Width: 120, Height: 24})
	run(t, m, m.Init())
	if !strings.Contains(screen(m), "T last 2 tabs") {
		t.Fatalf("not offered:\n%s", screen(m))
	}
	// Only looking at the list does not forget them.
	m.Finish()
	if n := len(store.Session().Tabs); n != 2 {
		t.Fatalf("%d tabs are left", n)
	}
	press(t, m, "t")
	if m.atHome || len(m.tabs) != 2 || filepath.Base(m.file.Path) != "b.md" {
		t.Fatalf("%d tabs, %q", len(m.tabs), m.file.Path)
	}
	press(t, m, "ctrl+e", "esc")
	if s := screen(m); m.openTabs() != 2 || strings.Contains(s, "T last") {
		t.Fatalf("%d tabs:\n%s", m.openTabs(), s)
	}
	press(t, m, "t")
	if !m.atHome || len(m.tabs) != 2 {
		t.Fatal("opened them twice")
	}
}

// A file list must not move under the user while the search goes on.
func TestSelectionStays(t *testing.T) {
	m, _ := homeModel(t, nil, "b.md")
	now := time.Now()
	add := func(name string, old time.Duration) {
		run(t, m, homeMsg{id: m.home.id, done: true, next: nil, files: []homeFile{{path: name, label: name, lower: name, mod: now.Add(-old)}}})
	}
	m.home.repeated = false
	add("newest.md", -time.Second)
	if selected(m) != "newest.md" {
		t.Errorf("before a key was pressed: %q", selected(m))
	}
	press(t, m, "down")
	add("even newer.md", -2*time.Second)
	if selected(m) != "b.md" {
		t.Errorf("selected %q", selected(m))
	}
}

func TestFileListFits(t *testing.T) {
	m, _ := homeModel(t, nil, "a.md")
	hostile := "漢字/👩‍💻 \x1b[31mred\x07\u202e" + strings.Repeat("long ", 60) + ".md"
	var files []homeFile
	for i := range 200 {
		label := oneLine(fmt.Sprintf("%d %s", i, hostile))
		files = append(files, homeFile{label, label, strings.ToLower(label), time.Now()})
	}
	m.home.set(files)
	for _, find := range []string{"", "red", "rd", "漢", "nothing"} {
		for _, w := range []int{1, 2, 5, 9, 11, 12, 13, 20, 40, 80, 200} {
			for _, h := range []int{1, 2, 3, 4, 5, 6, 10, 13, 14, 15, 24, 50} {
				for _, note := range []string{"", "a notice"} {
					m.home.input.SetValue(find)
					m.home.filter()
					m.home.finding = find != ""
					m.notice.text = note
					run(t, m, tea.WindowSizeMsg{Width: w, Height: h})
					m.home.move(len(m.home.shown) / 2)
					v := m.View()
					lines := strings.Split(v.Content, "\n")
					if len(lines) != h {
						t.Fatalf("%dx%d: %d rows", w, h, len(lines))
					}
					for _, l := range lines {
						if lipgloss.Width(l) != w {
							t.Fatalf("%dx%d: %d wide: %q", w, h, lipgloss.Width(l), l)
						}
					}
					if c := v.Cursor; c != nil && (c.X >= w || c.Y >= h) {
						t.Fatalf("%dx%d: cursor at %d,%d", w, h, c.X, c.Y)
					}
					if s := screen(m); strings.ContainsAny(s, "\x1b\x07\u202e") {
						t.Fatalf("raw characters: %q", s)
					}
				}
			}
		}
	}
}

func TestFileListMouse(t *testing.T) {
	var names []string
	for i := range 30 {
		names = append(names, fmt.Sprintf("f%02d.md", i))
	}
	m, _ := homeModel(t, nil, names...)
	click := func(text string) {
		t.Helper()
		for y, l := range strings.Split(screen(m), "\n") {
			if x := strings.Index(l, text); x >= 0 {
				run(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
				return
			}
		}
		t.Fatalf("%q is not shown:\n%s", text, screen(m))
	}
	for range 7 {
		run(t, m, tea.MouseWheelMsg{X: 5, Y: 5, Button: tea.MouseWheelDown})
	}
	if selected(m) != "f07.md" {
		t.Fatalf("the wheel went to %q", selected(m))
	}
	run(t, m, tea.MouseClickMsg{X: 5, Y: 0, Button: tea.MouseLeft})
	if !m.atHome {
		t.Fatal("a click on the title opened something")
	}
	click("f06.md")
	if !strings.HasSuffix(m.file.Path, "f06.md") {
		t.Fatalf("opened %q", m.file.Path)
	}
}

func TestAgo(t *testing.T) {
	now := time.Date(2026, 12, 28, 15, 0, 0, 0, time.Local)
	for want, at := range map[string]time.Time{
		"just now":       now.Add(-5 * time.Second),
		"1 minute ago":   now.Add(-time.Minute),
		"3 hours ago":    now.Add(-3 * time.Hour),
		"yesterday":      now.Add(-16 * time.Hour),
		"6 days ago":     now.AddDate(0, 0, -6),
		"12 Dec 2026":    time.Date(2026, 12, 12, 9, 0, 0, 0, time.Local),
		"1 Jan 2030":     time.Date(2030, 1, 1, 0, 0, 0, 0, time.Local),
		"59 minutes ago": now.Add(-time.Hour + time.Second),
	} {
		if got := ago(at, now); got != want {
			t.Errorf("%v: %q, want %q", at, got, want)
		}
	}
}
