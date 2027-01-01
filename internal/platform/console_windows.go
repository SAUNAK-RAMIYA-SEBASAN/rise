package platform

import (
	"os"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var systemParameters = windows.NewLazySystemDLL("user32.dll").NewProc("SystemParametersInfoW")

// KeyRepeat returns how long a held key takes until it repeats, and then between
// two repeats, as set in Windows. 0 means unknown.
func KeyRepeat() (delay, every time.Duration) {
	const getSpeed, getDelay = 0x0a, 0x16
	var d int32
	if ok, _, _ := systemParameters.Call(getDelay, 0, uintptr(unsafe.Pointer(&d)), 0); ok != 0 && d >= 0 && d <= 3 {
		delay = time.Duration(d+1) * 250 * time.Millisecond
	}
	var speed uint32 // from 0, about 2.5 times a second, to 31, about 30 times
	if ok, _, _ := systemParameters.Call(getSpeed, 0, uintptr(unsafe.Pointer(&speed)), 0); ok != 0 && speed <= 31 {
		every = time.Duration(float64(time.Second) / (2.5 + float64(speed)*27.5/31))
	}
	return delay, every
}

// Hidden reports whether Explorer hides the file by default.
func Hidden(info os.FileInfo) bool {
	d, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return ok && d.FileAttributes&syscall.FILE_ATTRIBUTE_HIDDEN != 0
}

// EscapeCodes lets a console show colors, which old ones only do when asked.
// It returns a function to undo that, and false if the console cannot.
func EscapeCodes(f *os.File) (undo func(), ok bool) {
	h := windows.Handle(f.Fd())
	var mode uint32
	if windows.GetConsoleMode(h, &mode) != nil {
		return func() {}, false
	}
	const want = windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	if mode&want == want {
		return func() {}, true
	}
	if windows.SetConsoleMode(h, mode|want) != nil {
		return func() {}, false
	}
	return func() { windows.SetConsoleMode(h, mode) }, true
}

// UseConsole makes the keyboard the standard input again after another program
// was. Bubble Tea would open the keyboard itself, but on Windows it can only
// stop reading from the standard input: quitting would wait for one more key.
// Without a console nothing changes.
func UseConsole() {
	var mode uint32
	if windows.GetConsoleMode(windows.Handle(os.Stdin.Fd()), &mode) == nil {
		return
	}
	in, err := os.OpenFile("CONIN$", os.O_RDWR, 0)
	if err != nil {
		return
	}
	if err := windows.SetStdHandle(windows.STD_INPUT_HANDLE, windows.Handle(in.Fd())); err != nil {
		in.Close()
		return
	}
	os.Stdin = in
}
