package mdfind

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		p := filepath.Join(dir, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// all runs a search to its end and returns the names with slashes.
func all(t *testing.T, s *Search, step time.Duration) []string {
	t.Helper()
	var out []string
	for n := 0; ; n++ {
		files, done := s.Next(step)
		for _, f := range files {
			if f.Mod.IsZero() {
				t.Errorf("%s has no time", f.Path)
			}
			out = append(out, filepath.ToSlash(f.Path))
		}
		if done {
			return out
		}
		if n > 1_000_000 {
			t.Fatal("the search never ends")
		}
	}
}

func TestSearch(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.md", "B.MARKDOWN", "no.txt", "main.go", ".hidden.md", ".git/x.md", "node_modules/p/x.md", "sub/c.md", "sub/deep/d.md", "ä ö.md")
	got := all(t, New(dir), time.Nanosecond) // in the smallest steps
	if len(got) < 5 || got[len(got)-1] != "sub/deep/d.md" {
		t.Errorf("not level by level: %q", got)
	}
	slices.Sort(got)
	if want := []string{"B.MARKDOWN", "a.md", "sub/c.md", "sub/deep/d.md", "ä ö.md"}; !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}

func TestLinksAreNotFollowed(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	write(t, dir, "a.md", "sub/b.md")
	write(t, other, "secret.md")
	link := func(to, at string) bool {
		if os.Symlink(to, at) == nil {
			return true
		}
		// Without rights for links, Windows can still make junctions.
		return runtime.GOOS == "windows" && exec.Command("cmd", "/c", "mklink", "/J", at, to).Run() == nil
	}
	if !link(other, filepath.Join(dir, "out")) || !link(dir, filepath.Join(dir, "sub", "circle")) {
		t.Skip("cannot make links here")
	}
	os.Symlink(filepath.Join(other, "secret.md"), filepath.Join(dir, "file.md"))
	if got := all(t, New(dir), time.Second); !slices.Equal(got, []string{"a.md", "sub/b.md"}) {
		t.Errorf("got %q", got)
	}
}

func TestLimits(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, strings.Repeat("d/", maxDepth)+"in.md", strings.Repeat("d/", maxDepth+1)+"out.md")
	s := New(dir)
	if got := all(t, s, time.Second); len(got) != 1 || !strings.HasSuffix(got[0], "in.md") || s.Limit() != Deep {
		t.Errorf("depth: %q, limit %v", got, s.Limit())
	}

	old := MaxTime
	MaxTime = 0
	s = New(dir)
	if got := all(t, s, time.Second); len(got) != 0 || s.Limit() != Time {
		t.Errorf("time: %q, limit %v", got, s.Limit())
	}
	MaxTime = old

	s = New(filepath.Join(dir, "missing"))
	if got := all(t, s, time.Second); len(got) != 0 || s.Err() == nil {
		t.Errorf("missing folder: %q, %v", got, s.Err())
	}
}
