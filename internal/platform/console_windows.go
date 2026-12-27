package platform

import (
	"os"

	"golang.org/x/sys/windows"
)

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
