package platform

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32         = windows.NewLazySystemDLL("kernel32.dll")
	user32           = windows.NewLazySystemDLL("user32.dll")
	replaceFile      = kernel32.NewProc("ReplaceFileW")
	globalAlloc      = kernel32.NewProc("GlobalAlloc")
	globalFree       = kernel32.NewProc("GlobalFree")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	globalSize       = kernel32.NewProc("GlobalSize")
	moveMemory       = kernel32.NewProc("RtlMoveMemory")
	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	emptyClipboard   = user32.NewProc("EmptyClipboard")
	getClipboardData = user32.NewProc("GetClipboardData")
	setClipboardData = user32.NewProc("SetClipboardData")
	clipboardSeq     = user32.NewProc("GetClipboardSequenceNumber")
)

const (
	cfUnicodeText = 13
	gmemMoveable  = 2
)

// Replace moves tmp over dst. An existing dst keeps its permissions and
// other attributes.
func Replace(tmp, dst string) error {
	from, err := windows.UTF16PtrFromString(tmp)
	if err != nil {
		return err
	}
	to, err := windows.UTF16PtrFromString(dst)
	if err != nil {
		return err
	}
	if _, err := os.Stat(dst); err == nil {
		ok, _, _ := replaceFile.Call(uintptr(unsafe.Pointer(to)), uintptr(unsafe.Pointer(from)), 0, 0, 0, 0)
		if ok != 0 {
			return nil
		}
		// Some file systems cannot do this, so fall through to a plain move,
		// which also leaves dst untouched if it fails.
	}
	return windows.MoveFileEx(from, to, windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}

func openURL(url string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	target, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL)
}

// withClipboard runs f while this thread holds the clipboard, which another
// program may be using for a moment.
func withClipboard(f func() error) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for try := 0; ; try++ {
		if ok, _, err := openClipboard.Call(0); ok != 0 {
			break
		} else if try == 9 {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer closeClipboard.Call()
	return f()
}

// ReadClipboard returns the text on the system clipboard, or "" if it holds
// something else.
func ReadClipboard() (string, error) {
	var text string
	err := withClipboard(func() error {
		h, _, _ := getClipboardData.Call(cfUnicodeText)
		if h == 0 {
			return nil
		}
		size, _, _ := globalSize.Call(h)
		if size < 2 {
			return nil
		}
		p, _, err := globalLock.Call(h)
		if p == 0 {
			return err
		}
		defer globalUnlock.Call(h)
		units := make([]uint16, size/2)
		moveMemory.Call(uintptr(unsafe.Pointer(&units[0])), p, uintptr(len(units)*2))
		text = windows.UTF16ToString(units)
		return nil
	})
	return text, err
}

// WriteClipboard puts text on the system clipboard.
func WriteClipboard(text string) error {
	units, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	return withClipboard(func() error {
		size := uintptr(len(units) * 2)
		h, _, err := globalAlloc.Call(gmemMoveable, size)
		if h == 0 {
			return err
		}
		p, _, err := globalLock.Call(h)
		if p == 0 {
			globalFree.Call(h)
			return err
		}
		moveMemory.Call(p, uintptr(unsafe.Pointer(&units[0])), size)
		globalUnlock.Call(h)
		emptyClipboard.Call()
		if ok, _, _ := setClipboardData.Call(cfUnicodeText, h); ok == 0 {
			globalFree.Call(h)
			return errors.New("the clipboard refused the text")
		}
		return nil // the system owns h now
	})
}

// ClipboardSequence changes whenever any program changes the clipboard.
func ClipboardSequence() uint32 {
	n, _, _ := clipboardSeq.Call()
	return uint32(n)
}

// Lock takes path, creating it, for as long as this program runs. It fails at
// once if another program has it. Even a crash gives it back.
func Lock(path string) (release func(), err error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	// Sharing nothing is what makes it a lock.
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, err
	}
	return func() { windows.CloseHandle(h) }, nil
}

// StateDir returns the folder for data that belongs to this computer only.
func StateDir() (string, error) { return os.UserCacheDir() }

// SamePath reports whether two absolute paths name the same file.
func SamePath(a, b string) bool { return strings.EqualFold(filepath.Clean(a), filepath.Clean(b)) }

// Output returns the terminal to write to.
func Output() io.Writer {
	if os.Getenv("TERM_PROGRAM") == "WezTerm" {
		return &orderedOutput{f: os.Stdout, write: os.Stdout.Write}
	}
	return os.Stdout
}
