package app

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/config"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/recovery"
)

// outside changes a file the way another program would.
func outside(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(time.Duration(outsideCount.Add(1)) * time.Second) // file times can be coarse
	os.Chtimes(path, at, at)
}

var outsideCount atomic.Int64

func check(t *testing.T, m *Model) { t.Helper(); run(t, m, checkTickMsg{}) }

func TestCleanFileFollowsDisk(t *testing.T) {
	m, p := open(t, "one\ntwo\n")
	outside(t, p, "one\nTWO\n")
	check(t, m)
	if m.ed.Text() != "one\nTWO\n" || m.unsaved() || !strings.Contains(screen(m), "changed by another program") {
		t.Fatalf("%q", m.ed.Text())
	}
	press(t, m, "ctrl+z")
	if m.ed.Text() != "one\ntwo\n" || !m.ed.Dirty() {
		t.Fatal("the reload cannot be undone")
	}
	press(t, m, "ctrl+s")
	if disk(t, p) != "one\ntwo\n" {
		t.Fatal("cannot save after undoing the reload")
	}
}

func TestConflict(t *testing.T) {
	for _, noticed := range []bool{true, false} { // by the check, or only by the save
		start := func() (*Model, string) {
			m, p := open(t, "base")
			press(t, m, "1")
			outside(t, p, "theirs")
			if noticed {
				check(t, m)
				if !strings.Contains(screen(m), "Changed on disk") {
					t.Fatal("no mark")
				}
			} else {
				press(t, m, "ctrl+s")
			}
			if m.dialog != dialogNone || m.ed.Text() != "1base" || disk(t, p) != "theirs" {
				t.Fatal("something was replaced, or a question opened by itself")
			}
			press(t, m, "ctrl+s")
			if m.dialog != dialogConflict {
				t.Fatal("no question")
			}
			return m, p
		}
		m, p := start()
		press(t, m, "o")
		if disk(t, p) != "1base" || m.unsaved() || m.conflict {
			t.Fatalf("overwrite left %q", disk(t, p))
		}

		m, p = start()
		press(t, m, "r")
		if m.ed.Text() != "theirs" || m.unsaved() || m.conflict || m.dialog != dialogNone {
			t.Fatalf("reload gave %q", m.ed.Text())
		}
		press(t, m, "ctrl+z")
		if m.ed.Text() != "1base" {
			t.Fatal("undo does not bring the user's version back")
		}

		m, p = start()
		other := filepath.Join(filepath.Dir(p), "other.md")
		press(t, m, "a")
		m.input.SetValue(other)
		press(t, m, "enter")
		if disk(t, other) != "1base" || disk(t, p) != "theirs" || m.file.Path != other || m.conflict {
			t.Fatal("save as did not resolve it")
		}

		m, p = start()
		press(t, m, "esc", "2")
		if m.ed.Text() != "12base" || !m.conflict {
			t.Fatal("Esc does not go back")
		}
		// It changes again while the question is open.
		press(t, m, "ctrl+s")
		outside(t, p, "theirs again")
		press(t, m, "o")
		if disk(t, p) != "theirs again" || !m.conflict {
			t.Fatal("overwrote a version the user has not heard of")
		}
	}
}

func TestConflictWhileQuitting(t *testing.T) {
	m, p := open(t, "base")
	press(t, m, "1")
	outside(t, p, "theirs")
	if press(t, m, "ctrl+q", "s") || m.dialog != dialogConflict {
		t.Fatal("no question")
	}
	if !press(t, m, "o") || disk(t, p) != "1base" {
		t.Fatal("did not save and quit")
	}

	m, p = open(t, "base")
	press(t, m, "1")
	outside(t, p, "theirs")
	press(t, m, "ctrl+q", "s")
	if !press(t, m, "r") || disk(t, p) != "theirs" {
		t.Fatal("did not take the other version and quit")
	}

	m, p = open(t, "base")
	press(t, m, "1")
	outside(t, p, "theirs")
	press(t, m, "ctrl+q", "s", "esc")
	if m.then != (after{}) || press(t, m, "ctrl+s") {
		t.Fatal("still quitting")
	}
}

func TestDeletedFile(t *testing.T) {
	m, p := open(t, "base")
	os.Remove(p)
	check(t, m)
	if !m.unsaved() || !strings.Contains(screen(m), "Deleted on disk") {
		t.Fatal("the last copy of the text counts as saved")
	}
	if press(t, m, "ctrl+q") || m.dialog != dialogUnsaved {
		t.Fatal("quit without asking")
	}
	press(t, m, "esc")
	outside(t, p, "base")
	check(t, m)
	if m.unsaved() {
		t.Fatal("the file is back, but still counts as deleted")
	}
	os.Remove(p)
	check(t, m)
	press(t, m, "ctrl+s")
	if disk(t, p) != "base" || m.unsaved() {
		t.Fatal("saving does not create it again")
	}
	// Deleted without anyone noticing, then changed and back without notice.
	os.Remove(p)
	press(t, m, "1", "ctrl+s")
	if disk(t, p) != "1base" {
		t.Fatal("not created again")
	}
	os.Remove(p)
	check(t, m)
	outside(t, p, "1base")
	press(t, m, "2", "ctrl+s")
	if disk(t, p) != "12base" {
		t.Fatalf("not saved: %q", disk(t, p))
	}
	os.Remove(p)
	check(t, m)
	outside(t, p, "theirs")
	press(t, m, "3", "ctrl+s")
	if disk(t, p) != "theirs" || !m.conflict {
		t.Fatal("overwrote a file that came back changed")
	}
}

// A check that began before a save must not undo it.
func TestLateCheck(t *testing.T) {
	m, p := open(t, "base")
	outside(t, p, "theirs")
	late := m.checkFiles()()
	press(t, m, "1", "ctrl+s", "ctrl+s", "o")
	if disk(t, p) != "1base" {
		t.Fatal("setup")
	}
	run(t, m, late)
	if m.ed.Text() != "1base" || m.conflict {
		t.Fatalf("an old check changed the text to %q", m.ed.Text())
	}
	// Typed while the new contents were being read.
	outside(t, p, "theirs 2")
	late = m.checkFiles()()
	press(t, m, "2")
	run(t, m, late)
	if m.ed.Text() != "12base" || !m.conflict {
		t.Fatalf("typed text was replaced: %q", m.ed.Text())
	}
}

func TestAutoSave(t *testing.T) {
	m, p := open(t, "base")
	press(t, m, "1")
	if m.autoVer != 0 {
		t.Fatal("on by default")
	}
	run(t, m, m.change(func(c *config.Config) { c.AutoSave = true }))
	if m.autoVer != m.ed.Version() {
		t.Fatal("not planned")
	}
	old := autoSaveMsg{m.doc, m.ed.Version()}
	press(t, m, "2")
	run(t, m, old)
	if disk(t, p) != "base" {
		t.Fatal("saved in the middle of typing")
	}
	run(t, m, autoSaveMsg{m.doc, m.ed.Version()})
	if disk(t, p) != "12base" || m.unsaved() || m.notice.text == "Saved" {
		t.Fatal("not saved, or not quietly")
	}
	outside(t, p, "theirs")
	press(t, m, "3")
	run(t, m, autoSaveMsg{m.doc, m.ed.Version()})
	if disk(t, p) != "theirs" || !m.conflict || m.dialog != dialogNone {
		t.Fatal("auto-save overwrote another program's change, or asked")
	}
	press(t, m, "4")
	run(t, m, autoSaveMsg{m.doc, m.ed.Version()})
	if disk(t, p) != "theirs" {
		t.Fatal("auto-save overwrote it the second time")
	}
	m, p = open(t, "base")
	m.config.AutoSave = true
	press(t, m, "1")
	os.Remove(p)
	run(t, m, autoSaveMsg{m.doc, m.ed.Version()})
	if _, err := os.Stat(p); err == nil || !m.gone {
		t.Fatal("auto-save brought a deleted file back")
	}
	press(t, m, "ctrl+q") // a question is open, so nothing may change under it
	run(t, m, autoSaveMsg{m.doc, m.ed.Version()})
	if m.saving {
		t.Fatal("auto-save under a question")
	}
}

// crash is what is left when the program ends without Finish.
func crash(m *Model) { m.rec.Close(); m.found.Release() }

func TestRecovery(t *testing.T) {
	root := filepath.Join(t.TempDir(), "recovery")
	m, p := open(t, "base")
	m.Protect(root)
	press(t, m, "1", "ctrl+n", "n", "e", "w")
	backupNow(t, m)
	press(t, m, "!") // after the last copy
	crash(m)

	m = newModel()
	m.Protect(root)
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if s := screen(m); m.dialog != dialogRecover || !strings.Contains(s, "a.md") || !strings.Contains(s, "Untitled") {
		t.Fatalf("not offered:\n%s", s)
	}
	press(t, m, "esc", "ctrl+q")
	crash(m)

	m = newModel()
	m.Protect(root)
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	press(t, m, "r")
	texts := map[string]string{}
	for _, u := range m.tabs {
		texts[filepath.Base(u.file.Path)] = u.ed.Text()
		if !u.unsaved() || u.conflict {
			t.Fatal("restored text counts as saved, or as a conflict")
		}
	}
	if len(texts) != 2 || texts["a.md"] != "1base" || texts["."] != "new" {
		t.Fatalf("restored %q", texts)
	}
	if disk(t, p) != "base" {
		t.Fatal("restoring changed the file")
	}
	// It crashes again before anything was saved.
	crash(m)
	if f := recovery.Find(root); len(f.Copies) != 2 {
		t.Fatalf("%d copies after the second crash", len(f.Copies))
	} else {
		f.Release()
	}
	m = newModel()
	m.Protect(root)
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	press(t, m, "d")
	if m.Finish() != 0 {
		t.Fatal("kept something")
	}
	if left, _ := os.ReadDir(root); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

func TestCopiesGoAwayWhenSaved(t *testing.T) {
	root := t.TempDir()
	copies := func() int { l, _ := filepath.Glob(filepath.Join(root, "*", "*.copy")); return len(l) }
	m, _ := openMany(t, "a.md", "b.md", "c.md")
	m.Protect(root)
	press(t, m, "1", "alt+2", "2", "alt+3", "3")
	backupNow(t, m)
	if copies() != 3 {
		t.Fatalf("%d copies", copies())
	}
	press(t, m, "ctrl+z") // back to the saved text
	if copies() != 2 {
		t.Fatal("the copy outlived undo")
	}
	press(t, m, "alt+1", "ctrl+s")
	if copies() != 1 {
		t.Fatal("the copy outlived the save")
	}
	press(t, m, "alt+2", "ctrl+w", "d")
	if copies() != 0 {
		t.Fatal("the copy outlived Discard")
	}
	press(t, m, "x")
	backupNow(t, m)
	if !press(t, m, "ctrl+q", "d") || m.Finish() != 0 || copies() != 0 {
		t.Fatal("discarded text was kept")
	}
}

// The terminal window is closed in the middle of typing.
func TestFinishKeepsUnsavedText(t *testing.T) {
	root := t.TempDir()
	m, p := open(t, "base")
	m.Protect(root)
	press(t, m, "1", "ctrl+n")
	if m.Finish() != 1 {
		t.Fatal("wrong number of texts kept")
	}
	outside(t, p, "theirs")
	m = newModel()
	m.Protect(root)
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	press(t, m, "r")
	if m.ed.Text() != "1base" || !m.conflict {
		t.Fatalf("restored %q, conflict %v", m.ed.Text(), m.conflict)
	}
	check(t, m)
	press(t, m, "ctrl+s")
	if m.dialog != dialogConflict || disk(t, p) != "theirs" {
		t.Fatal("a file changed since the crash would be overwritten without asking")
	}
	press(t, m, "o")
	if disk(t, p) != "1base" {
		t.Fatal("cannot overwrite it")
	}
	m.Finish()
}

func TestRestoreOddCases(t *testing.T) {
	root := t.TempDir()
	dir := t.TempDir()
	p := filepath.Join(dir, "a.md")
	os.WriteFile(p, []byte("same"), 0o644)
	s := recovery.New(root)
	s.Write(1, recovery.Copy{Path: p, Time: time.Unix(1, 0)}, "same")
	s.Write(2, recovery.Copy{Path: filepath.Join(dir, "no", "b.md"), Time: time.Unix(2, 0)}, "folder is gone")
	s.Write(3, recovery.Copy{Path: filepath.Join(dir, "c.md"), Time: time.Unix(4, 0)}, "newer")
	s.Write(4, recovery.Copy{Path: filepath.Join(dir, "c.md"), Time: time.Unix(3, 0)}, "older")
	s.Close()
	f, _ := fileio.Load(p)
	m := newModel(f)
	m.Protect(root)
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	press(t, m, "r")
	var got []string
	for _, u := range m.tabs {
		got = append(got, fmt.Sprintf("%s=%s %v", m.tabName(u), u.ed.Text(), u.unsaved()))
	}
	want := "a.md=same false|c.md=newer true|Untitled=older true|Untitled=folder is gone true"
	if s := strings.Join(got, "|"); s != want {
		t.Fatalf("got  %s\nwant %s", s, want)
	}
	m.Finish()
}

func TestProtectQuestionsFit(t *testing.T) {
	root := t.TempDir()
	s := recovery.New(root)
	for i := range 8 {
		s.Write(i, recovery.Copy{Path: filepath.Join(root, fmt.Sprintf("%d\x1b[31m.md", i))}, "x")
	}
	s.Close()
	for h := 1; h < 20; h++ {
		m, p := open(t, "base")
		press(t, m, "1")
		outside(t, p, "theirs")
		check(t, m)
		press(t, m, "ctrl+s")
		run(t, m, tea.WindowSizeMsg{Width: 60, Height: h})
		if s := strings.ToLower(screen(m)); !strings.Contains(s, "overwrite") || !strings.Contains(s, "reload") || !strings.Contains(s, "esc") {
			t.Errorf("height %d hides the answers:\n%s", h, s)
		}
		run(t, m, tea.WindowSizeMsg{Width: 12, Height: h})
		press(t, m, "o")
		if disk(t, p) != "theirs" {
			t.Errorf("height %d: an answer that cannot be read was taken", h)
		}
		m.Protect(root)
		run(t, m, tea.WindowSizeMsg{Width: 60, Height: h})
		if s := strings.ToLower(screen(m)); !strings.Contains(s, "restore") || !strings.Contains(s, "delete") || !strings.Contains(s, "esc") {
			t.Errorf("height %d hides the recovery answers:\n%s", h, s)
		}
		if strings.Contains(m.View().Content, "\x1b[31m.md") {
			t.Fatal("a file name reached the terminal unfiltered")
		}
		m.found.Release()
	}
}

// TestRandomOutside lets another program change, delete and restore the file
// at random moments, with results arriving late. Whatever the other program
// wrote may only be replaced after O, and what was typed may only go after R or
// D, and is kept if the program is killed.
func TestRandomOutside(t *testing.T) {
	seeds := uint64(250)
	if n, err := strconv.ParseUint(os.Getenv("RISE_SEEDS"), 10, 64); err == nil {
		seeds = n
	}
	var overwritten, reloaded atomic.Int64
	const groups = 8 // mostly waiting for the disk, so side by side
	t.Run("seeds", func(t *testing.T) {
		for g := range uint64(groups) {
			t.Run(strconv.FormatUint(g, 10), func(t *testing.T) {
				t.Parallel()
				for seed := g; seed < seeds; seed += groups {
					randomOutside(t, seed, &overwritten, &reloaded)
				}
			})
		}
	})
	if overwritten.Load() < 20 || reloaded.Load() < 20 {
		t.Fatalf("too little happened: %d overwritten, %d reloaded", overwritten.Load(), reloaded.Load())
	}
}

func randomOutside(t *testing.T, seed uint64, overwritten, reloaded *atomic.Int64) {
	rng := rand.New(rand.NewPCG(seed, 3))
	m, p := open(t, "base")
	m.config.AutoSave = rng.IntN(2) == 0
	root := t.TempDir()
	m.Protect(root)
	var pending []tea.Cmd
	var log []string
	theirs := "" // text of the other program that rise has not taken yet
	mayReplace, quit := false, false
	var send func(tea.Msg)
	send = func(msg tea.Msg) {
		switch msg := msg.(type) {
		case nil:
		case tea.QuitMsg:
			quit = true
		case tea.BatchMsg:
			for _, c := range msg {
				if c != nil {
					pending = append(pending, c)
				}
			}
		default:
			_, cmd := m.Update(msg)
			if cmd != nil {
				pending = append(pending, cmd)
			}
		}
	}
	deliver := func() {
		if len(pending) == 0 {
			return
		}
		i := rng.IntN(len(pending))
		cmd := pending[i]
		pending = append(pending[:i], pending[i+1:]...)
		msg := cmd()
		if theirs != "" && diskOrNone(p) != theirs {
			if !mayReplace && m.file.Disk.Size != int64(len(theirs)) {
				t.Fatalf("seed %d: %q was replaced by %q: %v", seed, theirs, diskOrNone(p), log)
			}
			theirs, mayReplace = "", false
		}
		send(msg)
	}
	for step := 0; step < 70 && !quit; step++ {
		switch n := rng.IntN(20); {
		case n < 9:
			deliver()
		case n < 12:
			log = append(log, "type")
			k := string(rune('0' + step%10))
			send(tea.KeyPressMsg{Code: rune(k[0]), Text: k})
		case n < 14:
			log = append(log, "ctrl+s")
			send(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		case n < 16 && theirs == "":
			theirs = strings.Repeat("T", 200+step) // no typed text is this long
			log = append(log, "outside")
			outside(t, p, theirs)
		case n < 17:
			send(checkTickMsg{})
		case n < 18:
			send(autoSaveMsg{m.doc, m.ed.Version()})
		case n < 19:
			send(backupTickMsg{})
		default:
			if m.dialog == dialogConflict {
				k := []string{"o", "r"}[rng.IntN(2)]
				log = append(log, k)
				if k == "o" {
					mayReplace = true
					overwritten.Add(1)
				} else {
					reloaded.Add(1)
				}
				send(tea.KeyPressMsg{Code: rune(k[0]), Text: k})
			}
		}
	}
	// The window is closed now, whatever was going on.
	text, unsaved := m.ed.Text(), m.unsaved()
	m.Finish()
	f := recovery.Find(root)
	if unsaved {
		if len(f.Copies) != 1 {
			t.Fatalf("seed %d: %d copies of unsaved text: %v", seed, len(f.Copies), log)
		}
		if got, _ := f.Copies[0].Text(); got != text {
			t.Fatalf("seed %d: kept %q, not %q", seed, got, text)
		}
	} else if len(f.Copies) != 0 || diskOrNone(p) != text && theirs == "" {
		t.Fatalf("seed %d: counts as saved, but the disk has %q, not %q (%d copies): %v", seed, diskOrNone(p), text, len(f.Copies), log)
	}
	f.Release()
}

// backupNow is a pause in typing long enough for a copy.
func backupNow(t *testing.T, m *Model) {
	t.Helper()
	for _, u := range m.tabs {
		u.changedAt = u.changedAt.Add(-backupPause)
		u.dueAt = u.dueAt.Add(-backupLarge)
	}
	run(t, m, backupTickMsg{})
}

func TestBackupTiming(t *testing.T) {
	for _, c := range []struct {
		name  string
		text  string
		every time.Duration // between keys; 0 is a single key
		bad   bool
		want  time.Duration // until the first copy
	}{
		{"pause", "base", 0, false, 2 * time.Second},
		{"typing", "base", time.Second, false, 10 * time.Second},
		{"large", strings.Repeat("line\n", largeText/5+1), 0, false, 30 * time.Second},
		{"failed before", "base", 0, true, 30 * time.Second},
	} {
		m, _ := open(t, c.text)
		start := time.Unix(1000, 0)
		now := start
		m.now = func() time.Time { return now }
		m.Protect(t.TempDir())
		m.backupBad = c.bad
		if m.backupDue {
			t.Fatal("a timer runs without a change")
		}
		press(t, m, "1")
		if !m.backupDue {
			t.Fatal("no timer after a change")
		}
		for len(m.copies) == 0 && now.Sub(start) < time.Minute {
			now = now.Add(backupTick)
			run(t, m, backupTickMsg{})
			if c.every > 0 && len(m.copies) == 0 {
				press(t, m, "2")
			}
		}
		if got := now.Sub(start); got != c.want {
			t.Errorf("%s: copied after %v, not %v", c.name, got, c.want)
		}
		m.Finish()
	}
}
