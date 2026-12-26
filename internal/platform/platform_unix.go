//go:build !windows

package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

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

// SamePath reports whether two absolute paths name the same file.
func SamePath(a, b string) bool { return filepath.Clean(a) == filepath.Clean(b) }
