package fileio

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, data []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "a.md")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestRoundTripIsByteExact(t *testing.T) {
	cases := map[string][]byte{
		"empty":       {},
		"no newline":  []byte("a"),
		"lf":          []byte("a\nb\n"),
		"crlf":        []byte("a\r\nb\r\n"),
		"mixed":       []byte("a\r\nb\nc\rd"),
		"bom":         []byte("\xef\xbb\xbfa\r\n"),
		"bom only":    []byte("\xef\xbb\xbf"),
		"double bom":  []byte("\xef\xbb\xbf\xef\xbb\xbfa"),
		"unicode":     []byte("漢👩‍💻e\u0301"),
		"replacement": []byte("\ufffd"),
		"escape":      []byte("\x1b[31m"),
		"utf16le":     {0xff, 0xfe, 'a', 0, 0x3d, 0xd8, 0x00, 0xde, '\r', 0, '\n', 0},
		"utf16be":     {0xfe, 0xff, 0, 'a', 0xd8, 0x3d, 0xde, 0x00},
	}
	for name, data := range cases {
		t.Run(name, func(t *testing.T) {
			p := write(t, data)
			f, err := Load(p)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Save(p, f.Text, f.Format, look(t, p)); err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(p)
			if !bytes.Equal(got, data) {
				t.Fatalf("got %q, want %q", got, data)
			}
		})
	}
}

func TestLoadRefusesWhatItCannotKeep(t *testing.T) {
	for name, data := range map[string][]byte{
		"invalid utf8":   {'a', 0xff, 'b'},
		"binary":         {'a', 0, 'b'},
		"odd utf16":      {0xff, 0xfe, 'a'},
		"lone surrogate": {0xff, 0xfe, 0x3d, 0xd8},
	} {
		if _, err := Load(write(t, data)); !errors.Is(err, ErrNotText) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("opened a folder")
	}
	if _, err := Load(filepath.Join(t.TempDir(), "no", "a.md")); err == nil {
		t.Error("accepted a missing folder")
	}
}

func TestSizeLimit(t *testing.T) {
	p := write(t, nil)
	if err := os.Truncate(p, MaxSize+1); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	if _, err := Save(p, strings.Repeat("a", MaxSize+1), Format{}, look(t, p)); !errors.Is(err, ErrTooLarge) {
		t.Fatal(err)
	}
	if _, err := Save(p, strings.Repeat("a", MaxSize), Format{}, look(t, p)); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(p); err != nil {
		t.Fatal(err)
	}
}

func TestFailedSaveKeepsOriginal(t *testing.T) {
	p := write(t, []byte("old"))
	fail := errors.New("power cut")
	_, err := save(p, "new", Format{}, look(t, p), func(string, string) error { return fail })
	if !errors.Is(err, fail) {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "old" {
		t.Fatalf("got %q", got)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".rise-*")); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
	// If the original vanished, the new text must survive somewhere.
	_, err = save(p, "new", Format{}, look(t, p), func(_, dst string) error { os.Remove(dst); return fail })
	left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".rise-*"))
	// Only the name, since Windows may write the folder in its short form.
	if err == nil || len(left) != 1 || !strings.Contains(err.Error(), filepath.Base(left[0])) {
		t.Fatalf("err %v, left %v", err, left)
	}
}

func TestCreate(t *testing.T) {
	p := filepath.Join(t.TempDir(), "new.md")
	f, err := Load(p)
	if err != nil || f.Exists {
		t.Fatal(f, err)
	}
	if _, err := Save(p, "one", f.Format, State{}); err != nil {
		t.Fatal(err)
	}
	if _, err := Save(p, "two", f.Format, State{}); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "one" {
		t.Fatalf("got %q", got)
	}
}

func TestReadOnly(t *testing.T) {
	p := write(t, []byte("old"))
	os.Chmod(p, 0o444)
	defer os.Chmod(p, 0o644)
	if _, err := Save(p, "new", Format{}, look(t, p)); err == nil {
		t.Fatal("replaced a read-only file")
	}
}

func TestSaveThroughSymlink(t *testing.T) {
	p := write(t, []byte("old"))
	link := filepath.Join(t.TempDir(), "link.md")
	if err := os.Symlink(p, link); err != nil {
		t.Skip("cannot create links here:", err)
	}
	if _, err := Save(link, "new", Format{}, look(t, p)); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was replaced")
	}
	if got, _ := os.ReadFile(p); string(got) != "new" {
		t.Fatalf("got %q", got)
	}
}

func TestSaveRefusesWhatLoadWould(t *testing.T) {
	p := write(t, []byte("old"))
	for _, bad := range []string{"a\x00b", "a\xed\xa0\xbd"} {
		if _, err := Save(p, bad, Format{}, look(t, p)); err == nil {
			t.Errorf("saved %q", bad)
		}
	}
	if got, _ := os.ReadFile(p); string(got) != "old" {
		t.Fatalf("got %q", got)
	}
}

func look(t *testing.T, p string) State {
	t.Helper()
	s, err := Look(p, State{})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSaveNoticesOtherPrograms(t *testing.T) {
	p := write(t, []byte("one"))
	f, _ := Load(p)
	if !f.Disk.Same(look(t, p)) {
		t.Fatal("Load and Look disagree")
	}
	saved, err := Save(p, "two", f.Format, f.Disk)
	if err != nil || !saved.Same(look(t, p)) {
		t.Fatal(saved, err)
	}
	// Same size and time: only the contents can tell.
	os.WriteFile(p, []byte("TWO"), 0o644)
	os.Chtimes(p, saved.Mod, saved.Mod)
	now, err := Save(p, "mine", f.Format, saved)
	if !errors.Is(err, ErrChanged) || !now.Same(look(t, p)) {
		t.Fatal(now, err)
	}
	if got, _ := os.ReadFile(p); string(got) != "TWO" {
		t.Fatalf("overwrote it with %q", got)
	}
	if _, err := Save(p, "mine", f.Format, now); err != nil {
		t.Fatal("cannot overwrite on purpose:", err)
	}
	// Written again without a change.
	saved = look(t, p)
	later := saved.Mod.Add(time.Hour)
	os.Chtimes(p, later, later)
	if now, err := Look(p, saved); err != nil || !now.Same(saved) || !now.Mod.Equal(later) {
		t.Fatal(now, err)
	}
	os.Remove(p)
	if now, err := Save(p, "x", f.Format, saved); !errors.Is(err, ErrChanged) || now.Exists {
		t.Fatal(now, err)
	}
	if left, _ := filepath.Glob(filepath.Join(filepath.Dir(p), ".rise-*")); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}
