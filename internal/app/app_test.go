package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
)

// newModel returns a model whose timers never fire, so tests do not wait.
func newModel(files ...*fileio.File) *Model {
	m := New(&config.Store{}, files...)
	for _, t := range m.tabs {
		t.mode = modeEdit // most tests type at once
	}
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	clock := time.Now()
	m.now = func() time.Time { clock = clock.Add(time.Second); return clock } // nobody types fast here
	return m
}

// run feeds msg to m, then every message its commands produce.
func run(t *testing.T, m *Model, msg tea.Msg) (quit bool) {
	t.Helper()
	queue := []tea.Msg{msg}
	for n := 0; len(queue) > 0; n++ {
		if n > 200 {
			t.Fatal("messages never settle")
		}
		msg, queue = queue[0], queue[1:]
		switch msg := msg.(type) {
		case nil:
			continue
		case tea.Cmd:
			if msg != nil {
				queue = append(queue, msg())
			}
			continue
		case tea.QuitMsg:
			return true
		case tea.BatchMsg:
			for _, c := range msg {
				if c != nil {
					queue = append(queue, c())
				}
			}
			continue
		}
		_, cmd := m.Update(msg)
		if cmd != nil {
			queue = append(queue, cmd())
		}
	}
	return false
}

func press(t *testing.T, m *Model, names ...string) (quit bool) {
	t.Helper()
	for _, n := range names {
		var k tea.KeyPressMsg
		switch {
		case strings.HasPrefix(n, "ctrl+"):
			k = tea.KeyPressMsg{Code: rune(n[5]), Mod: tea.ModCtrl}
			switch n {
			case "ctrl+pgup":
				k.Code = tea.KeyPgUp
			case "ctrl+pgdown":
				k.Code = tea.KeyPgDown
			}
		case strings.HasPrefix(n, "alt+"):
			k = tea.KeyPressMsg{Code: rune(n[4]), Mod: tea.ModAlt}
		case n == "down":
			k = tea.KeyPressMsg{Code: tea.KeyDown}
		case n == "up":
			k = tea.KeyPressMsg{Code: tea.KeyUp}
		case n == "enter":
			k = tea.KeyPressMsg{Code: tea.KeyEnter}
		case n == "esc":
			k = tea.KeyPressMsg{Code: tea.KeyEscape}
		case n == "f1":
			k = tea.KeyPressMsg{Code: tea.KeyF1}
		default:
			k = tea.KeyPressMsg{Code: []rune(n)[0], Text: n}
		}
		quit = run(t, m, k)
	}
	return quit
}

func open(t *testing.T, text string) (*Model, string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.md")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := fileio.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(f)
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m, p
}

func screen(m *Model) string { return ansi.Strip(m.View().Content) }

func TestScreenAlwaysFits(t *testing.T) {
	m, _ := open(t, "# Title\n\n漢字 text "+strings.Repeat("word ", 60)+"\n\n- [ ] a\n")
	for _, d := range []dialog{dialogNone, dialogHelp, dialogUnsaved, dialogSaveAs, dialogWait} {
		for _, md := range []mode{modeEdit, modePreview} {
			for _, w := range []int{1, 2, 5, 11, 17, 18, 19, 40, 80, 200} {
				for _, h := range []int{1, 2, 3, 4, 10, 50} {
					m.dialog, m.mode = d, md
					run(t, m, tea.WindowSizeMsg{Width: w, Height: h})
					lines := strings.Split(m.View().Content, "\n")
					if len(lines) != h {
						t.Fatalf("dialog %d mode %d %dx%d: %d lines", d, md, w, h, len(lines))
					}
					for i, l := range lines {
						if got := lipgloss.Width(l); got > w || d == dialogNone && got != w {
							t.Fatalf("dialog %d mode %d %dx%d: line %d is %d wide: %q", d, md, w, h, i, got, l)
						}
					}
				}
			}
		}
	}
}

func TestToggleIsCentered(t *testing.T) {
	m, _ := open(t, "x")
	for _, w := range []int{40, 80, 200} {
		run(t, m, tea.WindowSizeMsg{Width: w, Height: 10})
		top, _, _ := strings.Cut(screen(m), "\n")
		before, _, ok := strings.Cut(top, "[ Edit | Preview ]")
		if !ok {
			t.Fatalf("no toggle in %q", top)
		}
		if got := lipgloss.Width(before); got != (w-18)/2 {
			t.Errorf("width %d: toggle starts at %d", w, got)
		}
	}
}

func TestEditSaveToggleQuit(t *testing.T) {
	m, p := open(t, "one\r\ntwo\r\n")
	press(t, m, "X")
	if !strings.Contains(screen(m), "● a.md") {
		t.Fatal("unsaved mark missing")
	}
	press(t, m, "ctrl+q")
	if m.dialog != dialogUnsaved {
		t.Fatal("quit did not ask")
	}
	press(t, m, "esc", "ctrl+e")
	if m.mode != modePreview || !strings.Contains(screen(m), "Xone") {
		t.Fatalf("preview is wrong:\n%s", screen(m))
	}
	press(t, m, "ctrl+s")
	if got, _ := os.ReadFile(p); string(got) != "Xone\r\ntwo\r\n" {
		t.Fatalf("saved %q", got)
	}
	if !press(t, m, "ctrl+q") {
		t.Fatal("did not quit after saving")
	}
}

func TestQuitSavesFirst(t *testing.T) {
	m, p := open(t, "a")
	press(t, m, "b", "ctrl+q")
	if !press(t, m, "s") {
		t.Fatal("did not quit")
	}
	if got, _ := os.ReadFile(p); string(got) != "ba" {
		t.Fatalf("saved %q", got)
	}
}

func TestFailedSaveDoesNotQuit(t *testing.T) {
	m, p := open(t, "a")
	os.Chmod(p, 0o444)
	defer os.Chmod(p, 0o644)
	press(t, m, "b", "ctrl+q")
	if press(t, m, "s") {
		t.Fatal("quit and lost the text")
	}
	if !m.ed.Dirty() || !strings.Contains(screen(m), "Not saved") {
		t.Fatal("failure was not shown")
	}
	if m.then != (after{}) {
		t.Fatal("a later save would quit by surprise")
	}
}

func TestEditDuringSaveStaysDirty(t *testing.T) {
	m, _ := open(t, "a")
	press(t, m, "b")
	save := m.save()
	press(t, m, "c")
	run(t, m, save())
	if !m.ed.Dirty() {
		t.Fatal("an edit made during the save was marked as saved")
	}
}

func TestUntitledAsksForName(t *testing.T) {
	m := newModel(&fileio.File{})
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	press(t, m, "h", "ctrl+s")
	if m.dialog != dialogSaveAs {
		t.Fatal("no name prompt")
	}
	taken := filepath.Join(t.TempDir(), "taken.md")
	os.WriteFile(taken, []byte("keep"), 0o644)
	m.input.SetValue(taken)
	press(t, m, "enter")
	if m.dialog != dialogSaveAs || m.inputErr == "" || m.input.Value() != taken {
		t.Fatal("a taken name was accepted")
	}
	if got, _ := os.ReadFile(taken); string(got) != "keep" {
		t.Fatal("overwrote another file")
	}
	free := strings.TrimSuffix(taken, "taken.md") + "free"
	m.input.SetValue(free)
	press(t, m, "enter")
	if got, _ := os.ReadFile(free + ".md"); string(got) != "h" {
		t.Fatalf("saved %q", got)
	}
}

func TestQuestionMark(t *testing.T) {
	m, _ := open(t, "")
	press(t, m, "?")
	if m.dialog != dialogNone || m.ed.Text() != "?" {
		t.Fatal("? must type a character in Edit")
	}
	for _, k := range []string{"f1", "ctrl+g"} {
		press(t, m, k)
		if !strings.Contains(screen(m), "Keyboard shortcuts") {
			t.Fatalf("%s does not open help", k)
		}
		press(t, m, "esc")
	}
	press(t, m, "esc", "ctrl+e", "?")
	if m.dialog != dialogHelp {
		t.Fatal("? does not open help in Preview")
	}
}

func TestMouseOnBars(t *testing.T) {
	m, _ := open(t, "x")
	click := func(x, y int) { run(t, m, tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}) }
	click(41, 0)
	if m.mode != modePreview {
		t.Fatal("clicking Preview did nothing")
	}
	click(33, 0)
	if m.mode != modeEdit {
		t.Fatal("clicking Edit did nothing")
	}
	click(78, 23)
	if m.dialog != dialogHelp {
		t.Fatal("clicking ? did nothing")
	}
}

func TestOpenLocalLink(t *testing.T) {
	m, p := open(t, "[b](b.md)")
	os.WriteFile(filepath.Join(filepath.Dir(p), "b.md"), []byte("second"), 0o644)
	press(t, m, "Z")
	run(t, m, m.openLink("b.md"))
	if m.tabs[0].ed.Text() != "Z[b](b.md)" || len(m.tabs) != 2 {
		t.Fatal("unsaved text was lost")
	}
	if m.ed.Text() != "second" || filepath.Base(m.file.Path) != "b.md" {
		t.Fatalf("opened %q", m.ed.Text())
	}
	run(t, m, m.openLink("calc.exe"))
	if !strings.Contains(screen(m), "not opened") {
		t.Fatal("unsafe link was not refused")
	}
}

func TestToggleKeepsPlace(t *testing.T) {
	m, _ := open(t, strings.Repeat("para\n\n", 300))
	m.ed.ScrollToLine(200)
	press(t, m, "ctrl+e")
	if got := m.pv.TopLine(); got < 198 || got > 200 {
		t.Fatalf("preview is at line %d", got)
	}
	press(t, m, "ctrl+e")
	if got := m.ed.TopLine(); got != 200 {
		t.Fatalf("editor moved to line %d", got)
	}
}

func TestHostileFileName(t *testing.T) {
	m, _ := open(t, "x")
	m.file.Path = "a\x1b]0;x\x07\n.md"
	v := m.View()
	if strings.Contains(v.WindowTitle, "\x1b") || strings.Contains(v.Content, "\x1b]") || strings.Contains(v.Content, "\x07") {
		t.Fatal("control characters from the name reached the screen")
	}
}

func TestMeasure(t *testing.T) {
	got := measure("Hello, wörld! - 漢 x\r\n2nd\n")
	if got.words != 5 || got.crlf != 1 || got.lf != 1 || got.ending() != "Mixed" {
		t.Fatalf("%+v", got)
	}
}
