package app

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestRandomOrder presses random keys while saves, loads and pastes finish at
// random moments. The app may quit or switch files only when the text is on
// disk, or when Discard or a forced quit was chosen in a visible dialog.
func TestRandomOrder(t *testing.T) {
	quits, opens := 0, 0
	seeds := 150
	if n, err := strconv.Atoi(os.Getenv("RISE_SEEDS")); err == nil {
		seeds = n // for a longer run by hand
	}
	for seed := range uint64(seeds) {
		rng := rand.New(rand.NewPCG(seed, 1))
		m, p := open(t, "a")
		other := filepath.Join(filepath.Dir(p), "b.md")
		os.WriteFile(other, []byte("B"), 0o644)
		var pending []tea.Cmd
		var log []string
		allowed, quit := false, false

		var send func(msg tea.Msg)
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
				path, text := m.file.Path, m.ed.Text()
				_, cmd := m.Update(msg)
				if m.file.Path != path {
					opens++
					if !allowed && disk(t, path) != text {
						t.Fatalf("seed %d: switched files and lost %q: %v", seed, text, log)
					}
					allowed = false
				}
				if cmd != nil {
					pending = append(pending, cmd)
				}
			}
		}
		deliver := func() {
			if len(pending) > 0 {
				i := rng.IntN(len(pending))
				cmd := pending[i]
				pending = append(pending[:i], pending[i+1:]...)
				send(cmd())
			}
		}
		letter := func(r rune) { send(tea.KeyPressMsg{Code: r, Text: string(r)}) }

		for step := 0; step < 80 && !quit; step++ {
			switch n := rng.IntN(20); {
			case n < 9:
				deliver()
			case n < 12:
				r := rune("dsxcqD"[rng.IntN(6)])
				log = append(log, string(r))
				if m.dialog == dialogUnsaved && !m.clipBusy && (r == 'd' || r == 'D') {
					allowed = true
				}
				letter(r)
			case n < 14:
				log = append(log, "ctrl+s")
				send(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			case n < 15:
				log = append(log, "ctrl+q")
				if m.dialog == dialogWait && m.then.quit {
					allowed = true
				}
				send(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
			case n < 16:
				log = append(log, "esc")
				if !m.clipBusy && !m.quitting {
					allowed = false
				}
				send(tea.KeyPressMsg{Code: tea.KeyEscape})
			case n < 18:
				if m.dialog == dialogNone && !m.clipBusy {
					log = append(log, "paste")
					text := string(rune('0' + step%10))
					send(m.useClipboard(true, func() clipMsg { return clipMsg{text: text, seq: 1} })())
				}
			case n < 19:
				if m.clipBusy {
					log = append(log, "timeout")
					send(clipTimeoutMsg(m.clipID))
				}
			default:
				if m.dialog == dialogNone && !m.clipBusy && m.file.Path == p {
					log = append(log, "open")
					if cmd := m.openLink("b.md"); cmd != nil {
						pending = append(pending, cmd)
					}
				}
			}
		}
		if quit {
			quits++
			if text := m.ed.Text(); !allowed && disk(t, m.file.Path) != text {
				t.Fatalf("seed %d: quit and lost %q: %v", seed, text, log)
			}
			continue
		}
		// Nothing may stay stuck: settle, then edit, save and quit normally.
		for len(pending) > 0 {
			deliver()
		}
		send(tea.KeyPressMsg{Code: tea.KeyEscape})
		letter('!')
		want := m.ed.Text()
		send(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		for len(pending) > 0 {
			deliver()
		}
		if !quit && disk(t, m.file.Path) != want {
			t.Fatalf("seed %d: cannot save any more: %v", seed, log)
		}
		send(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
		for len(pending) > 0 {
			deliver()
		}
		if !quit {
			t.Fatalf("seed %d: cannot quit any more: %v", seed, log)
		}
	}
	if quits < 20 || opens < 5 {
		t.Fatalf("too little happened: %d quits, %d files opened", quits, opens)
	}
	t.Logf("%d quits, %d files opened", quits, opens)
}
