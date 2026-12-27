package platform

import (
	"os"
	"testing"

	"golang.org/x/sys/windows"
)

func TestUseConsole(t *testing.T) {
	old, oldHandle := os.Stdin, windows.Handle(os.Stdin.Fd())
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		os.Stdin = old
		windows.SetStdHandle(windows.STD_INPUT_HANDLE, oldHandle)
		r.Close()
		w.Close()
	}()
	os.Stdin = r
	UseConsole()
	if os.Stdin == r {
		t.Skip("no console here")
	}
	defer os.Stdin.Close()
	h, err := windows.GetStdHandle(windows.STD_INPUT_HANDLE)
	var mode uint32
	if err != nil || h != windows.Handle(os.Stdin.Fd()) || windows.GetConsoleMode(h, &mode) != nil {
		t.Errorf("handle %v, file %v: %v", h, os.Stdin.Fd(), err)
	}
}
