// Package mdfind looks for the Markdown files in a folder and those below it.
// It reads names only, never what is in a file.
package mdfind

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
)

const (
	MaxFiles = 5000
	maxDepth = 12
	maxDirs  = 50_000 // waiting to be read
	chunk    = 256    // entries read at once
)

// MaxTime is how long one search may take.
var MaxTime = 5 * time.Second

// File is a file that was found. Its name can hold any character.
type File struct {
	Path string // relative to the folder of the search
	Mod  time.Time
}

// Limit says why a search ended early.
type Limit int

const (
	None Limit = iota
	Files
	Time
	Deep // some folders were too deep, or too many
)

type folder struct {
	path  string
	depth int
}

// Search goes through the folders level by level, so the nearest files come
// first. Use it from one goroutine at a time.
type Search struct {
	root  string
	queue []folder
	open  *os.File
	at    folder // the one that is open
	found int
	spent time.Duration
	limit Limit
	err   error
}

// New starts a search in root. Nothing is read before Next.
func New(root string) *Search {
	return &Search{root: root, queue: []folder{{}}}
}

// Next goes on for about as long as given, but always gets a bit further. It returns the files found in that
// time, and whether the search is over.
func (s *Search) Next(about time.Duration) (files []File, done bool) {
	start := time.Now()
	defer func() {
		if s.spent += time.Since(start); !done && s.spent >= MaxTime {
			s.limit, done = Time, true
		}
		if done {
			s.Close()
		}
	}()
	// The first round always runs, or a short time would never lead anywhere.
	for first := true; (first || time.Since(start) < about) && s.spent+time.Since(start) < MaxTime; first = false {
		if s.open == nil {
			if len(s.queue) == 0 {
				return files, true
			}
			s.at, s.queue = s.queue[0], s.queue[1:]
			f, err := os.Open(filepath.Join(s.root, s.at.path))
			if err != nil {
				s.failed(err)
				continue
			}
			s.open = f
		}
		entries, err := s.open.ReadDir(chunk)
		for _, e := range entries {
			if f, ok := s.entry(e); ok {
				files = append(files, f)
				if s.found++; s.found == MaxFiles {
					s.limit = Files
					return files, true
				}
			}
		}
		if err != nil || len(entries) == 0 {
			if err != nil && err != io.EOF {
				s.failed(err)
			}
			s.open.Close()
			s.open = nil
		}
	}
	return files, false
}

// failed notes an error. Only one in the first folder matters, since many
// folders may not be read by everybody.
func (s *Search) failed(err error) {
	if s.at.depth == 0 {
		s.err = err
	}
}

// entry queues a folder, and reports whether e is a file to list. Links are
// left out: they can lead to a server, or round in circles.
func (s *Search) entry(e os.DirEntry) (File, bool) {
	name := e.Name()
	dir := e.IsDir()
	if strings.HasPrefix(name, ".") || dir && strings.EqualFold(name, "node_modules") ||
		!dir && (!e.Type().IsRegular() || !platform.IsMarkdownName(name)) {
		return File{}, false
	}
	info, err := e.Info()
	if err != nil || platform.Hidden(info) {
		return File{}, false
	}
	path := filepath.Join(s.at.path, name)
	if !dir {
		return File{Path: path, Mod: info.ModTime()}, true
	}
	if s.at.depth == maxDepth || len(s.queue) >= maxDirs {
		s.limit = Deep
		return File{}, false
	}
	s.queue = append(s.queue, folder{path, s.at.depth + 1})
	return File{}, false
}

// Limit says why the search ended early, if it did.
func (s *Search) Limit() Limit { return s.limit }

// Err is the reason why the first folder could not be read.
func (s *Search) Err() error { return s.err }

// Close ends the search. Next does it by itself when it is done.
func (s *Search) Close() {
	if s.open != nil {
		s.open.Close()
	}
	s.open, s.queue = nil, nil
}
