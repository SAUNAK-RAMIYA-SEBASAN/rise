package app

import (
	"fmt"
	"math/rand/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/recovery"
)

// Keys that are kept for a moment. Time is simulated, timers included.

type cutAnswer string // stands for the type that Bubble Tea sends

type simEvent struct {
	at  time.Time
	msg tea.Msg
}

type sim struct {
	t      *testing.T
	m      *Model
	clock  time.Time
	events []simEvent
	quit   bool
}

func newSim(t *testing.T, m *Model) *sim {
	s := &sim{t: t, m: m, clock: time.Now().Add(time.Hour)}
	m.now = func() time.Time { return s.clock }
	m.later = func(d time.Duration, msg tea.Msg) tea.Cmd {
		at := s.clock.Add(d)
		switch msg.(type) {
		case answerLate, repeatLate: // the others are not about keys
			s.events = append(s.events, simEvent{at, msg})
		}
		return nil
	}
	return s
}

func (s *sim) do(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case nil:
	case tea.QuitMsg:
		s.quit = true
	case tea.BatchMsg:
		for _, c := range msg {
			s.do(c)
		}
	case clipMsg: // the clipboard takes a while
		s.events = append(s.events, simEvent{s.clock.Add(200 * time.Millisecond), msg})
	default:
		s.send(msg)
	}
}

func (s *sim) send(msg tea.Msg) { _, cmd := s.m.Update(msg); s.do(cmd) }

// pass lets time go by, with every timer that ends in it.
func (s *sim) pass(d time.Duration) {
	end := s.clock.Add(d)
	for {
		next := -1
		for i, e := range s.events {
			if !e.at.After(end) && (next < 0 || e.at.Before(s.events[next].at)) {
				next = i
			}
		}
		if next < 0 {
			break
		}
		e := s.events[next]
		s.events = slices.Delete(s.events, next, next+1)
		if e.at.After(s.clock) {
			s.clock = e.at
		}
		s.send(e.msg)
	}
	s.clock = end
}

func (s *sim) key(r rune) { s.send(tea.KeyPressMsg{Code: r, Text: string(r)}) }

const ms = time.Millisecond

// N in the list, then a text typed at any speed a person can reach, mixed with
// pastes, a slow clipboard, the wheel and answers that never end.
func TestKeptNothingLost(t *testing.T) {
	for seed := range uint64(300) {
		rng := rand.New(rand.NewPCG(seed, 2))
		m, _ := homeModel(t, nil, "a.md")
		s := newSim(t, m)
		s.key('n')
		var want strings.Builder
		var log []string
		for i := range 25 {
			gap := time.Duration(60+rng.IntN(400)) * ms
			if i == 0 {
				gap = time.Duration(150+rng.IntN(500)) * ms
			}
			s.pass(gap)
			what := rng.IntN(20)
			switch {
			case what == 0:
				s.send(tea.PasteMsg{Content: "PASTE"})
				want.WriteString("PASTE")
			case what == 1 && !m.clipBusy && m.waiting.maybe == nil && len(m.waiting.keys) == 0:
				s.do(m.useClipboard(true, func() clipMsg { return clipMsg{text: "CLIP"} }))
				want.WriteString("CLIP")
			case what == 2:
				s.send(cutAnswer("\x1b_Gi=31;O"))
			case what == 3:
				s.send(tea.MouseWheelMsg{X: 5, Y: 5, Button: tea.MouseWheelDown})
			default:
				r := []rune("nnno5;")[rng.IntN(6)]
				if i > 0 && strings.HasSuffix(want.String(), string(r)) && gap < 110*ms {
					s.pass(110 * ms)
				}
				s.key(r)
				want.WriteRune(r)
				what = int(r)
			}
			log = append(log, fmt.Sprintf("%v:%d", gap, what))
		}
		s.pass(3 * time.Second)
		if got := m.ed.Text(); got != want.String() {
			t.Fatalf("seed %d: typed %q, got %q\n%v", seed, want.String(), got, log)
		}
	}
}

// Text that a program types, or that waited while rise was busy.
func TestKeptTypedByProgram(t *testing.T) {
	m, _ := homeModel(t, nil, "a.md")
	s := newSim(t, m)
	s.key('n')
	for _, r := range "no news" {
		s.pass(5 * ms)
		s.key(r)
	}
	s.pass(time.Second)
	if got := m.ed.Text(); got != "no news" {
		t.Errorf("typed no news, got %q", got)
	}
}

// Keyboards can be set to repeat slowly.
func TestKeptSlowRepeat(t *testing.T) {
	for _, every := range []time.Duration{33 * ms, 90 * ms, 110 * ms, 140 * ms, 200 * ms, 500 * ms} {
		m, _ := homeModel(t, nil, "a.md")
		m.Keyboard(500*ms, every)
		s := newSim(t, m)
		s.key('n')
		s.pass(500 * ms)
		for range 6 {
			s.key('n')
			s.pass(every)
		}
		s.pass(time.Second)
		if got := m.ed.Text(); got != "" {
			t.Errorf("repeating every %v: typed %q", every, got)
		}
	}
}

// A key typed into the text must not answer a question that came afterwards.
func TestKeptKeptKeyAnswers(t *testing.T) {
	m, p := open(t, "base")
	press(t, m, "1")
	s := newSim(t, m)
	outside(t, p, "theirs, and nobody has noticed")
	s.send(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
	s.pass(time.Second)
	_, save := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"}) // save, and then quit
	if m.dialog != dialogWait {
		t.Fatalf("setup: dialog %v", m.dialog)
	}
	s.send(cutAnswer("\x1b_Gi=31;O"))
	s.key('o') // while it is saving, where keys do nothing
	s.pass(50 * ms)
	s.do(save)
	if m.dialog != dialogConflict {
		t.Fatalf("setup: dialog %v", m.dialog)
	}
	s.pass(2 * time.Second)
	if got := disk(t, p); got != "theirs, and nobody has noticed" {
		t.Errorf("a letter typed before the question answered it: the disk holds %q", got)
	}
	if m.ed.Text() != "1obase" {
		t.Logf("the text is %q", m.ed.Text())
	}
}

// The window is closed while keys are kept.
func TestKeptClosedWindow(t *testing.T) {
	root := filepath.Join(t.TempDir(), "recovery")
	m, _ := open(t, "")
	m.Protect(root)
	s := newSim(t, m)
	s.send(cutAnswer("\x1b_Gi=31;O"))
	for _, r := range "words" {
		s.pass(100 * ms)
		s.key(r)
	}
	m.Finish()
	m = newModel()
	m.Protect(root)
	if m.found == nil || len(m.found.Copies) == 0 {
		t.Error("nothing was kept of the text")
		return
	}
	defer crash(m)
	var c recovery.Copy = m.found.Copies[0]
	if got, _ := c.Text(); got != "words" {
		t.Errorf("kept %q", got)
	}
}

// The quit key comes while a letter is kept.
func TestKeptQuitWithKept(t *testing.T) {
	for _, cut := range []bool{false, true} {
		m, _ := homeModel(t, nil, "a.md")
		s := newSim(t, m)
		s.key('n')
		s.pass(300 * ms)
		if cut {
			s.send(cutAnswer("\x1b_Gi=31;O"))
		}
		s.key('n')
		s.pass(20 * ms)
		s.send(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
		if s.quit || m.dialog != dialogUnsaved || m.ed.Text() != "n" {
			t.Errorf("cut %v: quit %v, dialog %v, text %q", cut, s.quit, m.dialog, m.ed.Text())
		}
	}
}

// Clicks at a steady pace after a file was opened by a double click.
func TestKeptClicksAfterDouble(t *testing.T) {
	m, dir := homeModel(t, nil, "a.md", "b.md")
	write(t, filepath.Join(dir, "a.md"), strings.Repeat("- [ ] a box that is long enough\n", 30))
	s := newSim(t, m)
	click := func(y int) {
		s.send(tea.MouseClickMsg{X: 6, Y: y, Button: tea.MouseLeft})
		s.send(tea.MouseReleaseMsg{X: 6, Y: y, Button: tea.MouseLeft})
	}
	click(4)
	s.pass(150 * ms)
	click(4)
	for i := range 5 {
		s.pass(450 * ms)
		click(5 + i) // five different boxes
	}
	if n := strings.Count(m.ed.Text(), "[x]"); n < 4 {
		t.Errorf("%d of 5 clicks on different boxes did something, over 2 seconds", n)
	}
}

// What somebody types right after Esc is not an answer, and never lost.
func TestTypedAfterEsc(t *testing.T) {
	for _, text := range []string{"[my link](a.md)", "[1] and [10]", "[?] what", "[x] done", "[^1]: note", "[1;2] range", "]", "](b)", "P", "Plan", "_Great_", "_a_", "P1 first", "[", "[2026 was]", "[?maybe]", "[<br>]"} {
		m := newModel()
		s := newSim(t, m)
		s.send(tea.KeyPressMsg{Code: tea.KeyEscape})
		for _, r := range text {
			s.pass(40 * ms)
			s.key(r)
		}
		s.pass(time.Second)
		if got := m.ed.Text(); got != text {
			t.Errorf("typed %q, got %q", text, got)
		}
	}
}

func afterEsc(t *testing.T, text string, gap time.Duration) string {
	m := newModel()
	s := newSim(t, m)
	for _, r := range "\x1b" + text {
		s.pass(gap)
		if r == '\x1b' {
			s.send(tea.KeyPressMsg{Code: tea.KeyEscape})
		} else {
			s.key(r)
		}
	}
	s.pass(3 * time.Second)
	return m.ed.Text()
}

func TestKeptAfterEsc(t *testing.T) {
	for _, text := range []string{"[1;a]", "[0;x]", "[1;n] matrix", "[2;3H]", "[10;20m]", "[?1;b]", "[<1>x", "[;a", "[1:2]", "[12:30m", "P1$r", "]1;x", "_G", "[1;~", "[>1", "[3;4)", "[1,2;a]"} {
		for _, gap := range []time.Duration{5 * ms, 150 * ms} {
			if got := afterEsc(t, text, gap); got != text {
				t.Errorf("Esc, then %q with %v between the keys: got %q", text, gap, got)
			}
		}
	}
}

// N is held, and rise is busy for a moment in between.
func TestKeptHiccup(t *testing.T) {
	m, _ := homeModel(t, nil, "a.md")
	m.Keyboard(500*ms, 33*ms)
	s := newSim(t, m)
	s.key('n')
	s.pass(500 * ms)
	for i := range 20 {
		s.key('n')
		if i == 5 {
			s.pass(130 * ms)
		}
		s.pass(33 * ms)
	}
	s.pass(time.Second)
	if got := m.ed.Text(); got != "" {
		t.Errorf("one pause of 163 ms while N is held: typed %q", got)
	}
}

// Two answers are kept in doubt, and the second meets another question.
func TestTwoKeptAnswers(t *testing.T) {
	m, dir := openMany(t, "a.md", "b.md")
	press(t, m, "alt+1", "1", "alt+2", "2")
	s := newSim(t, m)
	s.send(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
	if m.dialog != dialogUnsaved {
		t.Fatalf("setup: dialog %v", m.dialog)
	}
	s.pass(time.Second)
	s.send(cutAnswer("\x1b_Gi=31;O"))
	s.key('d')
	s.pass(300 * ms)
	s.key('s')
	s.pass(2 * time.Second)
	t.Logf("quit %v, dialog %v, a %q, b %q", s.quit, m.dialog, disk(t, filepath.Join(dir, "a.md")), disk(t, filepath.Join(dir, "b.md")))
	if s.quit || disk(t, filepath.Join(dir, "a.md"))+disk(t, filepath.Join(dir, "b.md")) != "text of a.mdtext of b.md" {
		t.Error("S, pressed at the first question, answered the second, which nobody had seen")
	}
}

// The window gets the focus, or an arrow is pressed, and the code is cut.
func TestCutKey(t *testing.T) {
	for _, c := range []struct {
		text string
		gap  time.Duration
		want string
	}{{"[I", 0, ""}, {"[O", 0, ""}, {"[A", 0, ""}, {"[I", 40 * ms, "[I"}, {"[I", 150 * ms, "[I"}, {"[Important", 150 * ms, "[Important"}, {"[Important", 5 * ms, "[Important"}} {
		if got := afterEsc(t, c.text, c.gap); got != c.want {
			t.Errorf("Esc, then %q with %v between the keys: got %q", c.text, c.gap, got)
		}
	}
}
