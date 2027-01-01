package editor

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

func TestLineNumbers(t *testing.T) {
	// 40 cells: 5 for the numbers, 34 for text, 1 for the scrollbar.
	e := openNumbered("# Title\n\n- "+strings.Repeat("word ", 9)+"end\nlast", 40, 6)
	want := strings.Join([]string{
		"   1 # Title",
		"   2",
		"   3 - word word word word word word",
		"       word word word end",
		"   4 last",
		"",
	}, "\n")
	view := strings.Split(checkView(t, e), "\n")
	for i := range view {
		view[i] = strings.TrimRight(view[i], " ")
	}
	if got := strings.Join(view, "\n"); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// The caret's line is the current one, on whichever row the caret is.
	press(e, "down", "down", "end", "end")
	wantCursor(t, e, 25, 3)
	rows := strings.Split(e.View(), "\n")
	for i, line := range []int{0, 1, 2, -1, 3} {
		if !strings.HasPrefix(rows[i], term.Gutter(e.theme, 5, line, line == 2)) {
			t.Errorf("row %d: %q", i, rows[i])
		}
	}

	e.SetLineNumbers(false)
	wantCursor(t, e, 15, 3) // one word less in the second row
	if got := checkView(t, e); !strings.HasPrefix(got, "# Title") {
		t.Errorf("numbers still shown:\n%s", got)
	}
	e.SetLineNumbers(true)
	wantCursor(t, e, 25, 3)
}

func TestLineNumbersHiddenWhenNarrow(t *testing.T) {
	e := openNumbered("ab", 24, 2)
	wantCursor(t, e, 0, 0)
	e.SetSize(25, 2)
	wantCursor(t, e, 5, 0)
	e.SetSize(0, 0)
	e.SetSize(1, 1)
	checkView(t, e)
}

func TestMouseWithLineNumbers(t *testing.T) {
	// Rows: "- aaaa ... " and a second row with an indent of 2.
	e := openNumbered("first\n- "+strings.Repeat("aaaa ", 10), 40, 5)
	click(e, 5+3, 0, 0)
	wantPos(t, e, 0, 3)
	click(e, 5+4, 2, 0)
	second := e.Position().Col - 2 // the second row starts there
	click(e, 5, 0, 0)
	wantPos(t, e, 0, 0)

	for x := range 5 { // on a number, and beside a wrapped row
		press(e, "ctrl+end")
		click(e, x, 1, 0)
		wantPos(t, e, 1, 0)
		press(e, "ctrl+end")
		click(e, x, 2, 0)
		wantPos(t, e, 1, second)
	}

	// Two quick clicks on a number select nothing.
	click(e, 1, 0, 0)
	click(e, 1, 0, 0)
	wantPos(t, e, 0, 0)
	if got := e.SelectedText(); got != "" {
		t.Errorf("selected %q", got)
	}
	// Dragging over the numbers selects from the start of the row.
	click(e, 5+3, 0, 0)
	e.Update(tea.MouseMotionMsg{X: 1, Y: 0, Button: tea.MouseLeft})
	if got := e.SelectedText(); got != "fir" {
		t.Errorf("dragged %q", got)
	}
}

func TestLineNumbersColumnGrows(t *testing.T) {
	// The last line fills 34 cells, so it needs a second row once the column
	// takes 6 instead of 5.
	text := strings.Repeat("x\n", 998) + strings.Repeat("a", 34)
	for name, edit := range map[string]func(*Editor){
		"enter":  func(e *Editor) { press(e, "enter") },
		"insert": func(e *Editor) { e.Insert("\n") },
		"paste":  func(e *Editor) { e.Update(tea.PasteMsg{Content: "\n"}) },
	} {
		e := openNumbered(text, 40, 5)
		press(e, "ctrl+end", "home")
		wantCursor(t, e, 5, 4)
		edit(e)
		if e.LineCount() != 1000 || e.gutter != 6 || e.m.width != 33 {
			t.Fatalf("%s: %d lines, column %d, text %d", name, e.LineCount(), e.gutter, e.m.width)
		}
		if n := len(e.m.layout(999).rows); n != 2 {
			t.Errorf("%s: last line has %d rows, want 2", name, n)
		}
		checkView(t, e)
		press(e, "ctrl+end")
		wantCursor(t, e, 7, 4)

		// Back to 999 lines, by undo and by deleting the line break.
		press(e, "ctrl+z")
		if e.gutter != 5 || len(e.m.layout(998).rows) != 1 {
			t.Errorf("%s: undo left a column of %d", name, e.gutter)
		}
		if _, _, ok := e.Cursor(); !ok {
			t.Errorf("%s: caret not visible after undo", name)
		}
		press(e, "ctrl+y", "ctrl+home", "shift+down")
		e.DeleteSelection()
		if e.gutter != 5 {
			t.Errorf("%s: delete left a column of %d", name, e.gutter)
		}
		checkView(t, e)
	}
}
