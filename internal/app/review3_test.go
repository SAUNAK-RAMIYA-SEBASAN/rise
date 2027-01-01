package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/recovery"
)

// A question that ends without an answer must not leave its plan behind: a
// later "Save as" would then quit the program.
func laterSaveAs(t *testing.T, m *Model) {
	t.Helper()
	if m.then != (after{}) || m.dialog != dialogNone {
		t.Fatalf("plan %+v, dialog %v", m.then, m.dialog)
	}
	press(t, m, "ctrl+n", "x", "ctrl+s")
	m.input.SetValue(filepath.Join(t.TempDir(), "new.md"))
	if press(t, m, "enter") || m.dialog != dialogNone {
		t.Fatal("a later save quits or asks")
	}
}

func TestPlanEndsWithSettings(t *testing.T) {
	m := New(&config.Store{Dir: t.TempDir()})
	m.later = func(time.Duration, tea.Msg) tea.Cmd { return nil }
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	run(t, m, m.openConfig())
	write := m.change(func(c *config.Config) { c.LineNumbers = false }) // still being written
	press(t, m, " ", "ctrl+q")
	m.lastKey = ""
	press(t, m, "s")
	if !strings.Contains(m.notice.text, "Settings are being written") {
		t.Fatalf("notice %q", m.notice.text)
	}
	run(t, m, write)
	laterSaveAs(t, m)
}

func TestSaveWhenFileIsBack(t *testing.T) {
	m, p := open(t, "base")
	os.Remove(p)
	check(t, m)
	press(t, m, "ctrl+q")
	outside(t, p, "base")
	check(t, m)
	if !press(t, m, "s") {
		t.Fatal("nothing is unsaved any more, but it did not quit")
	}
}

func TestAutoSaveOfDeletedFileWhileQuitting(t *testing.T) {
	m, p := open(t, "base")
	m.config.AutoSave = true
	press(t, m, "1")
	save := m.autoSave(autoSaveMsg{m.doc, m.ed.Version()})
	os.Remove(p)
	press(t, m, "ctrl+q")
	run(t, m, save)
	if m.dialog != dialogUnsaved || m.quitting {
		t.Fatalf("dialog %v, quitting %v", m.dialog, m.quitting)
	}
	press(t, m, "esc")
	laterSaveAs(t, m)
}

func TestFolderTakesTheName(t *testing.T) {
	m, p := open(t, "base")
	os.Remove(p)
	check(t, m)
	os.Mkdir(p, 0o755)
	press(t, m, "1")
	cmd := m.save()
	for n := 0; cmd != nil; n++ {
		if n > 5 {
			t.Fatal("it saves again and again")
		}
		msg, ok := cmd().(savedMsg)
		if !ok {
			break
		}
		cmd = m.saved(msg)
	}
	if m.saving || !strings.Contains(m.notice.text, "Not saved") || !m.unsaved() {
		t.Fatalf("saving %v, notice %q", m.saving, m.notice.text)
	}
}

func TestFinishWithoutFolder(t *testing.T) {
	m, _ := open(t, "base")
	m.Protect("")
	press(t, m, "1")
	if m.Finish() != 0 {
		t.Fatal("says it kept text, but there is no place for it")
	}
}

func TestRestoredTextIsNotAutoSaved(t *testing.T) {
	root := t.TempDir()
	m, p := open(t, "base")
	m.Protect(root)
	press(t, m, "1")
	m.Finish()
	f, _ := fileio.Load(p)
	m = newModel(f)
	m.config.AutoSave = true
	m.Protect(root)
	defer m.Finish()
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	press(t, m, "r")
	run(t, m, autoSaveMsg{m.doc, m.ed.Version()})
	if !m.ed.Dirty() || disk(t, p) != "base" {
		t.Fatalf("the file now holds %q", disk(t, p))
	}
	press(t, m, "ctrl+s", "2")
	if !m.mayAutoSave(m.tab) {
		t.Fatal("still no auto-save after the user saved")
	}
}

func TestDiscardedCopyIsNotOffered(t *testing.T) {
	root := t.TempDir()
	m, _ := files(t, "a.md", "b.md")
	m.Protect(root)
	press(t, m, "1")
	backupNow(t, m)
	m.leave(after{close: m.tab})
	m.lastKey = ""
	m.Update(char("d")) // its command, which deletes the copy, never runs
	m.Update(ctrl('q'))
	m.Finish()
	found := recovery.Find(root)
	defer found.Release()
	if !m.quitting || len(found.Copies) != 0 {
		t.Fatalf("quitting %v, %d copies", m.quitting, len(found.Copies))
	}
}

// A backup that is still running must not replace what Finish writes.
func TestLateBackup(t *testing.T) {
	for round := range 20 {
		root := t.TempDir()
		m, _ := files(t, "a.md", "b.md", "c.md", "d.md")
		m.Protect(root)
		press(t, m, "alt+1", "1", "alt+2", "1", "alt+3", "1", "alt+4", "1")
		cmd := m.backup(func(*tab) bool { return true })
		done := make(chan bool)
		go func() { cmd(); close(done) }()
		time.Sleep(time.Duration(round%10) * time.Millisecond)
		for _, x := range m.tabs {
			x.ed.Insert("NEWER")
		}
		m.tabs[0].dropped, m.quitting = true, true
		m.Finish()
		<-done
		found := recovery.Find(root)
		if len(found.Copies) != 3 {
			t.Fatalf("%d copies", len(found.Copies))
		}
		for _, c := range found.Copies {
			if text, err := c.Text(); err != nil || filepath.Base(c.Path) == "a.md" || !strings.Contains(text, "NEWER") {
				t.Fatalf("%s: %q, %v", c.Path, text, err)
			}
		}
		found.Release()
	}
}

// O in a conflict, after the other program has put the original text back.
func TestOverwriteWhenOriginalIsBack(t *testing.T) {
	m, p := open(t, "base")
	press(t, m, "1")
	outside(t, p, "theirs")
	check(t, m)
	press(t, m, "ctrl+s")
	if m.dialog != dialogConflict {
		t.Fatalf("dialog %v", m.dialog)
	}
	outside(t, p, "base")
	press(t, m, "o")
	if disk(t, p) != "1base" || m.unsaved() {
		t.Fatalf("the file holds %q, notice %q", disk(t, p), m.notice.text)
	}
}

func TestNothingRestoredKeepsAutoSave(t *testing.T) {
	root := t.TempDir()
	m, p := open(t, "base")
	m.Protect(root)
	press(t, m, "1")
	m.Finish()
	outside(t, p, "1base")
	f, _ := fileio.Load(p)
	m = newModel(f)
	m.config.AutoSave = true
	m.Protect(root)
	defer m.Finish()
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	press(t, m, "r", "2")
	if !m.mayAutoSave(m.tab) {
		t.Fatal("auto-save is off, though nothing was restored")
	}
}
