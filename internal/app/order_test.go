package app

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestRandomOrder presses random keys while saves, loads and pastes finish at
// random moments, with up to three tabs. A tab may close, and the app may quit,
// only when the text is on disk, or when Discard or a forced quit was chosen in
// a visible dialog.
func TestRandomOrder(t *testing.T) {
	quits, opens, closes := 0, 0, 0
	seeds := 150
	if n, err := strconv.Atoi(os.Getenv("RISE_SEEDS")); err == nil {
		seeds = n // for a longer run by hand
	}
	for seed := range uint64(seeds) {
		rng := rand.New(rand.NewPCG(seed, 1))
		m, p := open(t, "a")
		dir := filepath.Dir(p)
		os.WriteFile(filepath.Join(dir, "b.md"), []byte("B"), 0o644)
		os.WriteFile(filepath.Join(dir, "c.md"), []byte("C"), 0o644)
		var pending []tea.Cmd
		var log []string
		allowed := map[*tab]bool{} // its text was given up on purpose
		quit := false
		safe := func(when string, u *tab) {
			text := u.ed.Text()
			if allowed[u] || u.file.Path == "" && text == "" {
				return
			}
			if u.file.Path == "" || disk(t, u.file.Path) != text {
				t.Fatalf("seed %d: %s and lost %q: %v", seed, when, text, log)
			}
		}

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
				before := slices.Clone(m.tabs)
				_, cmd := m.Update(msg)
				for _, u := range before {
					if !slices.Contains(m.tabs, u) {
						closes++
						safe("closed", u)
					}
				}
				if len(m.tabs) > len(before) {
					opens++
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
					allowed[m.tab] = true
				}
				letter(r)
			case n < 13:
				k := [][2]rune{{'w', rune(tea.ModCtrl)}, {tea.KeyPgDown, rune(tea.ModCtrl)}}[rng.IntN(2)]
				log = append(log, "ctrl+"+string(k[0]))
				send(tea.KeyPressMsg{Code: k[0], Mod: tea.KeyMod(k[1])})
			case n < 14:
				log = append(log, "ctrl+s")
				send(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
			case n < 15:
				log = append(log, "ctrl+q")
				if rng.IntN(4) == 0 {
					send(slowMsg(m.waitID))
				}
				if m.dialog == dialogWait && m.then.quit && m.slow {
					for _, u := range m.tabs {
						if u.saving {
							allowed[u] = true
						}
					}
				}
				send(tea.KeyPressMsg{Code: 'q', Mod: tea.ModCtrl})
			case n < 16:
				log = append(log, "esc")
				if !m.clipBusy && !m.quitting {
					clear(allowed)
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
				if name := []string{"b.md", "c.md"}[rng.IntN(2)]; m.dialog == dialogNone && !m.clipBusy && m.file.Path != "" {
					log = append(log, "open "+name)
					if cmd := m.openLink(name); cmd != nil {
						pending = append(pending, cmd)
					}
				}
			}
		}
		if quit {
			quits++
			for _, u := range m.tabs {
				safe("quit", u)
			}
			continue
		}
		// Nothing may stay stuck: settle, then edit, save and quit normally.
		for len(pending) > 0 {
			deliver()
		}
		send(tea.KeyPressMsg{Code: tea.KeyEscape})
		if m.file.Path == "" { // every file was closed
			continue
		}
		for i := range m.tabs {
			m.choose(m.tabs[i])
			letter('!')
			if i < len(m.tabs)-1 {
				send(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
				for len(pending) > 0 {
					deliver()
				}
			}
		}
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
	if quits < 20 || opens < 20 || closes < 20 {
		t.Fatalf("too little happened: %d quits, %d files opened, %d closed", quits, opens, closes)
	}
	t.Logf("%d quits, %d files opened, %d closed", quits, opens, closes)
}
