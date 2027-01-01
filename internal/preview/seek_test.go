package preview

import (
	"math/rand"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

// rounds is how often a random test repeats. Set RISE_LONG_TESTS to anything
// for the long version, which is worth its minutes after a change to the index.
func rounds(short, long int) int {
	if os.Getenv("RISE_LONG_TESTS") != "" {
		return long
	}
	return short
}

// TestSearchInSteps gives every message time for one part only.
func TestSearchInSteps(t *testing.T) {
	old := seekLimit
	defer func() { seekLimit = old }()
	seekLimit = -time.Second
	src := "[a](/1)\n\n[ref]: /x\n\n" + strings.Repeat("- [y] an item\n", 20000) + "\n[b](/2)\n\n[c](/3)\n"
	tab, back := tea.KeyPressMsg{Code: tea.KeyTab}, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	start := func() *Preview {
		p := newView(t, src, 60, 10)
		if got := opened(press(p, "tab", "enter")); got != "/1" {
			t.Fatalf("the first link is %q", got)
		}
		return p
	}
	seek := func(p *Preview, key tea.Msg) SeekMsg {
		t.Helper()
		cmd := p.Update(key)
		if cmd == nil {
			t.Fatal("the search ended at once")
		}
		return cmd().(SeekMsg)
	}

	// Tab again goes on with the search, and the message from before is void.
	p := start()
	first, left := seek(p, tab), p.search.left
	second := seek(p, tab)
	if p.search.left != left-1 {
		t.Errorf("%d parts are left after the second tab, %d before", p.search.left, left)
	}
	if p.Update(first) != nil || p.search.left != left-1 {
		t.Error("an old message was used")
	}
	if p.focus != (linkID{0, 0}) || opened(p.Update(tea.KeyPressMsg{Code: tea.KeyEnter})) != "/1" {
		t.Error("the focus moved before the search was over")
	}
	if p.Update(second) != nil || p.search.dir != 0 {
		t.Error("enter did not end the search")
	}

	// However often tab is pressed meanwhile, it finds the next link.
	p = start()
	msg, steps := tea.Msg(tab), 0
	for {
		cmd := p.Update(msg)
		if cmd == nil {
			break
		}
		msg = cmd()
		if steps++; steps%7 == 0 {
			msg = tab
		}
	}
	if got := opened(p.Update(tea.KeyPressMsg{Code: tea.KeyEnter})); got != "/2" || steps < 20 {
		t.Errorf("found %q after %d steps, want /2", got, steps)
	}

	// The other direction starts from the focused link.
	p = start()
	seek(p, tab)
	seek(p, tab)
	if finish(p, p.Update(back)); opened(p.Update(tea.KeyPressMsg{Code: tea.KeyEnter})) != "/3" {
		t.Error("shift+tab did not go to the last link")
	}

	// Anything else the user does ends the search.
	for name, do := range map[string]func(p *Preview){
		"key":      func(p *Preview) { press(p, "down") },
		"no key":   func(p *Preview) { p.Update(tea.KeyPressMsg{Code: 'x', Text: "x"}) },
		"click":    func(p *Preview) { p.Update(tea.MouseClickMsg{X: 50, Y: 1, Button: tea.MouseLeft}) },
		"wheel":    func(p *Preview) { p.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown}) },
		"document": func(p *Preview) { p.SetDocument(renderDoc(t, src, p.ContentWidth(), nil)) },
		"none":     func(p *Preview) { p.SetDocument(nil) },
		"jump":     func(p *Preview) { p.ScrollToLine(100) },
	} {
		p := start()
		msg := seek(p, tab)
		do(p)
		top, focus := p.top, p.focus
		if p.Update(msg) != nil || p.top != top || p.focus != focus {
			t.Errorf("%s: the search went on", name)
		}
	}

	// A message for another view, and one from nowhere.
	p, q := start(), start()
	msgP := seek(p, tab)
	seek(q, tab)
	left = q.search.left
	if q.Update(msgP) != nil || q.Update(SeekMsg{}) != nil || q.search.left != left {
		t.Error("the message of another view was used")
	}

	// Without any link, the search ends.
	p = newView(t, strings.Repeat("plain text\n\n", 5000), 60, 10)
	if finish(p, p.Update(tab)) != nil || p.focus != noFocus || p.search.dir != 0 {
		t.Error("the search for nothing did not end")
	}
}

// TestSearchIsQuick has files where many or all parts must be looked at.
func TestSearchIsQuick(t *testing.T) {
	t.Parallel()
	for name, src := range map[string]string{
		"tasks":     "[ref]: /x\n\n" + strings.Repeat("- [ ] a task to do some day\n", 2<<20/28),
		"at signs":  strings.Repeat("Ask someone @ the desk about it.\n\n", 2<<20/34),
		"brackets":  "[ref]: /x\n\n" + strings.Repeat("Some [words] in brackets.\n\n", 2<<20/27),
		"images":    strings.Repeat("![a](b)\n\n", 1<<20/9), // look like links
		"footnotes": strings.Repeat("a[^1]\n\n[^1]: b\n\n", 1<<19/16),
	} {
		p := newView(t, src, 80, 40)
		worst, steps := time.Duration(0), 0
		for msg := tea.Msg(tea.KeyPressMsg{Code: tea.KeyTab}); ; steps++ {
			start := time.Now()
			cmd := p.Update(msg)
			worst = max(worst, time.Since(start))
			if cmd == nil {
				break
			}
			msg = cmd()
		}
		t.Logf("%s: at most %v, %d more messages", name, worst.Round(time.Millisecond), steps)
		if worst > testspeed.Slower*500*time.Millisecond {
			t.Errorf("%s: one step took %v", name, worst)
		}
		if name != "images" && name != "footnotes" && steps > 20 {
			t.Errorf("%s: parts without links were laid out", name)
		}
	}
}

// TestMayLink checks that no part with a link is skipped.
func TestMayLink(t *testing.T) {
	t.Parallel()
	ix := renderDoc(t, "[ref]: /x\n[x]: /y", 40, nil).ix
	for src, want := range map[string]bool{
		"- [ ] a\n- [X] b [^1] [other] [[wiki]]": true, // because of [x]
		"- [y] a [^1] [other] [[wiki]]":          false,
		"- [ ] a":                                true,
		"~~~\na":                                 true,
		"a @ b, @name, (@x) a@ b":                false,
		"a@b.c":                                  true,
		"<b>x: y</b> a < b: c":                   false,
		"<mailto:x>":                             true,
		"[ Ref ]":                                true,
		"[re\\f]":                                true,
		"[a](b)":                                 true,
		"www.x.y":                                true,
	} {
		if got := ix.mayLink([]byte(src)); got != want {
			t.Errorf("mayLink(%q) = %v", src, got)
		}
	}

	rnd := rand.New(rand.NewSource(7))
	bits := []string{
		"[", "]", "[[", "]]", "[r]", "[R  s]", "[r", "s]", "[ ]", "[x]", "[]", "[^1]", "!", "\\", "`", "*", "a@b.c", "a_@b.c", "(a@b.c)", ".@b.c", "@", "<", ">",
		"<x:y>", "<a@b.c>", "http://x.y", "HTTP://x.y", "ftp://x.y", "www.x.y", "mailto:a@b.c", "(", ")", "(/u)", " ", " ", "\n", "\n> ", "\n\n", "\n- ", "word", "中", "ß", "|",
	}
	defs := []string{"[r]: /1\n", "[r s]: /2\n", "[x]: /3\n", "[SS]: /4\n", "[^1]: note\n", "[a [b]]: /5\n", "[a\\]b]: /6\n", "[*a*]: /7\n", "[`]: /8\n"}
	skipped, found := 0, 0
	for range rounds(4000, 200000) {
		var b strings.Builder
		for range rnd.Intn(4) {
			b.WriteString(defs[rnd.Intn(len(defs))])
		}
		b.WriteString("\n")
		for range 1 + rnd.Intn(10) {
			b.WriteString(bits[rnd.Intn(len(bits))])
		}
		d := renderWith(t, b.String(), 60, 1)
		for i, s := range d.sections {
			if s.kind != sectionPart {
				continue
			}
			links, may := d.lay(i).links, d.ix.mayLink(d.ix.body[s.start:s.end])
			if links > 0 && !may {
				t.Fatalf("%q has a link in %q", b.String(), d.ix.body[s.start:s.end])
			}
			if links > 0 {
				found++
			} else if !may {
				skipped++
			}
		}
	}
	if skipped < 500 || found < 500 {
		t.Errorf("%d parts were skipped, %d had links", skipped, found)
	}
}

// TestDefinitionListIsCut has a list that goldmark sees as one block.
func TestDefinitionListIsCut(t *testing.T) {
	t.Parallel()
	src := strings.Repeat("term\n: description\n\nother\nterm\n: one\n\n  more\n: two\n\n", 5000)
	d := renderDoc(t, src, 60, nil)
	if n := len(src) / partTarget / 2; len(d.sections) < n {
		t.Errorf("%d parts, want at least %d", len(d.sections), n)
	}
	laid := 0
	for _, s := range d.sections {
		if s.body != nil {
			laid++
		}
	}
	if laid > 2 {
		t.Errorf("Render laid out %d parts", laid)
	}
	if got, want := full(flat(d)), full(flat(renderWith(t, src, 60, 1<<30))); got != want {
		t.Error("the list looks different when it is cut")
	}
}

// TestTermStartsPart has terms that would mean something else at the start of a
// list, so the list must not be cut there.
func TestTermStartsPart(t *testing.T) {
	for _, src := range []string{
		"t\n: d\n\n[r]: /x\n: d", "t\n: d\n\n  [r]: /x\nu\n: d", "t\n: d\n\n[r]: /two\n'title'\n: d",
		"t\n: d\n\na | b\n--|--\nu\n: d", "t\n: d\n\na\n|-\n: d", "t\n: d\n\nu\nv [r]\n: d",
	} {
		check(t, full(flat(renderWith(t, src, 60, 1))), full(flat(renderWith(t, src, 60, 1<<30))))
	}
}

// TestFootnoteBelowDefinition has a footnote that is in no part of its own.
func TestFootnoteBelowDefinition(t *testing.T) {
	for _, src := range []string{
		"[r]: /x\n[^1]: # note\ntext[^1]", "[r]: /x\n[^1]: # note\n\ntext[^1]", "a\n\n[r]: /x\n[s]: /x\n[^1]: # note\n[^2]: # two\ntext[^1][^2]",
		"[^2]: # two\n[r]: /x\n[^1]: # note\ntext[^1][^2]",
	} {
		for _, target := range []int{1, partTarget} {
			if got := dump(flat(renderWith(t, src, 60, target))); !strings.Contains(got, "[1] note") {
				t.Errorf("%q: the footnote is missing:\n%s", src, got)
			}
		}
	}
}

// TestListStartsPart has lists that goldmark takes for loose at the start of a
// text, but not after other lines.
func TestListStartsPart(t *testing.T) {
	for _, list := range []string{
		"- [r]: /x\n  text\n- b\n- c", "1. [r]: /x\nhead\na | b\n--|--\n1 | 2", "- head\n  a | b\n  --|--\n  1 | 2\n- b",
		"- [r]: /x\n\n  text\n- b", "- [r]: /x\n  text\n- b\n\n1. x\n\n2. y",
	} {
		src := "# head\n" + list
		want := full(flat(renderWith(t, src, 60, 1<<30)))
		check(t, full(flat(renderWith(t, src, 60, 1))), want)
	}
}
