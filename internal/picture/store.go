package picture

import (
	"image"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
)

// budget is how much memory the pictures that are kept may take together.
const budget = 32 << 20

// Picture is what is known about an image. It never changes.
type Picture struct {
	Image         *image.RGBA // nil if it cannot be shown, or was dropped to save memory
	Width, Height int         // in pixels, before scaling; 0 if it cannot be shown
	Problem       string      // why, unless that is obvious
	Bytes         int64       // the size of a video or sound, which is never read
}

type key struct{ dir, target string }

type entry struct {
	Picture
	shared     *Picture // the same, as handed out
	size       int64    // of the file
	mod        time.Time
	boxW, boxH int  // what it was scaled for
	stale      bool // the file may have changed
	frame      int  // when it was last on the screen
}

// Store keeps pictures by the file they are in and the target written there.
// It is safe for concurrent use.
type Store struct {
	decoding sync.Mutex // one at a time, since each may need a lot of memory
	mu       sync.Mutex
	entries  map[key]*entry
	bytes    int
	frame    int
}

// NewStore returns an empty store.
func NewStore() *Store { return &Store{entries: map[key]*entry{}} }

// Source is a view of a store for one document.
type Source struct {
	Store *Store
	Dir   string // of the document, or "" if it has no file yet
	// The largest size in pixels a picture is shown at.
	Width, Height int
	// The size of a terminal cell in pixels.
	CellWidth, CellHeight int
	Rows                  int // the tallest a picture may be, in cells
}

// Get returns what is known about a target, or nil if it was never loaded.
func (s *Source) Get(target string) *Picture {
	s.Store.mu.Lock()
	defer s.Store.mu.Unlock()
	if e := s.Store.entries[key{s.Dir, target}]; e != nil {
		return e.shared
	}
	return nil
}

// Show is Get for a picture that is on the screen now, so that it is not
// dropped. NextFrame must be called before the first one of each screen.
func (s *Source) Show(target string) *Picture {
	s.Store.mu.Lock()
	defer s.Store.mu.Unlock()
	e := s.Store.entries[key{s.Dir, target}]
	if e == nil {
		return nil
	}
	e.frame = s.Store.frame
	return e.shared
}

// NextFrame starts a new screen.
func (s *Source) NextFrame() {
	s.Store.mu.Lock()
	defer s.Store.mu.Unlock()
	s.Store.frame++
}

// Need reports whether Load would bring something new. What is not visible
// only counts while there is room, or pictures would replace each other
// forever. cells is how wide it is shown, or 0 for as wide as possible.
func (s *Source) Need(target string, visible bool, cells int) bool {
	s.Store.mu.Lock()
	defer s.Store.mu.Unlock()
	e := s.Store.entries[key{s.Dir, target}]
	switch {
	case e == nil || e.stale && visible:
		return true
	case e.Width == 0:
		return false
	case e.Image == nil:
		return visible || s.Store.bytes < budget/2
	}
	small := e.Image.Rect.Dx() < e.Width || e.Image.Rect.Dy() < e.Height
	return visible && small && (s.width(cells) > e.boxW+e.boxW/8 || s.Height > e.boxH+e.boxH/8)
}

// Recheck makes visible pictures load again if their files have changed.
func (s *Store) Recheck() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.entries {
		e.stale = true
	}
}

// width returns the width in pixels to load a picture for. Small ones in a table
// would take far too much memory in full size.
func (s *Source) width(cells int) int {
	if cells <= 0 {
		return s.Width
	}
	return min(cells*max(s.CellWidth, 1), s.Width)
}

// Load reads the picture of a target. It blocks, so call it in the background.
func (s *Source) Load(target string, cells int) {
	st := s.Store
	st.decoding.Lock()
	defer st.decoding.Unlock()
	k := key{s.Dir, target}
	next := &entry{boxW: max(s.width(cells), 1), boxH: max(s.Height, 1)}
	path, problem := s.resolve(target)
	next.Problem = problem
	if platform.MediaKind(target) != "" {
		if info, err := os.Lstat(path); path != "" && err == nil {
			next.Bytes = max(info.Size(), 1)
		}
	} else if path != "" {
		if info, err := os.Stat(path); err == nil {
			next.size, next.mod = info.Size(), info.ModTime()
		}
		st.mu.Lock()
		old := st.entries[k]
		if old != nil && old.stale && (old.Image != nil || old.Problem == errBroken.Error()) && old.size == next.size && old.mod.Equal(next.mod) {
			old.stale = false
			st.mu.Unlock()
			return
		}
		st.mu.Unlock()
		var err error
		if next.Image, next.Width, next.Height, err = decode(path, next.boxW, next.boxH); err != nil {
			next.Picture = Picture{Problem: err.Error()}
		}
	}
	st.put(k, next)
}

// resolve finds the file of a target. Web addresses and embedded data are
// left alone without a word, since their text says enough.
func (s *Source) resolve(target string) (path, problem string) {
	lower := strings.ToLower(target)
	if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "//") ||
		strings.HasPrefix(target, `\\`) || strings.HasPrefix(lower, "data:") {
		return "", ""
	}
	if s.Dir == "" {
		return "", "save this file first"
	}
	find, kind := platform.LocalImage, "images"
	if platform.MediaKind(target) != "" {
		find, kind = platform.LocalMedia, "files"
	}
	path, err := find(s.Dir, target)
	switch err {
	case nil:
		return path, ""
	case platform.ErrUnsafeLink:
		if name, _, _ := strings.Cut(target, "?"); kind == "images" && !platform.IsImageName(name) {
			return "", errKind.Error()
		}
		return "", "only " + kind + " with a relative path are " + map[string]string{"images": "shown", "files": "opened"}[kind]
	}
	return "", "not found"
}

func (s *Store) put(k key, e *entry) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if old := s.entries[k]; old != nil {
		s.bytes -= old.memory()
		e.frame = old.frame
	}
	p := e.Picture
	e.shared = &p
	s.entries[k] = e
	s.bytes += e.memory()
	for s.bytes > budget {
		var oldest *entry
		for _, o := range s.entries {
			if o != e && o.Image != nil && o.frame < s.frame-1 && (oldest == nil || o.frame < oldest.frame) {
				oldest = o
			}
		}
		if oldest == nil {
			break // all of it is on the screen
		}
		s.bytes -= oldest.memory()
		oldest.Image = nil
		p := oldest.Picture // its size stays, so that nothing moves
		oldest.shared = &p
	}
}

func (e *entry) memory() int {
	if e.Image == nil {
		return 0
	}
	return len(e.Image.Pix)
}

// Cells returns the size in cells of a picture shown in at most width columns.
func (s *Source) Cells(p *Picture, width int) (cols, rows int) {
	cw, ch := max(s.CellWidth, 1), max(s.CellHeight, 1)
	scale := min(1, float64(width*cw)/float64(p.Width), float64(max(s.Rows, 1)*ch)/float64(p.Height))
	up := func(px float64, cell, most int) int {
		n := int(px*scale/float64(cell) + 0.999)
		return min(max(n, 1), max(most, 1))
	}
	return up(float64(p.Width), cw, width), up(float64(p.Height), ch, s.Rows)
}
