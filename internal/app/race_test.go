package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
)

// These tests deliver background results late, the way a slow disk or a busy
// clipboard would.

func disk(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestQuitWaitsForRunningSave(t *testing.T) {
	m, p := open(t, "a")
	press(t, m, "1")
	save := m.save()
	if press(t, m, "ctrl+q") || m.dialog != dialogWait {
		t.Fatal("did not wait for the save")
	}
	// Typing must neither be lost silently nor answer a question.
	press(t, m, "d", "s", "x")
	if m.ed.Text() != "1a" || m.dialog != dialogWait {
		t.Fatalf("typing got through: %q", m.ed.Text())
	}
	if !run(t, m, save()) {
		t.Fatal("did not quit after the save")
	}
	if got := disk(t, p); got != "1a" {
		t.Fatalf("saved %q", got)
	}
}

func TestDiscardWaitsForRunningSave(t *testing.T) {
	m, p := open(t, "a")
	press(t, m, "1")
	save := m.save()
	if press(t, m, "2", "ctrl+q", "d") {
		t.Fatal("quit during a save")
	}
	if !run(t, m, save()) || disk(t, p) != "1a" {
		t.Fatal("did not finish the save and then quit")
	}
}

func TestEscapeCancelsDiscard(t *testing.T) {
	m, p := open(t, "a")
	press(t, m, "1")
	save := m.save()
	press(t, m, "2", "ctrl+q", "d", "esc", "3", "ctrl+s")
	if run(t, m, save()) {
		t.Fatal("quit after it was cancelled")
	}
	if got := disk(t, p); got != "123a" || m.ed.Dirty() {
		t.Fatalf("saved %q", got)
	}
}

func TestSaveNewerTextThenQuit(t *testing.T) {
	m, p := open(t, "a")
	press(t, m, "1")
	save := m.save()
	press(t, m, "2", "ctrl+q", "s")
	if !run(t, m, save()) || disk(t, p) != "12a" {
		t.Fatalf("saved %q", disk(t, p))
	}
}

func TestStuckSaveCanBeAbandoned(t *testing.T) {
	m, _ := open(t, "a")
	press(t, m, "1")
	m.save()
	press(t, m, "ctrl+q")
	run(t, m, slowMsg(m.waitID))
	if !press(t, m, "ctrl+q") {
		t.Fatal("no way out of a save that never ends")
	}
}

func TestLoadingBlocksEditing(t *testing.T) {
	m, p := open(t, "a")
	other := filepath.Join(filepath.Dir(p), "b.md")
	os.WriteFile(other, []byte("B"), 0o644)
	load := m.load(other, true)
	press(t, m, "Z", "ctrl+s")
	if m.ed.Text() != "a" || m.dialog != dialogWait {
		t.Fatal("editable while another file is opening")
	}
	press(t, m, "esc", "Z")
	run(t, m, load())
	if m.ed.Text() != "Za" || m.file.Path != p {
		t.Fatal("a cancelled load replaced the text")
	}
}

func TestNewFileNameTakenMeanwhile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.md")
	f, _ := fileio.Load(p)
	m := newModel(f)
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	os.WriteFile(p, []byte("theirs"), 0o644)
	press(t, m, "x", "ctrl+s")
	if m.dialog != dialogNone || !strings.Contains(screen(m), "Not saved") {
		t.Fatal("a question appeared by itself, or no notice")
	}
	press(t, m, "ctrl+s")
	if m.dialog != dialogSaveAs || disk(t, p) != "theirs" {
		t.Fatal("no way to choose another name, or it was overwritten")
	}
}

func TestHeldKeysDoNotAnswerDialogs(t *testing.T) {
	m, _ := open(t, "")
	m.useClipboard(true, func() clipMsg { return clipMsg{} })
	press(t, m, "ctrl+q", "d")
	if run(t, m, clipMsg{id: m.clipID, paste: true, text: "P"}) || m.dialog != dialogUnsaved || m.ed.Text() != "P" {
		t.Fatal("an unseen question was answered")
	}
}

func TestClipboardTimeouts(t *testing.T) {
	m, _ := open(t, "")
	m.clip = "cut text"
	m.useClipboard(false, func() clipMsg { return clipMsg{} })
	press(t, m, "ctrl+v", "ctrl+v", "ctrl+v", "Q")
	run(t, m, clipTimeoutMsg(m.clipID))
	if m.clipBusy || m.ed.Text() != "Q" {
		t.Fatal("still waiting for a dead clipboard")
	}
	m.useClipboard(true, func() clipMsg { return clipMsg{} })
	run(t, m, clipMsg{id: m.clipID, paste: true, text: "old", seq: m.clipSeq})
	if got := m.ed.Text(); got != "Qcut text" {
		t.Fatalf("%q", got)
	}
}

func TestEnterWaitsForPasteInSaveAs(t *testing.T) {
	m, _ := open(t, "x")
	dir := t.TempDir()
	m.askName("")
	m.input.SetValue(filepath.Join(dir, "n"))
	m.input.CursorEnd()
	m.useClipboard(true, func() clipMsg { return clipMsg{} })
	press(t, m, "enter")
	run(t, m, clipMsg{id: m.clipID, paste: true, text: "ame"})
	if disk(t, filepath.Join(dir, "name.md")) != "x" {
		t.Fatal("saved under the wrong name")
	}
}

func TestSecondSaveDuringSave(t *testing.T) {
	m, p := open(t, "a")
	press(t, m, "1")
	save := m.save()
	press(t, m, "2", "ctrl+s")
	run(t, m, save())
	if got := disk(t, p); got != "12a" || m.ed.Dirty() {
		t.Fatalf("saved %q, dirty %v", got, m.ed.Dirty())
	}
}

func TestFailedSaveKeepsQuestionWorking(t *testing.T) {
	m, _ := open(t, "a")
	press(t, m, "1")
	m.save()
	press(t, m, "2", "ctrl+q")
	run(t, m, savedMsg{doc: m.doc, version: m.savingV, err: errors.New("disk full")})
	if m.dialog != dialogUnsaved || !press(t, m, "d") {
		t.Fatal("Discard did nothing")
	}
}

func TestDiscardKeepsTextIfLinkCannotOpen(t *testing.T) {
	m, p := open(t, "a")
	bad := filepath.Join(filepath.Dir(p), "bad.md")
	os.WriteFile(bad, []byte{'a', 0xff}, 0o644)
	press(t, m, "1")
	run(t, m, m.openLink("bad.md"))
	if m.ed.Text() != "1a" || m.file.Path != p || !strings.Contains(screen(m), "Not opened") {
		t.Fatalf("left with %q in %q", m.ed.Text(), m.file.Path)
	}
}

func TestKeysDoNotOvertakePaste(t *testing.T) {
	m, p := open(t, "")
	m.useClipboard(true, func() clipMsg { return clipMsg{} })
	press(t, m, "Q", "ctrl+s", "ctrl+e")
	if m.ed.Text() != "" || m.mode != modeEdit {
		t.Fatal("input was not held back")
	}
	run(t, m, clipMsg{id: m.clipID, paste: true, text: "PASTE"})
	if got := disk(t, p); got != "PASTEQ" || m.mode != modePreview {
		t.Fatalf("saved %q, mode %d", got, m.mode)
	}
}

func TestDeadClipboardReleasesKeys(t *testing.T) {
	m, _ := open(t, "")
	m.useClipboard(true, func() clipMsg { return clipMsg{} })
	press(t, m, "Q")
	run(t, m, clipTimeoutMsg(m.clipID))
	run(t, m, clipMsg{id: m.clipID, paste: true, text: "late"})
	if m.ed.Text() != "Q" {
		t.Fatalf("%q", m.ed.Text())
	}
}

func TestPasteAfterFailedCopy(t *testing.T) {
	m, _ := open(t, "")
	paste := func(seq uint32) string {
		m.ed.Insert("|")
		m.useClipboard(true, func() clipMsg { return clipMsg{} })
		run(t, m, clipMsg{id: m.clipID, paste: true, text: "system", seq: seq})
		return m.ed.Text()
	}
	m.clip = "mine"
	m.useClipboard(false, func() clipMsg { return clipMsg{} })
	run(t, m, clipMsg{id: m.clipID, err: errors.New("busy"), seq: 7})
	if got := paste(7); got != "|mine" {
		t.Fatalf("%q", got)
	}
	// Another program has copied something since.
	if got := paste(8); got != "|mine|system" {
		t.Fatalf("%q", got)
	}
	m.useClipboard(true, func() clipMsg { return clipMsg{} })
	run(t, m, clipMsg{id: m.clipID, paste: true, err: platform.ErrUnsupported})
	if got := m.ed.Text(); got != "|mine|systemmine" {
		t.Fatalf("%q", got)
	}
}

func TestPastedTextCanBeReopened(t *testing.T) {
	m, p := open(t, "")
	run(t, m, tea.PasteMsg{Content: "a\x00b"})
	m.useClipboard(true, func() clipMsg { return clipMsg{} })
	run(t, m, clipMsg{id: m.clipID, paste: true, text: "\xed\xa0\xbd"})
	press(t, m, "ctrl+s")
	if got := disk(t, p); got != "ab\ufffd" || m.ed.Dirty() {
		t.Fatalf("saved %q", got)
	}
}

func TestSaveAsCannotDisguiseName(t *testing.T) {
	m, _ := open(t, "")
	m.file.Path, m.file.Exists = "a\u202egnp.md", false
	m.askName("")
	run(t, m, tea.PasteMsg{Content: "\u2066x\ufeff"})
	if strings.ContainsAny(m.View().Content, "\u202e\u2066\ufeff") || m.input.Value() != "agnp.mdx" {
		t.Fatalf("%q", m.input.Value())
	}
}

func TestFailedRenderIsNotRepeated(t *testing.T) {
	m, _ := open(t, "a")
	m.mode = modePreview
	m.render()
	id := m.renderID
	run(t, m, renderedMsg{tab: m.doc, id: id, err: errors.New("bug")})
	if m.renderID != id {
		t.Fatal("the same render started again")
	}
	press(t, m, "ctrl+e", "x", "ctrl+e")
	if m.renderID == id || !m.rendered {
		t.Fatal("no new try after an edit")
	}
}
