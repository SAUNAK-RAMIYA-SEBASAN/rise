package recovery

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
)

func TestCopies(t *testing.T) {
	root := filepath.Join(t.TempDir(), "x", "recovery")
	s := New(root)
	s.Close() // nothing kept, nothing created
	if _, err := os.Stat(root); err == nil {
		t.Fatal("a session that kept nothing left a folder")
	}
	s = New(root)
	path := filepath.Join(root, "ä 漢.md")
	c := Copy{Path: path, Format: fileio.Format{Encoding: fileio.UTF16LE, BOM: true}, Disk: fileio.State{Exists: true, Size: 5}, Time: time.Unix(100, 0)}
	text := "one\r\n\ntwo\x1b[31m\n"
	for _, w := range []string{"older", text} {
		if err := s.Write(1, c, w); err != nil {
			t.Fatal(err)
		}
	}
	s.Write(2, Copy{Time: time.Unix(200, 0)}, "untitled")
	s.Write(3, Copy{}, "gone again")
	s.Remove(3)
	if f := Find(root); len(f.Copies) != 0 {
		t.Fatal("found the copies of a running program")
	}
	s.Close()
	if s.Write(4, Copy{}, "late") != nil {
		t.Fatal("a late write failed loudly")
	}

	f := Find(root)
	if len(f.Copies) != 2 || f.Copies[0].Path != "" {
		t.Fatalf("%+v", f.Copies)
	}
	got := f.Copies[1]
	if back, err := got.Text(); err != nil || back != text || got.Path != path || got.Format != c.Format || !got.Disk.Same(c.Disk) {
		t.Fatalf("%q %v %+v", back, err, got)
	}
	if other := Find(root); len(other.Copies) != 0 {
		t.Fatal("two programs offer the same copies")
	}
	f.Delete(f.Copies[0])
	f.Release()
	if f = Find(root); len(f.Copies) != 1 {
		t.Fatalf("%d copies left", len(f.Copies))
	}
	f.Delete(f.Copies...)
	f.Release()
	if left, _ := os.ReadDir(root); len(left) != 0 {
		t.Fatalf("left %v", left)
	}
}

func TestDamagedCopies(t *testing.T) {
	root := t.TempDir()
	s := New(root)
	s.Write(1, Copy{}, "whole text")
	s.Write(2, Copy{Path: strings.Repeat("p", 10)}, "relative path")
	dir := s.dir
	s.Close()
	one := filepath.Join(dir, "1.copy")
	data, _ := os.ReadFile(one)
	os.WriteFile(one, data[:len(data)-3], 0o600)
	os.WriteFile(filepath.Join(dir, "3.copy"), []byte("not json\n"), 0o600)
	os.WriteFile(filepath.Join(dir, "4.tmp"), []byte("half"), 0o600)
	f := Find(root)
	defer f.Release()
	if len(f.Copies) != 1 {
		t.Fatalf("%+v", f.Copies)
	}
	if _, err := f.Copies[0].Text(); err == nil {
		t.Fatal("half a text was accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, "4.tmp")); err == nil {
		t.Fatal("half a copy was not tidied up")
	}
	if _, err := os.Stat(filepath.Join(dir, "3.copy")); err != nil {
		t.Fatal("a copy that cannot be read was deleted")
	}
}

// A program that is killed must leave its copies free to be found.
func TestKilledProgram(t *testing.T) {
	root := os.Getenv("RISE_RECOVERY_CHILD")
	if root != "" {
		New(root).Write(1, Copy{}, "from the child")
		os.Stdout.WriteString("ready\n")
		time.Sleep(time.Minute)
		return
	}
	root = t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=TestKilledProgram")
	cmd.Env = append(os.Environ(), "RISE_RECOVERY_CHILD="+root)
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	out.Read(make([]byte, 6))
	running := len(Find(root).Copies)
	cmd.Process.Kill()
	cmd.Wait()
	f := Find(root)
	defer f.Release()
	if running != 0 || len(f.Copies) != 1 {
		t.Fatalf("%d copies while running, %d after the kill", running, len(f.Copies))
	}
	if text, err := f.Copies[0].Text(); text != "from the child" {
		t.Fatal(text, err)
	}
}
