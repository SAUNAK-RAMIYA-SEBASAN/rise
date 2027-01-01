// Package config keeps the user's settings and the list of recent files.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
)

// MaxRecent is how many recent files are remembered.
const MaxRecent = 10

// maxSize guards against reading a huge file by mistake.
const maxSize = 1 << 20

// Config holds the settings. The zero value is not useful; see Default.
type Config struct {
	LineNumbers bool `json:"line_numbers"`
	Colors      bool `json:"colors"`     // color Markdown in Edit and code in Preview
	TextWidth   int  `json:"text_width"` // widest text column in Preview
	Images      bool `json:"images"`     // show pictures in Preview, not only their text
	AutoSave    bool `json:"auto_save"`
	RestoreTabs bool `json:"restore_tabs"` // open the last tabs again when started without a file
}

// Default returns the settings used when nothing else is said.
func Default() Config {
	return Config{LineNumbers: true, Colors: true, TextWidth: 100, Images: true, RestoreTabs: true}
}

func (c *Config) check() error {
	if c.TextWidth < 20 || c.TextWidth > 1000 {
		return fmt.Errorf("text_width must be from 20 to 1000, not %d", c.TextWidth)
	}
	return nil
}

// Store reads and writes both files in Dir. With an empty Dir it remembers
// nothing and never fails.
type Store struct {
	Dir string
	mu  sync.Mutex
}

// UserStore returns the store in the user's own settings folder.
func UserStore() *Store {
	dir, err := os.UserConfigDir()
	if err != nil {
		return &Store{}
	}
	return &Store{Dir: filepath.Join(dir, "rise")}
}

// Path returns where the settings are kept, or "".
func (s *Store) Path() string {
	if s.Dir == "" {
		return ""
	}
	return filepath.Join(s.Dir, "config.json")
}

// Load returns the settings. If the file is damaged it returns the defaults
// and an error. Settings the file leaves out keep their default.
func (s *Store) Load() (Config, error) {
	c := Default()
	if s.Dir == "" {
		return c, nil
	}
	data, err := read(s.Path())
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err == nil {
		err = json.Unmarshal(data, &c)
	}
	if err == nil {
		err = c.check()
	}
	if err != nil {
		return Default(), fmt.Errorf("settings not used: %w", err)
	}
	return c, nil
}

// Update applies change to the settings on disk, so that what another window or
// editor wrote there stays. A damaged file is left alone: it holds something
// the user still has to repair.
func (s *Store) Update(change func(*Config)) error {
	if s.Dir == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, err := s.Load()
	if err != nil {
		return err
	}
	change(&c)
	return s.write(s.Path(), c)
}

// Create writes the settings file if there is none, so it can be edited.
func (s *Store) Create(c Config) error {
	if s.Dir == "" {
		return errors.New("no settings folder on this system")
	}
	if _, err := os.Stat(s.Path()); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return s.write(s.Path(), c)
}

func (s *Store) recentPath() string { return filepath.Join(s.Dir, "recent.json") }

// Recent returns the most recently opened files, newest first. They are not
// checked for existence, since looking could block on a network drive.
func (s *Store) Recent() []string {
	if s.Dir == "" {
		return nil
	}
	data, err := read(s.recentPath())
	if err != nil {
		return nil
	}
	var list []string
	if json.Unmarshal(data, &list) != nil {
		return nil
	}
	list = slices.DeleteFunc(list, func(p string) bool { return !filepath.IsAbs(p) })
	return list[:min(len(list), MaxRecent)]
}

// Touch moves path to the front of the list, or takes it out.
func (s *Store) Touch(path string, keep bool) error {
	if s.Dir == "" || path == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Read again first: another window may have changed the list.
	list := slices.DeleteFunc(s.Recent(), func(p string) bool { return platform.SamePath(p, path) })
	if keep {
		list = slices.Insert(list, 0, path)
	}
	return s.write(s.recentPath(), list[:min(len(list), MaxRecent)])
}

// maxTabs is how many tabs are opened again.
const maxTabs = 30

// Spot is a tab that was open, and the place the user was at.
type Spot struct {
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	Top     int    `json:"top"`
	Preview bool   `json:"preview,omitempty"`
	Failed  int    `json:"failed,omitempty"` // how many starts in a row could not open it
}

// Session is what was open when the program last ended.
type Session struct {
	Tabs   []Spot `json:"tabs"`
	Active int    `json:"active"`
}

func (s *Store) sessionPath() string { return filepath.Join(s.Dir, "session.json") }

// Session returns the last session, or an empty one.
func (s *Store) Session() (out Session) {
	if s.Dir == "" {
		return out
	}
	data, err := read(s.sessionPath())
	if err != nil || json.Unmarshal(data, &out) != nil {
		return Session{}
	}
	out.Tabs = slices.DeleteFunc(out.Tabs, func(t Spot) bool { return !filepath.IsAbs(t.Path) })
	out.Tabs = out.Tabs[:min(len(out.Tabs), maxTabs)]
	for i := len(out.Tabs) - 1; i > 0; i-- { // one tab for each file
		if slices.ContainsFunc(out.Tabs[:i], func(t Spot) bool { return platform.SamePath(t.Path, out.Tabs[i].Path) }) {
			out.Tabs = slices.Delete(out.Tabs, i, i+1)
		}
	}
	return out
}

// SaveSession replaces the last session.
func (s *Store) SaveSession(v Session) error {
	if s.Dir == "" {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.write(s.sessionPath(), v)
}

func read(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err == nil && len(data) > maxSize {
		err = errors.New("the file is too large")
	}
	return data, err
}

func (s *Store) write(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(s.Dir, ".rise-*.tmp")
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = platform.Replace(f.Name(), path)
	}
	if err != nil {
		os.Remove(f.Name())
	}
	return err
}
