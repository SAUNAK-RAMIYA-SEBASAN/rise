package app

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/textdiff"
)

func TestShowDifferences(t *testing.T) {
	m, p := open(t, "one\ntwo\nthree\n")
	press(t, m, "x")
	outside(t, p, "one\ntwo\nTHREE\nfour\n")
	check(t, m)
	press(t, m, "ctrl+s")
	if m.dialog != dialogConflict || !strings.Contains(screen(m), "V  View the differences") {
		t.Fatalf("no question:\n%s", screen(m))
	}
	press(t, m, "v")
	s := screen(m)
	for _, want := range []string{"- on disk  + yours", "1 of 2 differences", "1 - one", "1 + xone", "2   two", "3 - THREE", "4 - four", "3 + three", "Esc back"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q is missing:\n%s", want, s)
		}
	}
	// Nothing here can change or save anything.
	press(t, m, "o", "r", "a", "d", "ctrl+s", "enter", "y")
	if m.dialog != dialogDiff || m.ed.Text() != "xone\ntwo\nthree\n" || disk(t, p) != "one\ntwo\nTHREE\nfour\n" {
		t.Fatal("a key did something")
	}
	press(t, m, "esc")
	if m.dialog != dialogConflict {
		t.Fatal("not back at the question")
	}
	press(t, m, "o")
	if disk(t, p) != "xone\ntwo\nthree\n" {
		t.Fatalf("not saved: %q", disk(t, p))
	}
}

// Overwriting must only ever hit the version that the user was asked about.
func TestChangeWhileAsked(t *testing.T) {
	for _, looked := range []bool{false, true} {
		m, p := open(t, "base")
		press(t, m, "1")
		outside(t, p, "second")
		check(t, m)
		press(t, m, "ctrl+s")
		if looked {
			press(t, m, "v")
		}
		outside(t, p, "the third version")
		check(t, m)
		if looked {
			if s := screen(m); !strings.Contains(s, "the third version") {
				t.Fatalf("not compared again:\n%s", s)
			}
			press(t, m, "esc", "o")
			if disk(t, p) != "1base" {
				t.Fatal("not saved after looking at it")
			}
			continue
		}
		press(t, m, "o")
		if disk(t, p) != "the third version" || m.dialog != dialogConflict {
			t.Fatal("overwrote a version that nobody was asked about")
		}
		press(t, m, "o")
		if disk(t, p) != "1base" {
			t.Fatal("not saved the second time")
		}
		// The same without a check in between.
		press(t, m, "2")
		outside(t, p, "fourth one")
		check(t, m)
		press(t, m, "ctrl+s")
		outside(t, p, "the fifth version")
		press(t, m, "o")
		if disk(t, p) != "the fifth version" || !m.conflict {
			t.Fatal("overwrote a version that nobody knew about")
		}
	}
}

func TestDifferencesBeforeQuit(t *testing.T) {
	m, p := open(t, "base")
	press(t, m, "1")
	outside(t, p, "theirs")
	check(t, m)
	press(t, m, "ctrl+q", "s")
	if m.dialog != dialogConflict {
		t.Fatal("no question")
	}
	press(t, m, "v", "esc")
	if !press(t, m, "o") || disk(t, p) != "1base" {
		t.Fatal("the plan to quit was lost")
	}
}

func TestDifferencesOfCopies(t *testing.T) {
	root := filepath.Join(t.TempDir(), "recovery")
	m, p := open(t, "first\nlast")
	m.Protect(root)
	press(t, m, "x", "ctrl+n", "n", "e", "w")
	run(t, m, m.backup(func(*tab) bool { return true })())
	crash(m)

	m = newModel()
	m.Protect(root)
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.dialog != dialogRecover || len(m.found.Copies) != 2 {
		t.Fatalf("%d copies", len(m.found.Copies))
	}
	press(t, m, "v")
	both := screen(m)
	run(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	both += screen(m)
	for _, want := range []string{"+ recovered", "1 of 2: ", "2 of 2: ", "1 - first", "1 + xfirst", "1 + new", "Untitled", "Tab next file"} {
		if !strings.Contains(both, want) {
			t.Errorf("%q is missing:\n%s", want, both)
		}
	}
	press(t, m, "esc")
	if m.dialog != dialogRecover || disk(t, p) != "first\nlast" {
		t.Fatal("not back at the question")
	}
	press(t, m, "r")
	if len(m.tabs) != 2 {
		t.Fatalf("%d tabs restored", len(m.tabs))
	}
	crash(m)
}

func TestDifferencesNotes(t *testing.T) {
	m, p := open(t, "a\nb\n")
	for theirs, want := range map[string]string{
		"a\r\nb\r\n":         "Only this differs: line endings",
		"\xef\xbb\xbfa\nb\n": "Only this differs: encoding",
		"a\nb\n":             "Both versions are the same",
		"\x00\x01\x02\x00":   "could not be read",
	} {
		if err := os.WriteFile(p, []byte(theirs), 0o644); err != nil {
			t.Fatal(err)
		}
		m.dialog, m.conflict = dialogConflict, true
		press(t, m, "v")
		if s := screen(m); !strings.Contains(s, want) {
			t.Errorf("%q: %q is missing:\n%s", theirs, want, s)
		}
		press(t, m, "esc")
	}
}

func TestDifferencesFitAndScroll(t *testing.T) {
	var a, b strings.Builder
	for i := range 300 {
		line := fmt.Sprintf("line %d 漢字 👩‍💻 \x1b[31m\x07\u202e\ttext %s\n", i, strings.Repeat("word ", i%40))
		a.WriteString(line)
		if i%50 == 20 {
			line = "changed " + line
		}
		b.WriteString(line)
	}
	a.WriteString(strings.Repeat("x", 50_000) + "1" + strings.Repeat("y", 50_000))
	b.WriteString(strings.Repeat("x", 50_000) + "2" + strings.Repeat("y", 50_000))
	m, _ := open(t, "x")
	m.dialog = dialogDiff
	m.diff = &diffView{back: dialogConflict, name: "漢字" + strings.Repeat("name", 30), mine: "yours"}
	m.diffReady(diffMsg{res: textdiff.Compare(a.String(), b.String())})
	if n := len(m.diff.res.Changes); n != 7 {
		t.Fatalf("%d differences", n)
	}
	for _, w := range []int{1, 2, 5, 12, 23, 24, 40, 80, 200} {
		for _, h := range []int{1, 2, 3, 7, 8, 24, 60} {
			run(t, m, tea.WindowSizeMsg{Width: w, Height: h})
			for _, k := range []string{"home", "n", "n", "down", "pgdown", "p", "up", "pgup", "end", "pgdown", "n", "up", "p"} {
				m.diffKey(k, false)
				lines := strings.Split(m.View().Content, "\n")
				if len(lines) != h {
					t.Fatalf("%dx%d: %d rows", w, h, len(lines))
				}
				for _, l := range lines {
					if lipgloss.Width(l) != w {
						t.Fatalf("%dx%d after %s: %d wide: %q", w, h, k, lipgloss.Width(l), l)
					}
				}
				if s := screen(m); strings.ContainsAny(s, "\x1b\x07\u202e\t") {
					t.Fatalf("raw characters: %q", s)
				}
			}
		}
	}
	// Each difference can be reached, also the last one.
	run(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m.diffKey("home", false)
	for i := range 7 {
		if got := m.diffAt(); got != i {
			t.Fatalf("at difference %d, want %d", got, i)
		}
		m.diffKey("n", false)
	}
	if s := screen(m); !strings.Contains(s, "x1y") || !strings.Contains(s, "more bytes") {
		t.Errorf("the change in a long line is not shown:\n%s", s)
	}
	// Going down and up again passes the same places.
	m.diffKey("home", false)
	var places []diffPlace
	for range 200 {
		if n := len(places); n > 0 && places[n-1] == m.diff.top {
			break // at the end
		}
		places = append(places, m.diff.top)
		m.diffKey("down", false)
	}
	for i := len(places) - 2; i >= 0; i-- {
		m.diffKey("up", false)
		if m.diff.top != places[i] {
			t.Fatalf("row %d: at %v, want %v", i, m.diff.top, places[i])
		}
	}
}
