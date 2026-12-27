package platform

import (
	"errors"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Register adds rise to the "Open with" menu of Explorer for Markdown and text
// files, for this user only. It never becomes the default by itself.
func Register() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.Contains(exe, `\go-build`) {
		return errors.New("build rise first: this copy is deleted when it ends")
	}
	return tellExplorer(register(registry.CURRENT_USER, classes, exe))
}

// Unregister undoes Register.
func Unregister() error { return tellExplorer(unregister(registry.CURRENT_USER, classes)) }

const (
	classes = `Software\Classes`
	progID  = "rise.markdown"
)

var openTypes = []string{".md", ".markdown", ".mdown", ".mkd", ".txt"}

func register(root registry.Key, base, exe string) error {
	for _, v := range []struct{ key, name, value string }{
		{progID, "", "Markdown document"},
		{progID, "FriendlyTypeName", "Markdown document"},
		{progID + `\Application`, "ApplicationName", "rise"},
		{progID + `\DefaultIcon`, "", `"` + exe + `",0`},
		{progID + `\shell\open`, "FriendlyAppName", "rise"},
		{progID + `\shell\open\command`, "", `"` + exe + `" "%1"`},
	} {
		if err := setValue(root, base+`\`+v.key, v.name, v.value); err != nil {
			return err
		}
	}
	for _, ext := range openTypes {
		if err := setValue(root, base+`\`+ext+`\OpenWithProgids`, progID, ""); err != nil {
			return err
		}
	}
	return nil
}

func setValue(root registry.Key, path, name, value string) error {
	k, _, err := registry.CreateKey(root, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(name, value)
}

func unregister(root registry.Key, base string) error {
	var failed error
	note := func(err error) {
		if err != nil && !errors.Is(err, registry.ErrNotExist) {
			failed = errors.Join(failed, err)
		}
	}
	for _, ext := range openTypes {
		// Only our own value: the key holds those of other programs too.
		k, err := registry.OpenKey(root, base+`\`+ext+`\OpenWithProgids`, registry.SET_VALUE)
		if err == nil {
			err = k.DeleteValue(progID)
			k.Close()
		}
		note(err)
	}
	for _, sub := range []string{`\shell\open\command`, `\shell\open`, `\shell`, `\DefaultIcon`, `\Application`, ""} {
		note(registry.DeleteKey(root, base+`\`+progID+sub))
	}
	return failed
}

// tellExplorer makes a change show up without signing in again.
func tellExplorer(err error) error {
	if err == nil {
		const assocChanged = 0x08000000
		windows.NewLazySystemDLL("shell32.dll").NewProc("SHChangeNotify").Call(assocChanged, 0, 0, 0)
	}
	return err
}

// FakeTerminal reports whether f is the pipe that Git Bash and MSYS2 windows
// use in place of a terminal.
func FakeTerminal(f *os.File) bool {
	h := windows.Handle(f.Fd())
	if kind, err := windows.GetFileType(h); err != nil || kind != windows.FILE_TYPE_PIPE {
		return false
	}
	buf := make([]uint32, 260)
	if windows.GetFileInformationByHandleEx(h, windows.FileNameInfo, (*byte)(unsafe.Pointer(&buf[0])), uint32(4*len(buf))) != nil {
		return false
	}
	n := min(int(buf[0])/2, 2*(len(buf)-1))
	name := windows.UTF16ToString(unsafe.Slice((*uint16)(unsafe.Pointer(&buf[1])), n))
	return (strings.HasPrefix(name, `\msys-`) || strings.HasPrefix(name, `\cygwin-`)) && strings.Contains(name, "-pty")
}
