package app

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/editor"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/preview"
)

func click(t *testing.T, m *Model, text string) {
	t.Helper()
	for y, row := range strings.Split(screen(m), "\n") {
		if x := strings.Index(row, text); x >= 0 {
			run(t, m, tea.MouseClickMsg{X: len([]rune(row[:x])) + 1, Y: y, Button: tea.MouseLeft})
			run(t, m, tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
			return
		}
	}
	t.Fatalf("%q is not on the screen:\n%s", text, screen(m))
}

func TestTickInPreview(t *testing.T) {
	for _, src := range []string{
		"---\na: b\n---\n\n- [ ] one\n- [X] two\n\n> 1. [ ] three\n",
		"\ufeffx[^1]\r\n\r\n- [ ] one\r\n- [X] two\r\n\r\n> 1. [ ] three\r\n\r\n[^1]: note\r\n",
	} {
		m, _ := open(t, src)
		press(t, m, "ctrl+e")
		click(t, m, "[ ] one")
		click(t, m, "[x] two")
		click(t, m, "[ ] three")
		want := strings.NewReplacer("[ ] one", "[x] one", "[X] two", "[ ] two", "[ ] three", "[x] three").Replace(strings.TrimPrefix(src, "\ufeff"))
		if m.ed.Text() != want || !m.ed.Dirty() {
			t.Errorf("got %q, want %q", m.ed.Text(), want)
		}
		if s := screen(m); !strings.Contains(s, "[x] one") || !strings.Contains(s, "[ ] two") {
			t.Errorf("the preview still shows\n%s", s)
		}
	}
	// By keyboard.
	m, _ := open(t, "- [ ] a\n- [ ] b\n")
	press(t, m, "ctrl+e")
	run(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	run(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	press(t, m, "enter", "enter", "enter")
	if m.ed.Text() != "- [ ] a\n- [x] b\n" {
		t.Errorf("got %q", m.ed.Text())
	}
}

func TestTickStale(t *testing.T) {
	m, _ := open(t, "- [ ] a\n- [ ] b\n")
	press(t, m, "ctrl+e")
	// Two boxes before the preview has caught up.
	m.Update(preview.TickMsg{Offset: 2, From: m.pv})
	m.Update(preview.TickMsg{Offset: 10, From: m.pv})
	if m.ed.Text() != "- [x] a\n- [x] b\n" {
		t.Errorf("got %q", m.ed.Text())
	}
	// Any other change moves things.
	m.ed.Insert("- [ ] ")
	m.Update(preview.TickMsg{Offset: 2, From: m.pv})
	if m.ed.Text() != "- [ ] - [x] a\n- [x] b\n" {
		t.Errorf("an old box was ticked: %q", m.ed.Text())
	}
}

func TestCopyCode(t *testing.T) {
	m, _ := open(t, "a\n\n> ```sh\r\n> ls \x1b[8m\u202e-l\r\n>\r\n>   pwd\r\n> ```\n\nb[^1]\n\n[^1]: n\n\n    ```\n    in note\n    ```\n")
	press(t, m, "ctrl+e")
	// Not through click, which would write to the real clipboard.
	copied := func(tabs int) string {
		var got string
		for range tabs {
			m.pv.Update(tea.KeyPressMsg{Code: tea.KeyTab})
		}
		if msg, ok := m.pv.Update(tea.KeyPressMsg{Code: tea.KeyEnter})().(preview.CopyMsg); ok {
			m.copyCode(msg.Text)
			m.clipBusy, got = false, m.clip
		}
		return got
	}
	if got := copied(1); got != "ls [8m-l\n\n  pwd" {
		t.Errorf("copied %q", got)
	}
	if got := copied(1); got != "in note" {
		t.Errorf("copied %q from the footnote", got)
	}
}

func TestMedia(t *testing.T) {
	m, p := open(t, "![My clip](clip.mp4)\n\n![](missing.mp3)\n\n![run](evil.exe)\n\n[web](https://x.y/a.mp4)\n")
	dir := filepath.Dir(p)
	if err := os.WriteFile(filepath.Join(dir, "clip.mp4"), make([]byte, 3<<20), 0o644); err != nil {
		t.Fatal(err)
	}
	var opened []string
	old := openMedia
	defer func() { openMedia = old }()
	openMedia = func(d, target string) error {
		if d != dir {
			t.Errorf("looked in %s", d)
		}
		opened = append(opened, target)
		return nil
	}
	press(t, m, "ctrl+e")
	s := screen(m)
	for _, want := range []string{"▶ My clip · video (clip.mp4) · 3 MB", "▶ missing.mp3 · audio · not found", "[image: run] (evil.exe)"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q in\n%s", want, s)
		}
	}
	if len(opened) > 0 {
		t.Fatal("something opened by itself")
	}
	click(t, m, "My clip")
	click(t, m, "missing.mp3")
	if !slices.Equal(opened, []string{"clip.mp4", "missing.mp3"}) {
		t.Errorf("opened %q", opened)
	}
}

// TestOtherTab switches tabs before the message of a click has arrived.
func TestOtherTab(t *testing.T) {
	m, _ := openMany(t, "a.md", "b.md")
	for _, tb := range m.tabs {
		tb.ed.SetText("- [ ] x\n\n[v](v.mp4)\n")
	}
	press(t, m, "alt+2", "ctrl+e", "alt+1", "ctrl+e")
	old := openMedia
	defer func() { openMedia = old }()
	openMedia = func(string, string) error { t.Error("opened from the wrong tab"); return nil }
	from := m.pv
	press(t, m, "alt+2")
	run(t, m, preview.TickMsg{Offset: 2, From: from})
	run(t, m, preview.OpenLinkMsg{URL: "v.mp4", From: from})
	for _, tb := range m.tabs {
		if strings.Contains(tb.ed.Text(), "[x]") {
			t.Error("a box in the wrong tab was ticked")
		}
	}
}

// TestOpenOnce holds Enter, and clicks twice.
func TestOpenOnce(t *testing.T) {
	m, _ := open(t, "[v](v.mp4)\n")
	n := 0
	old := openMedia
	defer func() { openMedia = old }()
	openMedia = func(string, string) error { n++; return nil }
	press(t, m, "ctrl+e")
	clock := time.Now()
	m.now = func() time.Time { clock = clock.Add(20 * time.Millisecond); return clock }
	run(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	for range 10 {
		press(t, m, "enter")
	}
	if n != 1 {
		t.Errorf("a held key opened it %d times", n)
	}
	click(t, m, "v (")
	click(t, m, "v (")
	if n != 2 {
		t.Errorf("a double click opened it %d times", n-1)
	}
	run(t, m, tea.MouseWheelMsg{Button: tea.MouseWheelDown, X: 5, Y: 3})
	click(t, m, "v (")
	if n != 3 {
		t.Error("a click after scrolling was ignored")
	}
}

// TestLinksInFileList must say where a link leads, and not open one that was
// only pasted.
func TestLinksInFileList(t *testing.T) {
	m, p := open(t, "x")
	link := filepath.Join(filepath.Dir(p), "link.md")
	if err := os.Symlink(p, link); err != nil {
		t.Skip("cannot make links here:", err)
	}
	if _, _, links, _, err := list(filepath.Dir(p)); err != nil || len(links) != 1 || !platform.SamePath(links["link.md"], p) {
		t.Errorf("links %q, %v", links, err)
	}
	far := filepath.Join(filepath.Dir(p), strings.Repeat("far", 60)+".md")
	if err := os.Symlink(far, filepath.Join(filepath.Dir(p), "far.md")); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{20, 40, 100} {
		run(t, m, tea.WindowSizeMsg{Width: width, Height: 24})
		press(t, m, "ctrl+o")
		if n := strings.Count(m.View().Content, "link "); n != 2 {
			t.Errorf("width %d: %d of 2 links are marked", width, n)
		}
		press(t, m, "esc")
	}
	folder := filepath.Join(filepath.Dir(p), "folder")
	if err := os.Symlink(filepath.Dir(p), folder); err != nil {
		t.Fatal(err)
	}
	if !platform.ThroughLink(filepath.Join(folder, filepath.Base(p))) && filepath.Separator == '\\' || platform.ThroughLink(p) {
		t.Error("ThroughLink is wrong")
	}
	if cmd := m.pasted(link); cmd != nil && cmd() != nil {
		t.Error("a pasted link is offered")
	}
}

func TestAlignKey(t *testing.T) {
	m, _ := open(t, "|a|b|\n|-|-|\n|1|2|\n")
	press(t, m, "ctrl+t")
	if m.ed.Text() != "| a   | b   |\n| --- | --- |\n| 1   | 2   |\n" {
		t.Errorf("got %q", m.ed.Text())
	}
}

func TestDroppedFile(t *testing.T) {
	m, p := open(t, "text")
	other := filepath.Join(filepath.Dir(p), "b c.md")
	third := filepath.Join(filepath.Dir(p), "d.md")
	for _, f := range []string{other, third} {
		if err := os.WriteFile(f, []byte("other"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	both := tea.PasteMsg{Content: `"` + other + `" "` + third + `"`}
	// In Edit the path goes in, and Ctrl+O opens the files instead.
	run(t, m, both)
	if !strings.HasPrefix(m.ed.Text(), `"`) || len(m.tabs) != 1 || !strings.Contains(screen(m), dropHint) {
		t.Fatalf("%q, %d tabs", m.ed.Text(), len(m.tabs))
	}
	press(t, m, "ctrl+o")
	if len(m.tabs) != 3 || m.tabs[0].ed.Text() != "text" || !strings.HasSuffix(m.file.Path, "d.md") {
		t.Fatalf("%d tabs, first %q", len(m.tabs), m.tabs[0].ed.Text())
	}
	// Once the hint is gone, Ctrl+O is what it always was.
	m, _ = open(t, "text")
	run(t, m, both)
	run(t, m, clearNoticeMsg(m.noticeID))
	press(t, m, "ctrl+o")
	if m.dialog != dialogPicker || m.ed.Text() == "text" {
		t.Error("a hidden hint was followed")
	}
	// Nor when it does not fit.
	m, _ = open(t, "text")
	run(t, m, tea.WindowSizeMsg{Width: 33, Height: 20})
	run(t, m, both)
	press(t, m, "ctrl+o")
	if m.dialog != dialogPicker || m.ed.Text() == "text" {
		t.Error("a hint that is cut off was followed")
	}
	m, _ = open(t, "text")
	press(t, m, "ctrl+r")
	m.find.blur()
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 4})
	run(t, m, both)
	press(t, m, "ctrl+o")
	if m.dialog != dialogPicker || m.ed.Text() == "text" {
		t.Error("a hint that the find bar covers was followed")
	}
	// In Preview they open at once.
	m, _ = open(t, "text")
	press(t, m, "ctrl+e")
	run(t, m, both)
	if len(m.tabs) != 3 {
		t.Errorf("%d tabs", len(m.tabs))
	}
	run(t, m, tea.PasteMsg{Content: "just text"})
	if m.tabs[0].ed.Text() != "text" {
		t.Error("Preview took a paste")
	}
}

// TestPasteNul is what WezTerm on Windows sends for a pasted "Ab".
func TestPasteNul(t *testing.T) {
	m, _ := open(t, "")
	run(t, m, tea.PasteMsg{Content: "\x00Ab"})
	press(t, m, "ctrl+a")
	run(t, m, tea.PasteMsg{Content: "\x00"})
	press(t, m, "ctrl+f")
	run(t, m, tea.PasteMsg{Content: "\x00Ab"})
	if m.ed.Text() != "Ab" || m.find.query.Value() != "Ab" {
		t.Errorf("text %q, search %q", m.ed.Text(), m.find.query.Value())
	}
}

// resumed is a start of rise where the user presses T at once.
func resumed(store *config.Store) *Model {
	m := Home(store, "no such folder")
	if len(m.home.last.Tabs) > 0 {
		msg := readLast(m.home.last)
		m.loading, msg.id = true, m.loadID
		m.lastReady(msg)
	}
	return m
}

func TestResume(t *testing.T) {
	dir := t.TempDir()
	store := &config.Store{Dir: filepath.Join(dir, "conf")}
	var files []*fileio.File
	for _, name := range []string{"a.md", "b.md", "gone.md"} {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(strings.Repeat("some words\n\n", 200)), 0o644); err != nil {
			t.Fatal(err)
		}
		f, err := fileio.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	size := tea.WindowSizeMsg{Width: 80, Height: 24}
	m := New(store, files...)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, size)
	press(t, m, "ctrl+e")
	m.ed.Place(editor.Position{Line: 100, Col: 4}, 95)
	press(t, m, "alt+2")
	m.pv.ScrollToLine(60)
	press(t, m, "ctrl+n") // a tab without a file is not kept
	press(t, m, "alt+2")
	m.Finish()
	if err := os.Remove(filepath.Join(dir, "gone.md")); err != nil {
		t.Fatal(err)
	}

	m = resumed(store)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, size)
	if len(m.tabs) != 2 || m.tab != m.tabs[1] || m.mode != modePreview || m.pv.TopLine() != 60 {
		t.Fatalf("%d tabs, preview at %d", len(m.tabs), m.pv.TopLine())
	}
	press(t, m, "alt+1")
	if m.mode != modeEdit || m.ed.Position() != (editor.Position{Line: 100, Col: 4}) || m.ed.TopLine() != 95 {
		t.Errorf("at %v, top %d", m.ed.Position(), m.ed.TopLine())
	}

	// Piped text leaves the list alone.
	pm := Piped(store, &fileio.File{Text: "# piped"})
	pm.later = m.later
	run(t, pm, size)
	if !strings.Contains(screen(pm), "piped") || pm.mode != modePreview {
		t.Error("the piped text is not shown")
	}
	pm.Finish()
	if n := len(store.Session().Tabs); n != 3 {
		t.Errorf("%d tabs are left after a pipe", n)
	}

	// A file that cannot be read in time does not stop the start, and stays.
	oldWait, oldLoad := reopenFor, loadFile
	defer func() { reopenFor, loadFile = oldWait, oldLoad }()
	reopenFor = 300 * time.Millisecond
	block := make(chan bool)
	defer close(block)
	loadFile = func(p string) (*fileio.File, error) {
		if strings.HasSuffix(p, "a.md") {
			<-block
			return nil, errors.New("too late")
		}
		return fileio.Load(p)
	}
	m = resumed(store)
	if len(m.tabs) != 1 || !strings.HasSuffix(m.file.Path, "b.md") || m.notice.text == "" {
		t.Errorf("%d tabs, %q", len(m.tabs), m.notice.text)
	}
	m.Finish()
	if n := len(store.Session().Tabs); n != 2 {
		t.Errorf("%d tabs are kept", n)
	}

	// The user opens it later: it must not come back twice.
	loadFile = oldLoad
	m = resumed(store)
	m.missed = []config.Spot{{Path: m.file.Path}}
	m.Finish()
	if n := len(store.Session().Tabs); n != 2 {
		t.Errorf("%d tabs are kept with one opened again", n)
	}

	// Damaged settings do not cost the list.
	conf, err := os.ReadFile(store.Path())
	if err := os.MkdirAll(store.Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store.Path(), []byte("{ oops"), 0o644); err != nil {
		t.Fatal(err)
	}
	resumed(store).Finish()
	if n := len(store.Session().Tabs); n != 2 {
		t.Errorf("%d tabs are kept with damaged settings", n)
	}
	if err != nil {
		os.Remove(store.Path())
	} else if err := os.WriteFile(store.Path(), conf, 0o644); err != nil {
		t.Fatal(err)
	}

	// A folder that is gone is mentioned once, and its file comes back with it.
	lost := config.Spot{Path: filepath.Join(dir, "no", "such.md")}
	store.SaveSession(config.Session{Tabs: append(store.Session().Tabs, lost)})
	for i := range 2 {
		m = resumed(store)
		if (m.notice.text != "") != (i == 0) {
			t.Errorf("start %d says %q", i, m.notice.text)
		}
		m.Finish()
	}
	if err := os.Mkdir(filepath.Dir(lost.Path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lost.Path, []byte("back"), 0o644); err != nil {
		t.Fatal(err)
	}
	if m = resumed(store); len(m.tabs) != 3 {
		t.Errorf("%d tabs after the folder came back", len(m.tabs))
	}
	m.Finish()
	os.RemoveAll(filepath.Dir(lost.Path))
	for range maxFailed + 1 {
		resumed(store).Finish()
	}
	if n := len(store.Session().Tabs); n != 2 {
		t.Errorf("%d tabs are kept for good", n)
	}

	// Turned off, nothing is opened and no list stays behind.
	if err := store.Update(func(c *config.Config) { c.RestoreTabs = false }); err != nil {
		t.Fatal(err)
	}
	m = resumed(store)
	if m.file.Path != "" {
		t.Error("a tab came back")
	}
	m.Finish()
	if len(store.Session().Tabs) != 0 {
		t.Error("the list is still there")
	}
}
