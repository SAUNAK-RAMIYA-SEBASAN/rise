package platform

import (
	"os"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// TestRegister uses a key of its own, so nothing changes in Explorer.
func TestRegister(t *testing.T) {
	const root = `Software\rise-test`
	const base = root + `\Classes`
	defer func() {
		for _, ext := range openTypes {
			registry.DeleteKey(registry.CURRENT_USER, base+`\`+ext+`\OpenWithProgids`)
			registry.DeleteKey(registry.CURRENT_USER, base+`\`+ext)
		}
		registry.DeleteKey(registry.CURRENT_USER, base)
		registry.DeleteKey(registry.CURRENT_USER, root)
	}()
	other := base + `\.md\OpenWithProgids`
	if err := setValue(registry.CURRENT_USER, other, "other.app", ""); err != nil {
		t.Fatal(err)
	}
	if err := register(registry.CURRENT_USER, base, `C:\a b\rise.exe`); err != nil {
		t.Fatal(err)
	}
	k, err := registry.OpenKey(registry.CURRENT_USER, base+`\`+progID+`\shell\open\command`, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	got, _, _ := k.GetStringValue("")
	k.Close()
	if got != `"C:\a b\rise.exe" "%1"` {
		t.Errorf("command = %s", got)
	}
	for range 2 { // the second time there is nothing left to do
		if err := unregister(registry.CURRENT_USER, base); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := registry.OpenKey(registry.CURRENT_USER, base+`\`+progID, registry.QUERY_VALUE); err == nil {
		t.Error("the program is still registered")
	}
	k, err = registry.OpenKey(registry.CURRENT_USER, other, registry.QUERY_VALUE)
	if err != nil {
		t.Fatal(err)
	}
	defer k.Close()
	if names, _ := k.ReadValueNames(0); len(names) != 1 || names[0] != "other.app" {
		t.Errorf("left are %q", names)
	}
}

func TestFakeTerminal(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	if FakeTerminal(r) {
		t.Error("a plain pipe is no terminal")
	}
}
