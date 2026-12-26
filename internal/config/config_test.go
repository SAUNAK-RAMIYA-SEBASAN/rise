package config

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestSettings(t *testing.T) {
	s := &Store{Dir: filepath.Join(t.TempDir(), "new", "rise")}
	if c, err := s.Load(); err != nil || c != Default() {
		t.Fatal(c, err)
	}
	c := Default()
	c.TextWidth, c.Colors = 72, false
	if err := s.Update(func(d *Config) { *d = c }); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Load(); err != nil || got != c {
		t.Fatal(got, err)
	}
	os.WriteFile(s.Path(), []byte(`{"text_width": 60}`), 0o600)
	if got, _ := s.Load(); got.TextWidth != 60 || !got.LineNumbers {
		t.Fatalf("left-out settings lost their default: %+v", got)
	}
}

func TestDamagedSettingsAreKept(t *testing.T) {
	for _, bad := range []string{`{"text_width": 60,`, `{"text_width": 0}`, `[]`, `{"colors": "yes"}`} {
		s := &Store{Dir: t.TempDir()}
		os.WriteFile(s.Path(), []byte(bad), 0o600)
		if c, err := s.Load(); err == nil || c != Default() {
			t.Errorf("%s: %+v, %v", bad, c, err)
		}
		if s.Update(func(*Config) {}) == nil || s.Create(Default()) != nil {
			t.Errorf("%s: wrong errors", bad)
		}
		if got, _ := os.ReadFile(s.Path()); string(got) != bad {
			t.Errorf("%s was overwritten with %s", bad, got)
		}
	}
}

func TestRecent(t *testing.T) {
	s := &Store{Dir: t.TempDir()}
	file := func(i int) string { return filepath.Join(s.Dir, fmt.Sprintf("%d.md", i)) }
	for i := range 14 {
		if err := s.Touch(file(i), true); err != nil {
			t.Fatal(err)
		}
	}
	s.Touch(file(8), true)
	s.Touch(file(12), false)
	got := s.Recent()
	if len(got) != 9 || got[0] != file(8) || got[1] != file(13) || got[2] != file(11) {
		t.Fatalf("%q", got)
	}
	os.WriteFile(s.recentPath(), []byte(`["relative.md", 5`), 0o600)
	if got := s.Recent(); len(got) != 0 {
		t.Fatalf("%q", got)
	}
	if err := s.Touch(file(1), true); err != nil || len(s.Recent()) != 1 {
		t.Fatal("a damaged list was not replaced", err)
	}
}

func TestNoFolder(t *testing.T) {
	s := &Store{}
	if s.Touch("/x", true) != nil || s.Recent() != nil || s.Update(func(*Config) {}) != nil || s.Path() != "" {
		t.Fatal("an empty store must do nothing")
	}
}
