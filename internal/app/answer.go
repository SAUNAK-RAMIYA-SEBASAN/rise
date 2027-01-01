package app

import (
	"reflect"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// This file decides about key presses that may not be what they seem. They are
// kept for a moment, and passed on if the doubt was wrong, so that nothing the
// user types is lost.

// waiting holds the keys in doubt.
type waiting struct {
	// An answer of the terminal about itself. Bubble Tea waits 50 ms for the
	// rest of one that has begun. What comes later arrives as key presses.
	start    string
	sure     bool // that it is one
	keys     []kept
	keyAt    time.Time // when the last of them came
	ended    bool      // it may be whole; more keys at once would say it is text
	answerID int

	// A key that did its work in a dialog or in the file list. If it is held, it
	// must not go on in the text below. The first repeat comes as late as a
	// second press would, and a single one could be text that a program types.
	// The next ones come faster than anybody types the same letter.
	done   string
	doneAt time.Time
	maybe  tea.Msg
	again  bool // it does repeat
	keyID  int
}

const (
	answerTime = time.Second            // for a whole answer
	pieceTime  = 50 * time.Millisecond  // between two keys that come in one piece
	endTime    = 150 * time.Millisecond // before ESC \, since Bubble Tea waits after an ESC
	shortTime  = 15 * time.Millisecond  // for a code of one letter, which overlapping fingers could type
)

// Keyboard tells how long a held key takes until it repeats, and then between
// two repeats. 0 means unknown.
func (m *Model) Keyboard(delay, every time.Duration) {
	m.heldTime = max(700*time.Millisecond, delay*5/4)
	m.repeatTime = max(100*time.Millisecond, every*3/2)
}

type (
	answerLate struct{ id int }
	repeatLate struct{ id int }
)

// sort returns the messages to handle now, in order.
func (m *Model) sort(msg tea.Msg) (now []tea.Msg, cmd tea.Cmd) {
	rest, cmd := m.answers(msg)
	for _, msg := range rest {
		out, c := m.repeats(msg)
		now, cmd = append(now, out...), tea.Batch(cmd, c)
	}
	return now, cmd
}

func (m *Model) answers(msg tea.Msg) ([]tea.Msg, tea.Cmd) {
	w := &m.waiting
	switch msg := msg.(type) {
	case answerLate:
		if msg.id == w.answerID {
			if w.ended {
				w.forget()
			}
			return m.giveBack(), nil
		}
		return nil, nil
	case tea.PasteMsg, tea.MouseClickMsg:
		return m.giveBack(msg), nil
	case tea.KeyPressMsg:
		name := msg.String()
		if w.start == "" {
			// Cut after the first or the second byte, it looks like one of these.
			if s := (map[string]string{"esc": "\x1b", "alt+[": "\x1b[", "alt+]": "\x1b]", "alt+_": "\x1b_", "alt+P": "\x1bP", "alt+shift+p": "\x1bP"})[name]; s != "" {
				return []tea.Msg{msg}, m.expect(s, false)
			}
			return []tea.Msg{msg}, nil
		}
		gap := m.now().Sub(w.keyAt)
		if w.ended && gap > pieceTime {
			w.forget()
			return m.answers(msg)
		}
		next := msg.Text
		switch name {
		case "alt+\\":
			next = "\x1b\\"
		case "esc":
			next = "\x1b"
		case "ctrl+g":
			next = "\a"
		case "space":
			next = " "
		}
		s := w.start + next
		limit := pieceTime // nobody is that fast
		if strings.HasPrefix(next, "\x1b") || strings.HasSuffix(w.start, "\x1b") {
			limit = endTime
		}
		typed := !w.sure && len(w.keys) > 0 && gap > limit
		switch {
		case !w.sure && gap <= shortTime && !w.ended && len(w.keys) == 1 && len(s) == 3 && s[1] == '[' && strings.Contains("ABCDFHIO", next):
			// A key such as an arrow, or that the window has the focus.
			w.start, w.keys, w.keyAt, w.ended = s, append(w.keys, kept{msg, m.place()}), m.now(), true
			w.answerID++
			return nil, m.later(pieceTime, answerLate{w.answerID})
		case next == "" || typed || w.ended || !answerLike(s, w.sure):
			back := m.giveBack()
			again, cmd := m.answers(msg) // it can be the start of one itself
			return append(back, again...), cmd
		case finished(s):
			w.forget()
			return nil, nil
		}
		w.start, w.keys, w.keyAt = s, append(w.keys, kept{msg, m.place()}), m.now()
		return nil, nil
	default:
		// The type is in a package that Bubble Tea does not pass on.
		if v := reflect.ValueOf(msg); v.Kind() == reflect.String {
			if s := v.String(); len(s) > 2 && s[0] == '\x1b' && answerLike(s, true) && !finished(s) {
				return m.giveBack(), m.expect(s, true)
			}
		}
		return []tea.Msg{msg}, nil
	}
}

// giveBack returns the kept keys, and more after them. A key must not reach
// anything that was not there when it was pressed, such as a new question.
func (m *Model) giveBack(more ...tea.Msg) []tea.Msg {
	w := &m.waiting
	var out []tea.Msg
	for _, k := range w.keys {
		if k.place == m.place() {
			out = append(out, k.msg)
		}
	}
	w.forget()
	return append(out, more...)
}

func (w *waiting) forget() { w.start, w.keys, w.ended = "", nil, false }

// place is what has the keyboard.
type place struct {
	dialog   dialog
	question int
	home     bool
}

func (m *Model) place() place { return place{m.dialog, m.question, m.atHome} }

type kept struct {
	msg   tea.Msg
	place place
}

func (m *Model) expect(start string, sure bool) tea.Cmd {
	w := &m.waiting
	w.answerID++
	w.start, w.sure = start, sure
	return m.later(answerTime, answerLate{w.answerID})
}

const digits = "0123456789"

// answerLike reports whether s can be an answer, or the start of one. If it is
// not sure that an answer has begun, s must look like one in every detail,
// because somebody may have pressed Esc and typed a bracket.
func answerLike(s string, sure bool) bool {
	if len(s) < 2 {
		return true
	}
	rest := s[2:]
	switch s[1] {
	case '[':
		mark := rest != "" && strings.IndexByte("?<>", rest[0]) >= 0
		if mark {
			rest = rest[1:]
		}
		if rest == "" {
			return true
		}
		body, end := rest[:len(rest)-1], rest[len(rest)-1]
		if strings.Trim(body, digits+";:$") != "" || end == ':' && !sure {
			return false
		}
		if strings.IndexByte(digits+";:$", end) >= 0 {
			return sure || body != "" || end != ';' && end != '$'
		}
		if sure {
			return end|0x20 >= 'a' && end|0x20 <= 'z' || end == '~'
		}
		// What the answers to the questions of rise end in.
		return body != "" && (mark || strings.Contains(body, ";")) && (strings.IndexByte("yuct", end) >= 0 || s[2] == '<' && end|0x20 == 'm')
	case ']':
		n := strings.TrimLeft(rest, digits)
		if n == "" {
			return true
		}
		if n[0] != ';' || len(n) == len(rest) {
			return false
		}
	case 'P':
		n := strings.TrimLeft(rest, digits)
		if n == "" {
			return true
		}
		if strings.IndexByte(">+$|", n[0]) < 0 || n[0] == '>' && len(n) > 1 && n[1] != '|' {
			return false
		}
	case '_':
		if rest != "" && rest[0] != 'G' {
			return false
		}
	default:
		return false
	}
	// ESC can only be the start of the end.
	i := strings.IndexByte(rest, '\x1b')
	return i < 0 || rest[i:] == "\x1b" || rest[i:] == "\x1b\\"
}

func finished(s string) bool {
	if len(s) < 3 {
		return false
	}
	if s[1] == '[' {
		return s[len(s)-1] >= '@'
	}
	return strings.HasSuffix(s, "\x1b\\") || strings.HasSuffix(s, "\a")
}

func (m *Model) repeats(msg tea.Msg) ([]tea.Msg, tea.Cmd) {
	w := &m.waiting
	inText := m.dialog == dialogNone && !m.atHome
	giveBack := func(more ...tea.Msg) []tea.Msg {
		k := w.maybe
		w.done, w.maybe, w.again = "", nil, false
		if k != nil && inText {
			return append([]tea.Msg{k}, more...)
		}
		return more
	}
	switch msg := msg.(type) {
	case repeatLate:
		if msg.id == w.keyID && w.maybe != nil {
			return giveBack(), nil
		}
		return nil, nil
	case tea.PasteMsg, tea.MouseClickMsg:
		if w.maybe != nil {
			return giveBack(msg), nil
		}
	case tea.KeyPressMsg:
		name, now := msg.String(), m.now()
		gap := now.Sub(w.doneAt)
		switch {
		case !inText:
			w.done, w.doneAt, w.maybe, w.again = name, now, nil, false
		case w.done == "":
		case name == w.done && (msg.IsRepeat || (w.again || w.maybe != nil) && gap < m.repeatTime):
			w.doneAt, w.maybe, w.again = now, nil, true
			return nil, nil
		case name == w.done && w.maybe == nil && gap < m.heldTime: // also after a hiccup
			w.keyID++
			w.doneAt, w.maybe, w.again = now, msg, false
			return nil, m.later(m.repeatTime*3/2, repeatLate{w.keyID})
		default:
			return giveBack(msg), nil
		}
	}
	return []tea.Msg{msg}, nil
}

// typeKept puts the keys that are still kept into the text, when the program
// ends.
func (m *Model) typeKept() {
	if m.waiting.ended {
		m.waiting.forget()
	}
	keys := m.giveBack()
	if k := m.waiting.maybe; k != nil {
		keys = append([]tea.Msg{k}, keys...)
		m.waiting.maybe = nil
	}
	if m.quitting || m.dialog != dialogNone || m.atHome || m.mode != modeEdit || m.activeInput() != nil {
		return
	}
	for _, k := range keys {
		if k, ok := k.(tea.KeyPressMsg); ok && k.Text != "" {
			m.ed.Update(k)
		}
	}
}
