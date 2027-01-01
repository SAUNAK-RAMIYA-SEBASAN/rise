// Package recovery keeps copies of unsaved text, so that a crash or a closed
// terminal window does not lose it. Every running program has a folder of its
// own and holds a lock in it. A folder whose lock is free belongs to a program
// that has ended, and what is left in it can be offered to the user.
package recovery

import (
	"bufio"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
)

const (
	lockName  = "lock"
	extension = ".copy"
	maxHeader = 1 << 20
	maxText   = 256 << 20 // the editor stops far below this
)

// Copy describes the unsaved text of one tab.
type Copy struct {
	Path   string // empty if the text never had a file
	Format fileio.Format
	Disk   fileio.State // the file the text was based on
	Time   time.Time

	Size int64
	Sum  [sha256.Size]byte
	file string // where this copy is
}

// Session is the folder of this program. It is created when it is first needed.
type Session struct {
	root    string
	mu      sync.Mutex
	dir     string
	release func()
	closed  bool
}

// UserDir returns where copies are kept, or "" if there is no such place.
func UserDir() string {
	dir, err := platform.StateDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "rise", "recovery")
}

// New returns a session that keeps its folder in root. With an empty root it
// keeps nothing.
func New(root string) *Session { return &Session{root: root} }

// Enabled reports whether the session keeps anything.
func (s *Session) Enabled() bool { return s.root != "" }

func (s *Session) open() error {
	if s.dir != "" {
		return nil
	}
	if err := os.MkdirAll(s.root, 0o700); err != nil {
		return err
	}
	var err error
	for range 5 { // another program tidying up may take the lock first
		dir := filepath.Join(s.root, strings.ToLower(rand.Text()[:12]))
		if err = os.Mkdir(dir, 0o700); err != nil {
			continue
		}
		lock := filepath.Join(dir, lockName)
		if s.release, err = platform.Lock(lock); err != nil {
			continue
		}
		// It may have been tidied away just before the lock was ours.
		if _, err = os.Stat(lock); err == nil {
			s.dir = dir
			return nil
		}
		s.release()
	}
	return err
}

func (s *Session) name(id int) string { return filepath.Join(s.dir, strconv.Itoa(id)+extension) }

// Write keeps text as the copy with that id, in place of an earlier one.
func (s *Session) Write(id int, c Copy, text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	if s.root == "" {
		return errors.New("there is no folder for recovery copies")
	}
	if err := s.open(); err != nil {
		return err
	}
	c.Size, c.Sum = int64(len(text)), sha256.Sum256([]byte(text))
	header, err := json.Marshal(c)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(s.dir, "*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(append(header, '\n'))
	if err == nil {
		_, err = io.WriteString(f, text)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = platform.Replace(f.Name(), s.name(id))
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}

// Remove deletes the copy with that id, if there is one.
func (s *Session) Remove(id int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" || s.closed {
		return nil
	}
	if err := os.Remove(s.name(id)); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Take closes s and returns a session that goes on with the same folder. It
// waits for a write that is running, and later ones through s do nothing, so
// that background work cannot replace what is written last.
func (s *Session) Take() *Session {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := &Session{root: s.root, dir: s.dir, release: s.release, closed: s.closed}
	s.closed, s.dir = true, ""
	return next
}

// Only deletes all copies but those with the given ids.
func (s *Session) Only(ids ...int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.dir == "" || s.closed {
		return
	}
	names, _ := filepath.Glob(filepath.Join(s.dir, "*"+extension))
	for _, name := range names {
		if !slices.ContainsFunc(ids, func(id int) bool { return s.name(id) == name }) {
			os.Remove(name)
		}
	}
}

// Close ends the session. Copies that are still there will be found by the
// next program. A write that comes later does nothing.
func (s *Session) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	if s.dir != "" {
		end(s.dir, s.release)
		s.dir = ""
	}
}

// end gives a folder back, and deletes it if no copy is left in it.
func end(dir string, release func()) {
	left, err := filepath.Glob(filepath.Join(dir, "*"+extension))
	empty := err == nil && len(left) == 0
	// While the lock is held nobody else can start to use the folder. Windows
	// cannot delete a file that is held, but there a file somebody else holds
	// by then is safe as well.
	lock := filepath.Join(dir, lockName)
	gone := empty && os.Remove(lock) == nil
	release()
	if empty && !gone {
		os.Remove(lock)
	}
	if empty {
		os.Remove(dir) // fails if something else is in there, which is fine
	}
}

// Found is what programs that have ended left behind. Until Release no other
// program finds the same copies.
type Found struct {
	Copies []Copy // newest first
	dirs   map[string]func()
}

// Find looks for copies in root. It never returns nil.
func Find(root string) *Found {
	f := &Found{dirs: map[string]func(){}}
	if root == "" {
		return f
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return f
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		dir := filepath.Join(root, e.Name())
		release, err := platform.Lock(filepath.Join(dir, lockName))
		if err != nil {
			continue // still running
		}
		// Halves of copies that a crash interrupted.
		halves, _ := filepath.Glob(filepath.Join(dir, "*.tmp"))
		for _, h := range halves {
			os.Remove(h)
		}
		names, _ := filepath.Glob(filepath.Join(dir, "*"+extension))
		found := false
		for _, name := range names {
			if c, err := readHeader(name); err == nil {
				f.Copies = append(f.Copies, c)
				found = true
			}
		}
		if found {
			f.dirs[dir] = release
		} else {
			end(dir, release)
		}
	}
	slices.SortStableFunc(f.Copies, func(a, b Copy) int { return b.Time.Compare(a.Time) })
	return f
}

func readHeader(name string) (Copy, error) {
	f, err := os.Open(name)
	if err != nil {
		return Copy{}, err
	}
	defer f.Close()
	c, _, err := header(f)
	c.file = name
	return c, err
}

func header(f io.Reader) (Copy, *bufio.Reader, error) {
	r := bufio.NewReader(io.LimitReader(f, maxHeader+maxText))
	var c Copy
	line, err := r.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) { // a very long path
		rest, rerr := r.ReadString('\n')
		line, err = append(slices.Clone(line), rest...), rerr
	}
	if err == nil {
		err = json.Unmarshal(line, &c)
	}
	if err == nil && (c.Size < 0 || c.Size > maxText || c.Path != "" && !filepath.IsAbs(c.Path)) {
		err = errors.New("damaged copy")
	}
	return c, r, err
}

// Text reads the text of a copy that Find returned.
func (c Copy) Text() (string, error) {
	f, err := os.Open(c.file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	_, r, err := header(f)
	if err != nil {
		return "", err
	}
	data, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	if int64(len(data)) != c.Size || sha256.Sum256(data) != c.Sum {
		return "", errors.New("the copy is damaged")
	}
	return string(data), nil
}

// Delete deletes some of the copies for good.
func (f *Found) Delete(copies ...Copy) {
	for _, c := range copies {
		os.Remove(c.file)
	}
}

// Release lets other programs find what is left, and tidies up.
func (f *Found) Release() {
	for dir, release := range f.dirs {
		end(dir, release)
	}
	f.dirs, f.Copies = map[string]func(){}, nil
}
