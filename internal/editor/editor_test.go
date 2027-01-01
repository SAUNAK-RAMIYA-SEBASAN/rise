package editor

import (
	"fmt"
	"math/rand"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

// open returns an editor without line numbers, so that tests can count cells
// from the edge of the view. openNumbered is the editor as New returns it.
func open(text string, width, height int) *Editor {
	e := New(text, term.NewTheme())
	e.SetLineNumbers(false)
	e.SetSize(width, height)
	return e
}

func openNumbered(text string, width, height int) *Editor {
	e := New(text, term.NewTheme())
	e.SetSize(width, height)
	return e
}

var keyCodes = map[string]rune{
	"left": tea.KeyLeft, "right": tea.KeyRight, "up": tea.KeyUp, "down": tea.KeyDown,
	"home": tea.KeyHome, "end": tea.KeyEnd, "pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown,
	"enter": tea.KeyEnter, "tab": tea.KeyTab, "backspace": tea.KeyBackspace, "delete": tea.KeyDelete,
	"a": 'a', "z": 'z', "y": 'y',
}

// press sends keys written like "ctrl+shift+left".
func press(e *Editor, keys ...string) {
	for _, k := range keys {
		var msg tea.KeyPressMsg
		parts := strings.Split(k, "+")
		for _, mod := range parts[:len(parts)-1] {
			msg.Mod |= map[string]tea.KeyMod{"ctrl": tea.ModCtrl, "shift": tea.ModShift, "alt": tea.ModAlt}[mod]
		}
		code, ok := keyCodes[parts[len(parts)-1]]
		if !ok {
			panic("unknown key " + k)
		}
		msg.Code = code
		e.Update(msg)
	}
}

func typeText(e *Editor, s string) {
	for _, r := range s {
		e.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func wantText(t *testing.T, e *Editor, want string) {
	t.Helper()
	if got := e.Text(); got != want {
		t.Fatalf("text %q, want %q", got, want)
	}
}

func wantPos(t *testing.T, e *Editor, line, col int) {
	t.Helper()
	if got := e.Position(); got != (Position{line, col}) {
		t.Fatalf("position %+v, want {%d %d}", got, line, col)
	}
}

func wantCursor(t *testing.T, e *Editor, x, y int) {
	t.Helper()
	if gx, gy, ok := e.Cursor(); gx != x || gy != y || !ok {
		t.Fatalf("cursor %d,%d,%v want %d,%d", gx, gy, ok, x, y)
	}
}

// checkView verifies the exact size and that nothing in the output can control
// the terminal, apart from the style codes the theme writes.
func checkView(t *testing.T, e *Editor) string {
	t.Helper()
	view := e.View()
	lines := strings.Split(view, "\n")
	if len(lines) != max(e.height, 1) {
		t.Fatalf("%d lines, want %d", len(lines), e.height)
	}
	if e.height == 0 && view != "" {
		t.Fatalf("height 0 drew %q", view)
	}
	for i, l := range lines {
		if e.height > 0 && ansi.StringWidth(l) != e.width {
			t.Fatalf("line %d is %d cells, want %d: %q", i, ansi.StringWidth(l), e.width, l)
		}
		lines[i] = stripStyles(l)
		if !utf8.ValidString(lines[i]) {
			t.Fatalf("line %d is not valid UTF-8: %q", i, l)
		}
		for _, r := range lines[i] {
			if r != term.SafeRune(r) || r == '\t' {
				t.Fatalf("line %d has raw %U: %q", i, r, l)
			}
		}
	}
	if x, y, ok := e.Cursor(); ok && (x < 0 || x >= e.width || y < 0 || y >= e.height) {
		t.Fatalf("cursor %d,%d outside %dx%d", x, y, e.width, e.height)
	}
	return strings.Join(lines, "\n")
}

// stripStyles removes only "\x1b[...m", so any other escape code stays visible.
func stripStyles(s string) string {
	var out strings.Builder
	for i := 0; i < len(s); i++ {
		if strings.HasPrefix(s[i:], "\x1b[") {
			j := i + 2
			for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == ';') {
				j++
			}
			if j < len(s) && s[j] == 'm' {
				i = j
				continue
			}
		}
		out.WriteByte(s[i])
	}
	return out.String()
}

const hostile = "\x1b]0;title\x07 \x1b[2J\x1b[31mred\x1b[0m\x00\x08\x7f\u0085\u009b31m\u202eevil\u2066x\u2069\u2028\u2029\ufeff\xff\xc3 \r mid\n" +
	"\ttab\t世界 👩‍💻 e\u0301 \u0301\u200d\n"

func allControls() string {
	var sb strings.Builder
	for r := rune(0); r < 0xa0; r++ {
		sb.WriteRune(r)
	}
	for r := rune(0x2020); r < 0x2070; r++ {
		sb.WriteRune(r)
	}
	for b := 0x80; b < 0x100; b++ {
		sb.WriteByte(byte(b))
	}
	return sb.String()
}

func TestViewIsSafeAndExactAtEverySize(t *testing.T) {
	t.Parallel()
	texts := []string{
		"", "a", "no final newline", "a\nb\n", "a\r\nb\r\n", "a\r\nb\nc\rd\r\n", hostile, allControls(),
		"- item one two three\n> quote four five six\n", strings.Repeat("世界", 50), strings.Repeat("👩‍💻", 30),
		strings.Repeat("line\n", 100),
	}
	for _, text := range texts {
		for _, w := range []int{0, 1, 2, 3, 5, 40, 80, 200} {
			for _, h := range []int{0, 1, 2, 7} {
				for _, e := range []*Editor{open(text, w, h), openNumbered(text, w, h)} {
					checkView(t, e)
					press(e, "ctrl+a")
					checkView(t, e)
					press(e, "ctrl+end", "up", "left", "pgup", "end", "pgdown", "home")
					checkView(t, e)
					wantText(t, e, text)
				}
			}
		}
	}
	open("x", -3, -3).View()
}

func TestViewContents(t *testing.T) {
	e := open("# Title\n\n- one two three four\n世界", 14, 6)
	want := strings.Join([]string{
		"# Title       ",
		"              ",
		"- one two     ",
		"  three four  ",
		"世界          ",
		"              ",
	}, "\n")
	if got := checkView(t, e); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestSelectionIsDrawn(t *testing.T) {
	e := open("ab\n\ncd", 10, 3)
	press(e, "right", "shift+down", "shift+down")
	rev := term.NewTheme().Selection.Render
	want := "a" + rev("b ") + strings.Repeat(" ", 7)
	lines := strings.Split(e.View(), "\n")
	if lines[0] != want {
		t.Errorf("row 0 %q, want %q", lines[0], want)
	}
	if !strings.HasPrefix(lines[1], rev(" ")) {
		t.Errorf("selected empty line not visible: %q", lines[1])
	}
	if !strings.HasPrefix(lines[2], rev("c")+"d") {
		t.Errorf("row 2 %q", lines[2])
	}
}

func TestTextIsKeptExactly(t *testing.T) {
	for _, text := range []string{"", "a", "a\n", "a\r\n", "a\r\nb\nc\rd\r\r\n\n", hostile, allControls(), "\ufeffbom"} {
		e := open(text, 20, 5)
		wantText(t, e, text)
		if e.Dirty() {
			t.Errorf("%q: new editor is dirty", text)
		}
		if got, want := e.LineCount(), strings.Count(text, "\n")+1; got != want {
			t.Errorf("%q: %d lines, want %d", text, got, want)
		}
	}
}

func TestEditChangesOnlyTouchedEndings(t *testing.T) {
	e := open("a\r\nb\nc\r\nd", 20, 5)
	press(e, "down", "end")
	typeText(e, "x")
	wantText(t, e, "a\r\nbx\nc\r\nd")
	press(e, "enter")
	wantText(t, e, "a\r\nbx\r\n\nc\r\nd")
}

func TestPasteConvertsEndings(t *testing.T) {
	e := open("a\r\nb", 20, 5)
	e.Update(tea.PasteMsg{Content: "1\n2\r\n3\r4"})
	wantText(t, e, "1\r\n2\r\n3\r\n4a\r\nb")
	wantPos(t, e, 3, 1)
	press(e, "ctrl+z")
	wantText(t, e, "a\r\nb")

	e = open("a", 20, 5)
	e.Insert("1\r\n2\r")
	wantText(t, e, "1\n2\na")
}

func TestJoinLines(t *testing.T) {
	e := open("ab\r\ncd\ne", 20, 5)
	press(e, "down", "backspace")
	wantText(t, e, "abcd\ne")
	wantPos(t, e, 0, 2)
	press(e, "end", "delete")
	wantText(t, e, "abcde")
	press(e, "ctrl+home", "backspace", "ctrl+backspace", "ctrl+end", "delete", "ctrl+delete")
	wantText(t, e, "abcde")
}

func TestCaretStaysOutOfPairs(t *testing.T) {
	// Deleting b makes the lone \r part of a \r\n.
	e := open("a\rb\nc", 20, 5)
	press(e, "right", "right", "delete")
	wantText(t, e, "a\r\nc")
	wantPos(t, e, 0, 1)
	typeText(e, "x")
	wantText(t, e, "ax\r\nc")
	press(e, "ctrl+z", "ctrl+z")
	wantText(t, e, "a\rb\nc")

	// Joining a line that starts with a combining accent.
	e = open("e\n\u0301x", 20, 5)
	press(e, "end", "delete")
	wantText(t, e, "e\u0301x")
	wantPos(t, e, 0, 1)
}

func TestMoveByCluster(t *testing.T) {
	text := "a世👩‍💻e\u0301\t\xff\r!\r\nz"
	e := open(text, 40, 5)
	stops := []int{0, 1, 4, 15, 18, 19, 20, 21, 22, 24, 25}
	for i, want := range stops {
		if e.m.sel.caret != want {
			t.Fatalf("stop %d at byte %d, want %d", i, e.m.sel.caret, want)
		}
		press(e, "right")
	}
	for i := len(stops) - 1; i >= 0; i-- {
		if e.m.sel.caret != stops[i] {
			t.Fatalf("going back: byte %d, want %d", e.m.sel.caret, stops[i])
		}
		press(e, "left")
	}
	press(e, "right", "right", "right", "backspace")
	wantText(t, e, "a世e\u0301\t\xff\r!\r\nz")
}

func TestSelectAndCollapse(t *testing.T) {
	e := open("hello world\nsecond", 40, 5)
	press(e, "shift+right", "shift+right")
	if got := e.SelectedText(); got != "he" {
		t.Fatalf("selected %q", got)
	}
	press(e, "right")
	wantPos(t, e, 0, 2)
	press(e, "shift+end")
	if got := e.SelectedText(); got != "llo world" {
		t.Fatalf("selected %q", got)
	}
	press(e, "left")
	wantPos(t, e, 0, 2)
	press(e, "ctrl+shift+end")
	if got := e.SelectedText(); got != "llo world\nsecond" {
		t.Fatalf("selected %q", got)
	}
	press(e, "ctrl+shift+home")
	if got := e.SelectedText(); got != "he" {
		t.Fatalf("selected %q", got)
	}
	press(e, "ctrl+a")
	if e.SelectedText() != e.Text() {
		t.Fatal("ctrl+a did not select everything")
	}
	typeText(e, "x")
	wantText(t, e, "x")
	press(e, "ctrl+z")
	wantText(t, e, "hello world\nsecond")
	if e.SelectedText() != e.Text() {
		t.Error("undo did not restore the selection")
	}
	e.DeleteSelection()
	wantText(t, e, "")
	v := e.Version()
	e.DeleteSelection()
	e.Insert("")
	if e.Version() != v {
		t.Error("doing nothing changed the version")
	}
	press(e, "ctrl+z")
	wantText(t, e, "hello world\nsecond")
}

func TestWords(t *testing.T) {
	e := open("foo_1  bar.baz\n  世界 é", 40, 5)
	for _, want := range []Position{{0, 7}, {0, 10}, {0, 11}, {0, 14}, {1, 0}, {1, 2}, {1, 5}, {1, 6}, {1, 6}} {
		press(e, "ctrl+right")
		wantPos(t, e, want.Line, want.Col)
	}
	for _, want := range []Position{{1, 5}, {1, 2}, {1, 0}, {0, 14}, {0, 11}, {0, 10}, {0, 7}, {0, 0}, {0, 0}} {
		press(e, "ctrl+left")
		wantPos(t, e, want.Line, want.Col)
	}
	press(e, "ctrl+shift+right")
	if got := e.SelectedText(); got != "foo_1  " {
		t.Errorf("selected %q", got)
	}
	press(e, "left", "ctrl+delete")
	wantText(t, e, "bar.baz\n  世界 é")
	press(e, "end", "ctrl+backspace")
	wantText(t, e, "bar.\n  世界 é")
	press(e, "ctrl+delete")
	wantText(t, e, "bar.  世界 é")
}

func TestWordMovesAcrossWrappedRows(t *testing.T) {
	e := open(strings.Repeat("x", 50)+" end", 11, 10)
	press(e, "ctrl+right")
	wantPos(t, e, 0, 51)
	press(e, "ctrl+left")
	wantPos(t, e, 0, 0)
}

func TestVerticalMoveKeepsColumn(t *testing.T) {
	// Rows of 10 cells: "aaaa bbbb ", "cccc", "x", "dddd eeee ", "ffff".
	e := open("aaaa bbbb cccc\nx\ndddd eeee ffff", 11, 8)
	press(e, "right", "right", "right", "right", "right", "right", "right")
	for _, want := range [][2]int{{4, 1}, {1, 2}, {7, 3}, {4, 4}} {
		press(e, "down")
		wantCursor(t, e, want[0], want[1])
	}
	for _, want := range [][2]int{{7, 3}, {1, 2}, {4, 1}, {7, 0}} {
		press(e, "up")
		wantCursor(t, e, want[0], want[1])
	}
	press(e, "up")
	wantPos(t, e, 0, 0)
	press(e, "ctrl+end", "up", "down", "down")
	wantCursor(t, e, 4, 4)
}

func TestVerticalMoveOverWideCharacters(t *testing.T) {
	e := open("abcd\n世界\nabcd", 20, 5)
	press(e, "right", "right", "right", "down")
	wantCursor(t, e, 2, 1) // inside 界, so before it
	press(e, "down")
	wantCursor(t, e, 3, 2)
}

func TestCaretAtWrapPoint(t *testing.T) {
	e := open("aaaa bbbb cccc", 11, 5)
	for range 10 {
		press(e, "right")
	}
	wantCursor(t, e, 0, 1)
	press(e, "left")
	wantCursor(t, e, 9, 0)
	press(e, "home")
	wantPos(t, e, 0, 0)
	press(e, "end") // the end of the row, then of the line
	wantCursor(t, e, 9, 0)
	press(e, "end")
	wantCursor(t, e, 4, 1)
	press(e, "home")
	wantCursor(t, e, 0, 1)
	press(e, "home")
	wantPos(t, e, 0, 0)

	// A space that hangs after a full row.
	e = open("aaaaabbbbb cccc", 11, 5)
	press(e, "end")
	wantCursor(t, e, 10, 0)
	press(e, "right")
	wantCursor(t, e, 0, 1)
}

func TestHangingIndentCaret(t *testing.T) {
	e := open("- aaaa bbbb cccc", 13, 5)
	press(e, "ctrl+end")
	wantCursor(t, e, 6, 1)
	press(e, "home")
	wantCursor(t, e, 2, 1)
	wantPos(t, e, 0, 12)
}

func TestTab(t *testing.T) {
	e := open("世a", 40, 5)
	press(e, "end", "tab")
	wantText(t, e, "世a ")
	press(e, "tab")
	wantText(t, e, "世a     ")
	press(e, "ctrl+z")
	wantText(t, e, "世a ")
}

func TestTypedTextIsNotAKeyName(t *testing.T) {
	e := open("a\nb", 20, 5)
	press(e, "down")
	e.Update(tea.KeyPressMsg{Code: tea.KeyExtended, Text: "up"})
	e.Update(tea.KeyPressMsg{Code: ' ', Text: " "})
	e.Update(tea.KeyPressMsg{Code: '?', Text: "?"})
	wantText(t, e, "a\nup ?b")
	press(e, "alt+a", "alt+left")
	e.Update(tea.KeyReleaseMsg{Code: 'q', Text: "q"})
	wantText(t, e, "a\nup ?b")
}

func TestUndoGroups(t *testing.T) {
	e := open("", 40, 5)
	typeText(e, "one two  three")
	press(e, "ctrl+z")
	wantText(t, e, "one two  ")
	press(e, "ctrl+z")
	wantText(t, e, "one ")
	press(e, "ctrl+y")
	wantText(t, e, "one two  ")
	press(e, "ctrl+z", "ctrl+z", "ctrl+z")
	wantText(t, e, "")
	press(e, "ctrl+y", "ctrl+y", "ctrl+y", "ctrl+y")
	wantText(t, e, "one two  three")
	wantPos(t, e, 0, 14)

	press(e, "backspace", "backspace", "backspace", "backspace", "backspace", "backspace")
	wantText(t, e, "one two ")
	press(e, "ctrl+z", "ctrl+z")
	wantText(t, e, "one two  three")

	// Moving the caret ends a group.
	e = open("", 40, 5)
	typeText(e, "ab")
	press(e, "left")
	typeText(e, "cd")
	press(e, "ctrl+z")
	wantText(t, e, "ab")
	wantPos(t, e, 0, 1)

	// Typing after an undo clears redo.
	typeText(e, "x")
	press(e, "ctrl+y")
	wantText(t, e, "axb")

	// A paste and a selection delete are one step each.
	e = open("", 40, 5)
	typeText(e, "a")
	e.Insert("many words\nin a paste")
	press(e, "shift+left", "shift+left")
	e.DeleteSelection()
	press(e, "ctrl+z")
	wantText(t, e, "amany words\nin a paste")
	press(e, "ctrl+z")
	wantText(t, e, "a")
}

func TestDirtyAndSaved(t *testing.T) {
	e := open("", 40, 5)
	seen := map[uint64]bool{e.Version(): true}
	step := func(f func()) {
		t.Helper()
		f()
		if seen[e.Version()] {
			t.Fatalf("version %d used twice", e.Version())
		}
		seen[e.Version()] = true
	}
	step(func() { typeText(e, "a") })
	v := e.Version()
	step(func() { typeText(e, "b") })
	e.MarkSaved(v) // finished after another key press
	if !e.Dirty() {
		t.Fatal("saving an older version cleared dirty")
	}
	// The saved text is in the middle of a word, yet undo stops there.
	step(func() { press(e, "ctrl+z") })
	wantText(t, e, "a")
	if e.Dirty() {
		t.Fatal("undo to the saved text is still dirty")
	}
	step(func() { press(e, "ctrl+z") })
	if !e.Dirty() {
		t.Fatal("undo past the saved text is clean")
	}
	step(func() { press(e, "ctrl+y") })
	if e.Dirty() {
		t.Fatal("redo to the saved text is dirty")
	}

	// A new edit discards the saved state; the same text is not the same state.
	step(func() { press(e, "ctrl+z") })
	step(func() { typeText(e, "z") })
	step(func() { press(e, "ctrl+z") })
	if !e.Dirty() {
		t.Fatal("clean although the saved state is gone")
	}

	// Saving a version that an undo produced.
	e.MarkSaved(e.Version())
	if e.Dirty() {
		t.Fatal("dirty right after saving")
	}
	step(func() { press(e, "ctrl+y") })
	if !e.Dirty() {
		t.Fatal("clean after redo")
	}
	e.MarkSaved(e.Version() + 5)
	e.MarkSaved(0)
	if !e.Dirty() {
		t.Fatal("an unknown version cleared dirty")
	}
}

func TestSaveInsideUndoneGroup(t *testing.T) {
	e := open("", 40, 5)
	typeText(e, "ab")
	v := e.Version()
	typeText(e, "cd")
	press(e, "ctrl+z")
	e.MarkSaved(v)
	press(e, "ctrl+y")
	wantText(t, e, "ab")
	if e.Dirty() {
		t.Error("redo to the saved text is dirty")
	}
	press(e, "ctrl+y")
	wantText(t, e, "abcd")
}

func click(e *Editor, x, y int, mod tea.KeyMod) {
	e.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft, Mod: mod})
}

func TestMouse(t *testing.T) {
	e := open("hello world\n世界 abc\nend", 20, 5)
	clock := time.Unix(1000, 0)
	e.now = func() time.Time { return clock }
	wait := func() { clock = clock.Add(time.Second) }

	click(e, 3, 0, 0)
	wantPos(t, e, 0, 3)
	e.Update(tea.MouseMotionMsg{X: 6, Y: 1, Button: tea.MouseLeft})
	if got := e.SelectedText(); got != "lo world\n世界 a" {
		t.Fatalf("dragged %q", got)
	}
	e.Update(tea.MouseReleaseMsg{X: 6, Y: 1})
	e.Update(tea.MouseMotionMsg{X: 0, Y: 0})
	wantPos(t, e, 1, 4)

	wait()
	click(e, 1, 1, 0) // the second half of 世
	wantPos(t, e, 1, 0)
	click(e, 15, 0, 0)
	wantPos(t, e, 0, 11)
	click(e, 2, 4, 0) // below the text
	wantPos(t, e, 2, 3)
	click(e, 0, 0, tea.ModShift)
	if e.SelectedText() != e.Text() {
		t.Fatalf("shift+click selected %q", e.SelectedText())
	}
	click(e, 19, 1, 0) // the scrollbar
	if e.SelectedText() != e.Text() {
		t.Fatal("clicking the scrollbar moved the caret")
	}

	wait()
	click(e, 8, 0, 0)
	click(e, 8, 0, 0)
	if got := e.SelectedText(); got != "world" {
		t.Fatalf("double click selected %q", got)
	}
	click(e, 8, 0, 0)
	if e.SelectedText() != "" {
		t.Fatal("a third click is not a double click")
	}
	wait()
	click(e, 8, 0, 0)
	if e.SelectedText() != "" {
		t.Fatal("two slow clicks are not a double click")
	}

	empty := open("", 20, 5)
	click(empty, 5, 3, 0)
	click(empty, 5, 3, 0)
	wantPos(t, empty, 0, 0)
}

func TestWheelAndDragScroll(t *testing.T) {
	e := open(strings.Repeat("line\n", 50), 20, 10)
	wheel := func(b tea.MouseButton) { e.Update(tea.MouseWheelMsg{Button: b}) }
	wheel(tea.MouseWheelUp)
	if e.TopLine() != 0 {
		t.Fatal("scrolled above the text")
	}
	wheel(tea.MouseWheelDown)
	if e.TopLine() != 3 {
		t.Fatalf("top %d", e.TopLine())
	}
	if _, _, ok := e.Cursor(); ok {
		t.Error("cursor shown while out of view")
	}
	wantPos(t, e, 0, 0)
	for range 100 {
		wheel(tea.MouseWheelDown)
	}
	if e.TopLine() != 41 {
		t.Fatalf("top %d at the end, want 41", e.TopLine())
	}
	typeText(e, "x")
	if e.TopLine() != 0 {
		t.Error("typing did not bring the caret into view")
	}

	click(e, 0, 9, 0)
	e.Update(tea.MouseMotionMsg{X: 0, Y: 12, Button: tea.MouseLeft})
	if e.TopLine() != 1 {
		t.Errorf("dragging below the view: top %d", e.TopLine())
	}
	e.Update(tea.MouseMotionMsg{X: 0, Y: -1, Button: tea.MouseLeft})
	if e.TopLine() != 0 {
		t.Errorf("dragging above the view: top %d", e.TopLine())
	}
}

func TestPagesAndScrollToLine(t *testing.T) {
	e := open(strings.Repeat("line\n", 50), 20, 10)
	press(e, "pgdown")
	wantPos(t, e, 9, 0)
	if e.TopLine() != 9 {
		t.Errorf("top %d after a page", e.TopLine())
	}
	press(e, "pgup")
	wantPos(t, e, 0, 0)
	for range 10 {
		press(e, "pgdown")
	}
	wantPos(t, e, 50, 0)
	for line, want := range map[int]int{-5: 0, 0: 0, 7: 7, 41: 41, 45: 41, 999: 41} {
		e.ScrollToLine(line)
		if e.TopLine() != want {
			t.Errorf("ScrollToLine(%d): top %d, want %d", line, e.TopLine(), want)
		}
	}
	early := New("a\nb\nc", term.NewTheme())
	early.ScrollToLine(1) // before the first SetSize
	early.SetSize(10, 10)
	if early.TopLine() != 0 {
		t.Errorf("top %d although everything fits", early.TopLine())
	}
}

func TestResize(t *testing.T) {
	text := strings.Repeat("some words that will wrap when narrow\n", 40)
	e := open(text, 80, 10)
	press(e, "ctrl+end", "shift+up", "shift+up")
	selected := e.SelectedText()
	for _, size := range [][2]int{{20, 10}, {2, 2}, {1, 1}, {0, 0}, {80, 3}, {200, 50}, {40, 7}} {
		e.SetSize(size[0], size[1])
		checkView(t, e)
		if e.SelectedText() != selected {
			t.Fatalf("%v changed the selection", size)
		}
	}
	press(e, "ctrl+end")
	e.SetSize(30, 4)
	if _, y, ok := e.Cursor(); !ok || y != 3 {
		t.Errorf("caret at the end is on row %d, %v", y, ok)
	}

	// The text at the top stays there when the width changes.
	e = open(strings.Repeat("abcd ", 400), 41, 5)
	e.m.scroll(20) // byte 800
	e.SetSize(21, 5)
	if off := e.m.layout(0).rows[e.m.top.row].off; off != 800 {
		t.Errorf("top moved from byte 800 to %d", off)
	}
}

func TestScrollbar(t *testing.T) {
	bar := func(e *Editor) string {
		out := ""
		for _, l := range strings.Split(checkView(t, e), "\n") {
			r, _ := utf8.DecodeLastRuneInString(l)
			out += string(r)
		}
		return out
	}
	if got := bar(open("a\nb\nc", 10, 3)); got != "   " {
		t.Errorf("bar %q although everything fits", got)
	}
	for _, text := range []string{strings.Repeat("x\n", 100), strings.Repeat("long line ", 300)} {
		e := open(text, 20, 8)
		if got := bar(e); !strings.HasPrefix(got, "┃") || !strings.HasSuffix(got, "│") {
			t.Errorf("bar at the start %q", got)
		}
		press(e, "ctrl+end")
		if got := bar(e); !strings.HasPrefix(got, "│") || !strings.HasSuffix(got, "┃") {
			t.Errorf("bar at the end %q", got)
		}
	}
}

func TestOneMegabyteLine(t *testing.T) {
	t.Parallel()
	for _, unit := range []string{"x", "word ", "世", "👩‍💻", "\x1b"} {
		t.Run(fmt.Sprintf("%q", unit), func(t *testing.T) {
			t.Parallel()
			text := strings.Repeat(unit, 1<<20/len(unit))
			e := open(text, 80, 24)
			press(e, "ctrl+end")
			checkView(t, e)
			press(e, "pgup", "up", "home")
			typeText(e, "abc")
			checkView(t, e)
			press(e, "ctrl+z")
			if e.Text() != text {
				t.Fatal("undo did not restore the text")
			}
			e.SetSize(200, 24)
			checkView(t, e)
		})
	}
}

// TestRandomEditing runs random input against a plain string, checking after
// each step that the text, caret and view are right, and at the end that undo
// and redo pass through the same texts.
func TestRandomEditing(t *testing.T) {
	t.Parallel()
	keys := []string{
		"left", "right", "up", "down", "home", "end", "pgup", "pgdown", "ctrl+home", "ctrl+end",
		"ctrl+left", "ctrl+right", "shift+left", "shift+right", "shift+up", "shift+down", "shift+home",
		"shift+end", "ctrl+shift+left", "ctrl+shift+right", "shift+pgdown", "enter", "tab",
		"backspace", "backspace", "delete", "delete", "ctrl+backspace", "ctrl+delete", "ctrl+z", "ctrl+z", "ctrl+y",
	}
	run := func(t *testing.T, seed int64) {
		rng := rand.New(rand.NewSource(seed))
		start := ""
		for range rng.Intn(12) {
			start += randomText(rng, 15) + []string{"\n", "\r\n"}[rng.Intn(2)]
		}
		e := open(start, 1+rng.Intn(30), 1+rng.Intn(8))
		e.SetLineNumbers(seed%2 == 0)
		query := Query{Text: []string{"", "a", "w", "世", " ", "\u202e"}[seed%6]}
		e.SetQuery(query)
		e.Matches()
		log := []string{}
		for range 150 {
			before, sel := e.Text(), e.m.sel
			version := e.Version()
			switch rng.Intn(10) {
			case 0, 1, 2:
				s := nasty[rng.Intn(len(nasty))]
				log = append(log, fmt.Sprintf("type %q", s))
				e.Update(tea.KeyPressMsg{Code: tea.KeyExtended, Text: s})
				lo, hi := sel.bounds()
				if want := before[:lo] + e.m.buf.withEOL(s) + before[hi:]; e.Text() != want {
					// withEOL depends on the file, which may have just changed.
					if !strings.Contains(s, "\r") {
						t.Fatalf("seed %d %v: got %q want %q", seed, log, e.Text(), want)
					}
				}
			case 3:
				w, h := rng.Intn(40), rng.Intn(8)
				log = append(log, fmt.Sprint("size ", w, h))
				e.SetSize(w, h)
			case 4:
				x, y := rng.Intn(30), rng.Intn(8)
				log = append(log, fmt.Sprint("click ", x, y))
				click(e, x, y, 0)
				e.Update(tea.MouseMotionMsg{X: rng.Intn(34) - 2, Y: rng.Intn(12) - 2, Button: tea.MouseLeft})
			case 5:
				s := randomText(rng, 5) + "\n" + randomText(rng, 5)
				log = append(log, fmt.Sprintf("paste %q", s))
				e.Update(tea.PasteMsg{Content: s})
			default:
				k := keys[rng.Intn(len(keys))]
				log = append(log, k)
				press(e, k)
			}
			if (e.Text() != before) && e.Version() == version {
				t.Fatalf("seed %d %v: text changed, version did not", seed, log)
			}
			for _, off := range []int{e.m.sel.caret, e.m.sel.anchor} {
				if off < 0 || off > e.m.buf.size || e.m.snap(off) != off {
					t.Fatalf("seed %d %v: caret %d is inside a cluster of %q", seed, log, off, e.Text())
				}
			}
			for line, l := range e.m.layouts {
				s, end := e.m.buf.lineBounds(line)
				if want := newLayout(e.m.buf, s, end, e.m.width); !reflect.DeepEqual(l, want) {
					t.Fatalf("seed %d %v: stale wrap of line %d", seed, log, line)
				}
			}
			checkView(t, e)
			checkStates(t, &e.m, e.LineCount()-1)
			if query.Text != "" {
				if _, total := e.Matches(); total != len(slowFind(e.Text(), query)) {
					t.Fatalf("seed %d %v: %d matches of %q", seed, log, total, query.Text)
				}
			}
		}
		// The run may have ended on an undo, so redo has to stop where it was.
		steps := []string{e.Text()}
		for len(e.m.hist.done) > 0 {
			press(e, "ctrl+z")
			steps = append(steps, e.Text())
		}
		wantText(t, e, start)
		if e.Dirty() {
			t.Fatalf("seed %d: dirty after undoing everything", seed)
		}
		for i := len(steps) - 2; i >= 0; i-- {
			press(e, "ctrl+y")
			wantText(t, e, steps[i])
		}
	}
	for seed := range int64(150) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			run(t, seed)
		})
	}
}

func markdownText(size int) string {
	line := "Some **Markdown** text with a [link](https://example.com), long enough to wrap at eighty columns. "
	return strings.Repeat(line+"\r\n- item\r\n\r\n", size/(len(line)+12))
}

func bigText() string { return markdownText(25 << 20) }

func Benchmark10MBType(b *testing.B) { benchKeys(b, markdownText(10<<20), typeOne) }

func benchKeys(b *testing.B, text string, keys func(e *Editor, i int)) {
	e := openNumbered(text, 120, 50)
	e.ScrollToLine(e.LineCount() / 2)
	click(e, 5, 20, 0)
	if e.LineCount() == 1 {
		e.m.setCaret(e.m.snap(len(text)/2), false)
	}
	e.View()
	b.ReportAllocs()
	i := 0
	for b.Loop() {
		keys(e, i)
		e.View()
		e.Cursor()
		e.Position()
		i++
	}
}

func typeOne(e *Editor, i int) { typeText(e, string("abcd "[i%5])) }

func Benchmark25MBType(b *testing.B) { benchKeys(b, bigText(), typeOne) }

func Benchmark25MBEnter(b *testing.B) {
	benchKeys(b, bigText(), func(e *Editor, _ int) { press(e, "enter") })
}

func Benchmark25MBUndoRedo(b *testing.B) {
	benchKeys(b, bigText(), func(e *Editor, i int) {
		if i%2 == 0 {
			typeText(e, "a")
		} else {
			press(e, "ctrl+z")
		}
	})
}

func Benchmark25MBMove(b *testing.B) {
	benchKeys(b, bigText(), func(e *Editor, i int) { press(e, []string{"pgdown", "pgup"}[i%2]) })
}

func Benchmark25MBOnlyNewlinesType(b *testing.B) {
	benchKeys(b, strings.Repeat("\n", 25<<20), typeOne)
}

// proseLine is one line of words with varied lengths. After an edit its rows
// soon break in the old places again, as in real text.
func proseLine(size int) string {
	rng := rand.New(rand.NewSource(1))
	var sb strings.Builder
	for sb.Len() < size {
		sb.WriteString("wordwordword"[:1+rng.Intn(12)] + " ")
	}
	return sb.String()
}

func Benchmark1MBProseLineType(b *testing.B) { benchKeys(b, proseLine(1<<20), typeOne) }

func Benchmark25MBProseLineType(b *testing.B) { benchKeys(b, proseLine(25<<20), typeOne) }

// The next two are the worst case: with one word repeated, an edit moves every
// later row break, so the rest of the line is wrapped again on each key.
func Benchmark1MBLineType(b *testing.B) {
	benchKeys(b, strings.Repeat("word ", 1<<20/5), typeOne)
}

func Benchmark25MBLineType(b *testing.B) {
	benchKeys(b, strings.Repeat("word ", 25<<20/5), typeOne)
}

func Benchmark25MBOpen(b *testing.B) {
	text := bigText()
	for b.Loop() {
		open(text, 120, 50).View()
	}
}

func Benchmark1MBLineOpen(b *testing.B) {
	text := strings.Repeat("word ", 1<<20/5)
	for b.Loop() {
		open(text, 120, 50).View()
	}
}
