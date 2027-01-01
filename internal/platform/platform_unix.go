//go:build !windows

package platform

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"
)

// Hidden is for Windows; here, the names of hidden files start with a dot.
func Hidden(os.FileInfo) bool { return false }

// KeyRepeat is not known here.
func KeyRepeat() (delay, every time.Duration) { return 0, 0 }

// EscapeCodes has nothing to do here: every terminal knows escape codes.
func EscapeCodes(*os.File) (undo func(), ok bool) { return func() {}, true }

// Replace moves tmp over dst and makes the change durable.
func Replace(tmp, dst string) error {
	if err := os.Rename(tmp, dst); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(dst)); err == nil {
		dir.Sync() // best effort: the new contents are already in place
		dir.Close()
	}
	return nil
}

func openURL(url string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	cmd := exec.Command(name, url)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// ReadClipboard is not available here; the app uses its own clipboard.
func ReadClipboard() (string, error) { return "", ErrUnsupported }

// WriteClipboard is not available here; the app asks the terminal instead.
func WriteClipboard(string) error { return ErrUnsupported }

// ClipboardSequence is always 0 here.
func ClipboardSequence() uint32 { return 0 }

// Lock takes path, creating it, for as long as this program runs. It fails at
// once if another program has it. Even a crash gives it back.
func Lock(path string) (release func(), err error) {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return func() { f.Close() }, nil
}

// StateDir returns the folder for data that belongs to this computer only. It
// is not the cache folder, which the system may empty.
func StateDir() (string, error) { return os.UserConfigDir() }

// SamePath reports whether two absolute paths name the same file.
func SamePath(a, b string) bool { return filepath.Clean(a) == filepath.Clean(b) }

// Output returns the terminal to write to.
func Output() io.Writer { return os.Stdout }

var errWindowsOnly = errors.New("this works on Windows only")

// Register is for Explorer on Windows.
func Register() error { return errWindowsOnly }

// Unregister is for Explorer on Windows.
func Unregister() error { return errWindowsOnly }

// FakeTerminal is only needed on Windows.
func FakeTerminal(*os.File) bool { return false }

// UseConsole does nothing here: Bubble Tea opens the terminal itself, and can
// stop reading from it.
func UseConsole() {}
