package editor

// selection is a caret and the other end of the selected text. They are equal
// when nothing is selected.
type selection struct{ anchor, caret int }

func (s selection) bounds() (lo, hi int) {
	return min(s.anchor, s.caret), max(s.anchor, s.caret)
}

// change is one edit: old was replaced by new at off.
type change struct {
	off           int
	old, new      string
	before, after selection
	joins         bool   // undone and redone together with the change before it
	state         uint64 // names the text as it is after this change
}

// history is the undo and redo stacks. Every text the user can reach by undo
// or redo has its own state number, which is never used again, so a saved text
// that was discarded can never be mistaken for the current one.
type history struct {
	done, undone []change // undone has the next one to redo last
	version      uint64   // grows with every text change
	saved        uint64   // state last written to disk
	first        uint64   // state before the first change
	// Undo and redo return to an earlier state under a new version.
	alias map[uint64]uint64
}

func newHistory() history {
	return history{version: 1, saved: 1, first: 1, alias: map[uint64]uint64{}}
}

func (h *history) state() uint64 {
	if len(h.done) == 0 {
		return h.first
	}
	return h.done[len(h.done)-1].state
}

func (h *history) push(c change) {
	h.version++
	c.state = h.version
	if h.state() == h.saved {
		c.joins = false // undo must be able to stop at the saved text
	}
	h.done = append(h.done, c)
	h.undone = nil
}

// undo moves one group to the redo stack and returns it in the order the
// changes must be reverted.
func (h *history) undo() []change {
	n := len(h.undone)
	for len(h.done) > 0 {
		c := h.done[len(h.done)-1]
		h.done = h.done[:len(h.done)-1]
		h.undone = append(h.undone, c)
		if !c.joins {
			break
		}
	}
	h.moved(len(h.undone) > n)
	return h.undone[n:]
}

// redo is the opposite of undo.
func (h *history) redo() []change {
	n := len(h.done)
	for len(h.undone) > 0 {
		c := h.undone[len(h.undone)-1]
		if len(h.done) > n && !c.joins {
			break
		}
		h.undone = h.undone[:len(h.undone)-1]
		h.done = append(h.done, c)
	}
	h.moved(len(h.done) > n)
	return h.done[n:]
}

func (h *history) moved(changed bool) {
	if changed {
		h.version++
		h.alias[h.version] = h.state()
	}
}

func (h *history) dirty() bool { return h.state() != h.saved }

// markSaved records that the text of version v is on disk. The change after it
// starts a new undo group, so undo can stop exactly there.
func (h *history) markSaved(v uint64) {
	if v == 0 || v > h.version {
		return
	}
	if s, ok := h.alias[v]; ok {
		v = s
	}
	h.saved = v
	if v == h.first && len(h.done) > 0 {
		h.done[0].joins = false
	}
	for i := len(h.done) - 1; i > 0; i-- {
		if h.done[i-1].state == v {
			h.done[i].joins = false
			return
		}
	}
	for i := range h.undone {
		before := h.state()
		if i+1 < len(h.undone) {
			before = h.undone[i+1].state
		}
		if before == v {
			h.undone[i].joins = false
			return
		}
	}
}
