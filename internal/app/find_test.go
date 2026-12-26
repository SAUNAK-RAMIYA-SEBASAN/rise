package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestFindBar(t *testing.T) {
	m, p := open(t, "one two\nTwo three\ntwo\n")
	press(t, m, "ctrl+f", "t", "w", "o")
	if m.ed.SelectedText() != "two" || !strings.Contains(screen(m), "1 of 3") {
		t.Fatalf("selected %q", m.ed.SelectedText())
	}
	press(t, m, "enter")
	if m.ed.SelectedText() != "Two" || !strings.Contains(screen(m), "2 of 3") {
		t.Fatalf("selected %q", m.ed.SelectedText())
	}
	press(t, m, "alt+c")
	if !strings.Contains(screen(m), "of 2") {
		t.Fatal("match case does nothing")
	}
	press(t, m, "z")
	if !strings.Contains(screen(m), "No matches") {
		t.Fatal("no word about a missing match")
	}
	press(t, m, "ctrl+s")
	if got := disk(t, p); got != "one two\nTwo three\ntwo\n" {
		t.Fatalf("typing in the bar changed the text: %q", got)
	}
	press(t, m, "esc")
	if m.find.open || strings.Contains(screen(m), "No matches") {
		t.Fatal("Esc does not close the bar")
	}
}

func TestReplaceBar(t *testing.T) {
	m, _ := open(t, "a b a b a")
	press(t, m, "ctrl+r", "a")
	run(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	press(t, m, "X", "enter")
	if m.ed.Text() != "X b a b a" {
		t.Fatalf("%q", m.ed.Text())
	}
	press(t, m, "alt+a")
	if m.ed.Text() != "X b X b X" || !strings.Contains(screen(m), "Replaced 2") {
		t.Fatalf("%q", m.ed.Text())
	}
	press(t, m, "esc", "ctrl+z")
	if m.ed.Text() != "X b a b a" {
		t.Fatalf("replace all is not one undo step: %q", m.ed.Text())
	}
}

// Ctrl+W deletes a word in the bar. It must not close the tab under it.
func TestFindKeepsItsKeys(t *testing.T) {
	m, _ := openMany(t, "a.md", "b.md")
	press(t, m, "ctrl+f", "x", "y", "ctrl+w")
	if len(m.tabs) != 2 || m.find.query.Value() != "" {
		t.Fatal("Ctrl+W left the find bar")
	}
	press(t, m, "o", "f", "alt+2")
	if m.tab != m.tabs[1] || !strings.Contains(screen(m), "1 match") && !strings.Contains(screen(m), "of 1") {
		t.Fatal("the search does not follow to another tab")
	}
	press(t, m, "ctrl+e")
	if m.mode != modePreview || m.find.open {
		t.Fatal("the bar stayed open in Preview")
	}
	press(t, m, "ctrl+f")
	if m.mode != modeEdit || !m.find.open {
		t.Fatal("Find does not work from Preview")
	}
}

func TestOutline(t *testing.T) {
	m, _ := open(t, "# One\n\n"+strings.Repeat("text\n\n", 100)+"## Two\n\n"+strings.Repeat("text\n\n", 100))
	press(t, m, "ctrl+l")
	if s := screen(m); !strings.Contains(s, "One") || !strings.Contains(s, "line 203") {
		t.Fatalf("outline is incomplete:\n%s", s)
	}
	press(t, m, "t", "w", "o", "enter")
	if got := m.ed.Position().Line; got != 202 {
		t.Fatalf("Edit went to line %d", got)
	}
	press(t, m, "ctrl+e", "ctrl+l", "o", "n", "e", "enter")
	if got := m.pv.TopLine(); got != 0 {
		t.Fatalf("Preview went to line %d", got)
	}
	m2, _ := open(t, "no headings")
	press(t, m2, "ctrl+l")
	if !strings.Contains(screen(m2), "No headings") {
		t.Fatal("no word about missing headings")
	}
}

func TestFilledInQueryIsReplaced(t *testing.T) {
	m, _ := open(t, "two one")
	press(t, m, "ctrl+f", "t", "w", "o", "esc", "ctrl+f")
	if m.find.query.Value() != "two" {
		t.Fatal("the last search is gone")
	}
	press(t, m, "o", "n", "e")
	if m.find.query.Value() != "one" || m.ed.SelectedText() != "one" {
		t.Fatalf("searching for %q", m.find.query.Value())
	}
}

func TestEveryFileIsCounted(t *testing.T) {
	m, _ := openMany(t, "a.md", "b.md")
	for _, u := range m.tabs {
		run(t, m, u.count())
	}
	if m.tabs[1].stats.words != 3 {
		t.Fatalf("%d words", m.tabs[1].stats.words)
	}
}
