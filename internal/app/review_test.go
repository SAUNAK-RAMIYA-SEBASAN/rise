package app

// These tests come from the review of wave 2. Each one failed before its fix.

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/preview"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

func files(t *testing.T, names ...string) (*Model, string) {
	t.Helper()
	dir := t.TempDir()
	var fs []*fileio.File
	for _, n := range names {
		p := filepath.Join(dir, n)
		os.WriteFile(p, []byte("text of "+n+"\n"), 0o644)
		f, err := fileio.Load(p)
		if err != nil {
			t.Fatal(err)
		}
		fs = append(fs, f)
	}
	m := newModel(fs...)
	run(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	return m, dir
}

func char(s string) tea.KeyPressMsg { return tea.KeyPressMsg{Code: []rune(s)[0], Text: s} }
func ctrl(r rune) tea.KeyPressMsg   { return tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl} }

func diskOrNone(p string) string { b, _ := os.ReadFile(p); return string(b) }

// Quit, S for the first tab, Ctrl+Q while that save runs.
func TestQuitWithoutWaitingLosesOtherTabs(t *testing.T) {
	m, _ := files(t, "a.md", "b.md")
	press(t, m, "1", "alt+2", "2", "ctrl+q")
	m.Update(char("s")) // the save is running
	if m.dialog != dialogWait {
		t.Fatal("setup")
	}
	m.Update(ctrl('q'))
	if m.quitting && m.tabs[1].ed.Dirty() {
		t.Error("quits although the user was never asked about the second tab")
	}
}

func TestSaveAfterCancelledSaveAs(t *testing.T) {
	m, dir := files(t, "a.md")
	taken := filepath.Join(dir, "taken.md")
	os.WriteFile(taken, []byte("keep"), 0o644)
	press(t, m, "X")
	run(t, m, m.askName(""))
	m.input.SetValue(taken)
	press(t, m, "enter")
	if m.dialog != dialogSaveAs || m.inputErr == "" {
		t.Fatal("a taken name was accepted")
	}
	press(t, m, "esc", "ctrl+s")
	if m.ed.Dirty() || diskOrNone(filepath.Join(dir, "a.md")) != "Xtext of a.md\n" {
		t.Errorf("a.md cannot be saved any more: dialog %d, error %q", m.dialog, m.inputErr)
	}
}

func TestOpenSettingsThatAreOpenAsNewFile(t *testing.T) {
	store := &config.Store{Dir: t.TempDir()}
	f, err := fileio.Load(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	m := New(store, f)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("the command panics, which ends the program: %v", r)
		}
	}()
	run(t, m, m.openConfig())
}

func TestTypingAfterPasteIntoDialog(t *testing.T) {
	m, _ := files(t, "a.md")
	run(t, m, m.askName(""))
	m.input.SetValue("")
	m.Update(ctrl('v'))
	for _, s := range []string{"x", "y", "z"} {
		m.Update(char(s))
	}
	run(t, m, clipMsg{id: m.clipID, paste: true, text: "name"})
	if got := m.input.Value(); got != "namexyz" {
		t.Errorf("the field holds %q, want %q", got, "namexyz")
	}
}

func TestLinkMessageDuringDialog(t *testing.T) {
	m, dir := files(t, "a.md", "b.md")
	press(t, m, "1", "ctrl+e", "ctrl+q")
	if m.dialog != dialogUnsaved {
		t.Fatal("setup")
	}
	os.WriteFile(filepath.Join(dir, "c.md"), []byte("c"), 0o644)
	run(t, m, preview.OpenLinkMsg{URL: "c.md"})
	if m.dialog == dialogNone && m.then.quit {
		t.Error("the question is gone, but quitting is still planned")
	}
	press(t, m, "esc")
	if press(t, m, "ctrl+s") {
		t.Error("a plain save quits the program")
	}
}

// The same through held keys, with no unusual timing.
func TestLinkThenQuitWhileCopying(t *testing.T) {
	m, dir := files(t, "a.md")
	os.WriteFile(filepath.Join(dir, "c.md"), []byte("c"), 0o644)
	press(t, m, "ctrl+a")
	run(t, m, tea.PasteMsg{Content: "[c](c.md)"})
	press(t, m, "ctrl+e", "ctrl+e", "ctrl+a")
	m.Update(ctrl('c'))
	if !m.clipBusy {
		t.Fatal("setup")
	}
	for _, k := range []tea.KeyPressMsg{ctrl('e'), {Code: tea.KeyTab}, {Code: tea.KeyEnter}, ctrl('q')} {
		m.Update(k)
	}
	run(t, m, clipMsg{id: m.clipID})
	t.Logf("dialog %d, then %+v, tabs %d", m.dialog, m.then, len(m.tabs))
	if m.dialog == dialogNone && m.then.quit {
		t.Error("the question is gone, but quitting is still planned")
	}
}

func TestFailedSaveInReadingView(t *testing.T) {
	m, dir := files(t, "a.md")
	p := filepath.Join(dir, "a.md")
	os.Chmod(p, 0o444)
	defer os.Chmod(p, 0o644)
	press(t, m, "1", "ctrl+e", "r", "ctrl+s")
	if !m.reading || !m.ed.Dirty() {
		t.Fatal("setup")
	}
	if !strings.Contains(screen(m), "Not saved") {
		t.Error("nothing on the screen says that the save failed")
	}
}

func TestSettingsChangedElsewhere(t *testing.T) {
	store := &config.Store{Dir: t.TempDir()}
	m := New(store)
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	os.WriteFile(store.Path(), []byte(`{"text_width": 60}`), 0o644)
	run(t, m, m.change(func(c *config.Config) { c.LineNumbers = false }))
	if got, _ := store.Load(); got.TextWidth != 60 {
		t.Errorf("turning line numbers off reset text_width to %d", got.TextWidth)
	}
}

func TestTwoSettingsChangesInARow(t *testing.T) {
	store := &config.Store{Dir: t.TempDir()}
	m := New(store)
	first := m.change(func(c *config.Config) { c.LineNumbers = false })
	if m.change(func(c *config.Config) { c.LineNumbers = true }) != nil {
		t.Fatal("two writes at once, and nothing orders them")
	}
	run(t, m, first)
	if got, _ := store.Load(); got != m.config || !got.LineNumbers {
		t.Errorf("the file has %+v, the program %+v", got, m.config)
	}
}

func TestSaveAsFolder(t *testing.T) {
	m, dir := files(t, "a.md")
	run(t, m, m.askName(""))
	m.input.SetValue(dir + string(filepath.Separator))
	press(t, m, "enter")
	if _, err := os.Stat(filepath.Join(dir, ".md")); err == nil {
		t.Errorf("a folder as name created %q", m.file.Path)
	}
}

func TestSaveAsNameOpenInAnotherTab(t *testing.T) {
	m, dir := files(t, "a.md", "b.md")
	b := filepath.Join(dir, "b.md")
	os.Remove(b)
	press(t, m, "1")
	run(t, m, m.askName(""))
	m.input.SetValue(b)
	press(t, m, "enter")
	press(t, m, "alt+2", "2", "ctrl+s")
	if got := diskOrNone(b); strings.HasPrefix(got, "2") {
		t.Errorf("two tabs have b.md, and the second replaced the first one's text without a word: %q", got)
	}
}

func TestSameFileThroughJunction(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip()
	}
	m, dir := files(t, "a.md")
	link := filepath.Join(t.TempDir(), "j")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, dir).CombinedOutput(); err != nil {
		t.Skipf("%v %s", err, out)
	}
	defer os.Remove(link)
	run(t, m, m.load(filepath.Join(link, "a.md"), true))
	press(t, m, "2", "ctrl+s", "alt+1", "1", "ctrl+s")
	if got := diskOrNone(filepath.Join(dir, "a.md")); len(m.tabs) == 2 && !strings.Contains(got, "2") {
		t.Errorf("one file in two tabs; the text saved in the other one is gone: %q", got)
	}
}

func TestLateFolderMovesSelection(t *testing.T) {
	m, _ := files(t, "a.md")
	m.pick("Open", "", []item{{label: "n-o-t-e-s.md"}, {label: "x-n-o-t.md"}})
	for _, s := range []string{"n", "o", "t"} {
		press(t, m, s)
	}
	press(t, m, "down")
	p := &m.picker
	before := p.items[p.shown[p.sel]].label
	run(t, m, filesMsg{id: p.id, dir: `C:\x`, text: []string{"not.md", "nothing.md"}})
	if after := p.items[p.shown[p.sel]].label; after != before {
		t.Errorf("the selection went from %q to %q by itself", before, after)
	}
}

func TestStatsOfOtherTabs(t *testing.T) {
	m, _ := files(t, "a.md", "b.md")
	run(t, m, m.Init()())
	press(t, m, "alt+2")
	if strings.Contains(screen(m), "0 words") {
		t.Error("the second file from the command line shows 0 words and no line ends")
	}
}

func TestDiscardKeyTwice(t *testing.T) {
	m, _ := files(t, "a.md", "b.md")
	press(t, m, "1", "alt+2", "2", "ctrl+q")
	k := char("d")
	run(t, m, k)
	k.IsRepeat = true // the key is still down
	if run(t, m, k) {
		t.Error("holding D discards the changes of the next tab too")
	}
}

func TestHiddenTargets(t *testing.T) {
	m, _ := files(t, "a.md")
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 6})
	press(t, m, "ctrl+p")
	if label := m.picker.items[m.picker.shown[m.picker.sel]].label; !strings.Contains(screen(m), label) {
		t.Errorf("height 6: Enter would run %q, which is not on the screen", label)
	}
	press(t, m, "esc")

	press(t, m, "ctrl+r", "t", "e", "x", "t")
	run(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	press(t, m, "Z")
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 3})
	if !strings.Contains(screen(m), "Replace") {
		before := m.ed.Text()
		press(t, m, "enter")
		if m.ed.Text() != before {
			t.Error("height 3: Enter replaces text from a field that is not on the screen")
		}
	}
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 2})
	before := m.ed.Text()
	press(t, m, "q")
	if m.ed.Text() == before && !strings.Contains(screen(m), "Zq") {
		t.Error("height 2: typing goes to a find bar that is not on the screen")
	}

	press(t, m, "esc", "X")
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 6})
	press(t, m, "ctrl+w")
	if m.dialog == dialogUnsaved && !strings.Contains(screen(m), "Discard") {
		t.Errorf("height 6: D discards, but the screen does not say so:\n%s", screen(m))
	}
}

func TestManyHeadings(t *testing.T) {
	m, _ := files(t, "a.md")
	m.pick("Go to heading", "", nil)
	list := make([]preview.Heading, 1_000_000) // "# heading\n" fills 10 MB with these
	for i := range list {
		list[i] = preview.Heading{Level: 1, Text: "heading", Line: i}
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	msg := outlineItems(m.picker.id, m.doc, list, nil) // in a command
	start = time.Now()
	m.Update(msg)
	arrive := time.Since(start)
	runtime.GC()
	runtime.ReadMemStats(&after)
	start = time.Now()
	m.Update(char("h"))
	key := time.Since(start)
	t.Logf("arrival %v, key %v, %d MB kept", arrive, key, (after.HeapAlloc-before.HeapAlloc)>>20)
	if arrive > testspeed.Slower*100*time.Millisecond || key > testspeed.Slower*100*time.Millisecond {
		t.Error("the program freezes on many headings")
	}
}

func TestLongPasteIntoFind(t *testing.T) {
	m, _ := files(t, "a.md")
	press(t, m, "ctrl+f")
	start := time.Now()
	run(t, m, tea.PasteMsg{Content: strings.Repeat("abc ", 256<<10)})
	paste := time.Since(start)
	start = time.Now()
	m.View()
	view := time.Since(start)
	start = time.Now()
	press(t, m, "x")
	t.Logf("1 MB line: paste %v, view %v, key %v", paste, view, time.Since(start))
	if view > testspeed.Slower*100*time.Millisecond || paste > testspeed.Slower*500*time.Millisecond {
		t.Error("the program freezes")
	}
}

func TestSettingsErrorEndsWait(t *testing.T) {
	file := filepath.Join(t.TempDir(), "not-a-folder")
	os.WriteFile(file, nil, 0o644)
	m := New(&config.Store{Dir: file})
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	run(t, m, m.openConfig())
	if m.dialog != dialogNone {
		t.Error("the wait dialog stays")
	}
}

// These are expected to pass: cases that looked risky and are fine.
func TestLooksFine(t *testing.T) {
	// A save that ends after its tab lost focus, with a question open elsewhere.
	m, dir := files(t, "a.md", "b.md")
	press(t, m, "1")
	save := m.save()
	press(t, m, "alt+2", "2", "ctrl+w")
	run(t, m, save())
	if m.dialog != dialogUnsaved || m.tab != m.tabs[1] || m.tabs[0].ed.Dirty() || diskOrNone(filepath.Join(dir, "a.md")) != "1text of a.md\n" {
		t.Error("save during a question")
	}
	press(t, m, "esc")

	// A failed save while quitting keeps everything.
	m, _ = files(t, "a.md")
	press(t, m, "1")
	m.save()
	press(t, m, "ctrl+q")
	if m.dialog != dialogWait {
		t.Error("no wait for the running save")
	}
	if run(t, m, savedMsg{doc: m.doc, path: m.file.Path, version: m.savingV, err: errors.New("disk full")}) || !m.ed.Dirty() || m.dialog != dialogNone {
		t.Error("failed save while quitting")
	}

	// A load that was given up must not open later.
	m, dir = files(t, "a.md", "b.md")
	load := m.load(filepath.Join(dir, "c.md"), false)
	press(t, m, "esc", "x")
	run(t, m, load())
	if len(m.tabs) != 2 || m.ed.Text() != "xtext of a.md\n" {
		t.Error("late load")
	}
}

// A held or doubled Ctrl+Q while a save runs.
func TestDoubleQuitCutsSave(t *testing.T) {
	m, _ := files(t, "a.md")
	press(t, m, "1")
	m.Update(ctrl('s'))
	m.Update(ctrl('q'))
	m.Update(ctrl('q'))
	if m.quitting && m.ed.Dirty() {
		t.Error("the second Ctrl+Q quits before the save is known to be done")
	}
}

func TestSearchStartAfterTabChange(t *testing.T) {
	m, dir := files(t, "a.md")
	os.WriteFile(filepath.Join(dir, "long.md"), []byte(strings.Repeat("word\n", 100)), 0o644)
	run(t, m, m.load(filepath.Join(dir, "long.md"), true))
	m.ed.GoTo(80)
	press(t, m, "alt+1", "ctrl+f", "alt+2")
	press(t, m, "w")
	if got := m.ed.Position().Line; got != 80 {
		t.Errorf("tab change: found line %d, want 80", got)
	}

	press(t, m, "esc")
	m.ed.GoTo(10)
	press(t, m, "ctrl+f")
	run(t, m, tea.MouseClickMsg{X: 20, Y: 5, Button: tea.MouseLeft}) // into the text
	run(t, m, tea.MouseReleaseMsg{X: 20, Y: 5, Button: tea.MouseLeft})
	m.ed.GoTo(50)
	run(t, m, tea.MouseClickMsg{X: 15, Y: m.height - 2, Button: tea.MouseLeft}) // back into the field
	if m.find.active() == nil {
		t.Fatal("setup")
	}
	press(t, m, "o")
	if got := m.ed.Position().Line; got != 50 {
		t.Errorf("click into the field: found line %d, want 50", got)
	}
}

func TestReleaseDuringDialog(t *testing.T) {
	m, _ := files(t, "a.md")
	run(t, m, tea.MouseClickMsg{X: 10, Y: 3, Button: tea.MouseLeft})
	press(t, m, "ctrl+p")
	run(t, m, tea.MouseReleaseMsg{X: 10, Y: 3, Button: tea.MouseLeft})
	press(t, m, "esc")
	run(t, m, tea.MouseClickMsg{X: 51, Y: 0, Button: tea.MouseLeft})
	if m.mode != modePreview {
		t.Error("the next click on Preview is lost")
	}
}

func TestSettingsErrorIsTemporary(t *testing.T) {
	store := &config.Store{Dir: t.TempDir()}
	os.WriteFile(store.Path(), []byte("{"), 0o644)
	m := New(store)
	timers := 0
	m.later = func(time.Duration, tea.Msg) tea.Cmd { timers++; return nil }
	run(t, m, tea.WindowSizeMsg{Width: 100, Height: 24})
	run(t, m, m.Init()())
	if timers == 0 && !strings.Contains(screen(m), "Ctrl+G") {
		t.Error("the message never goes away and hides the help key")
	}
}

func TestSecondSaveReplacesQuestion(t *testing.T) {
	m, _ := files(t, "a.md", "b.md")
	press(t, m, "alt+2", "2", "alt+1", "1")
	save := m.save()
	press(t, m, "x")
	m.Update(ctrl('s')) // again
	m.Update(ctrl('q'))
	if m.dialog != dialogUnsaved || m.tab != m.tabs[1] {
		t.Fatal("setup")
	}
	m.Update(save())
	if m.dialog == dialogWait {
		t.Error("the question about b.md is replaced by the wait dialog")
	}
}

func TestColonInName(t *testing.T) {
	m := newModel(&fileio.File{})
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	dir := t.TempDir()
	press(t, m, "h", "ctrl+s")
	m.input.SetValue(filepath.Join(dir, "Meeting 10:30"))
	press(t, m, "enter")
	list, _ := os.ReadDir(dir)
	for _, e := range list {
		i, _ := e.Info()
		t.Logf("%q, %d bytes", e.Name(), i.Size())
	}
	if m.ed.Dirty() && len(list) > 0 {
		t.Error("a failed first save left a file behind")
	}
	if !m.ed.Dirty() && len(list) > 0 {
		if i, _ := list[0].Info(); i.Size() == 0 {
			t.Error("the text went into a hidden stream; the visible file is empty")
		}
	}
}

// The way out of a save that never ends asks about the other tabs first.
func TestForcedQuitStillAsks(t *testing.T) {
	m, _ := files(t, "a.md", "b.md")
	press(t, m, "1", "alt+2", "2", "ctrl+q")
	m.Update(char("s")) // this save never ends
	run(t, m, slowMsg(m.waitID))
	if press(t, m, "ctrl+q") || m.dialog != dialogUnsaved || m.tab != m.tabs[1] {
		t.Fatal("did not ask about the second tab")
	}
	if !press(t, m, "d") {
		t.Fatal("no way out")
	}
}

func TestAnswersFitTheScreen(t *testing.T) {
	for h := 1; h < 12; h++ {
		m, _ := files(t, "a.md")
		press(t, m, "1", "ctrl+q")
		run(t, m, tea.WindowSizeMsg{Width: 40, Height: h})
		if s := strings.ToLower(screen(m)); !strings.Contains(s, "discard") || !strings.Contains(s, "save") || !strings.Contains(s, "esc") {
			t.Errorf("height %d hides the answers:\n%s", h, s)
		}
		run(t, m, tea.WindowSizeMsg{Width: 10, Height: h})
		if press(t, m, "d") {
			t.Errorf("an answer that cannot be read was taken at height %d", h)
		}
		press(t, m, "esc", "ctrl+p")
		run(t, m, tea.WindowSizeMsg{Width: 40, Height: h})
		first := m.picker.items[0].label
		if shown := strings.Contains(screen(m), first[:20]); shown != (m.pickerRows() > 0) {
			t.Errorf("height %d: first command shown: %v", h, shown)
		}
		if m.pickerRows() > 0 { // a click must hit the row it is on
			box, _, _ := m.dialogBox()
			x, y := m.dialogAt(box)
			for i, l := range strings.Split(screen(m), "\n") {
				if strings.Contains(l, first[:20]) {
					run(t, m, tea.MouseClickMsg{X: x + 6, Y: i, Button: tea.MouseLeft})
				}
			}
			if m.dialog != dialogNone || m.mode != modePreview {
				t.Errorf("height %d: the click missed (box at %d)", h, y)
			}
		}
	}
}
