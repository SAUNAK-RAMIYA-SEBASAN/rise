package platform

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWebURL(t *testing.T) {
	for _, ok := range []string{"https://example.com/a?b=c&d#e", "HTTP://example.com", "mailto:a@example.com"} {
		if WebURL(ok) == "" {
			t.Errorf("refused %q", ok)
		}
	}
	for _, bad := range []string{
		"", "example.com", "https:", "https:///x", "javascript:alert(1)", "file:///c:/windows/system32/calc.exe",
		"calc.exe", `\\server\share`, "//server/share", "ms-settings:", "vscode://x", "data:text/html,x",
		"https://a.com/ & calc", "https://a.com/\"x", "https://a.com/\x1b]", "C:/x.md", "mailto:",
	} {
		if got := WebURL(bad); got != "" {
			t.Errorf("allowed %q as %q", bad, got)
		}
	}
}

func TestLocalFile(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "sub", "folder.md"), 0o755)
	for _, n := range []string{"a.md", "b c.txt", "x.exe", "sub/d.MD"} {
		os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	for _, ok := range []string{"a.md", "./a.md#part", "b%20c.txt", "sub/../a.md", `sub\d.MD`} {
		if _, err := LocalFile(dir, ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	if _, err := LocalFile(filepath.Join(dir, "sub"), "../a.md"); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{
		"", "#x", "x.exe", "missing.md", "/a.md", `\\server\share\a.md`, "//server/share/a.md", "%5C%5Cserver/a.md",
		"C:/a.md", "a.md:stream.md", "file:a.md", "sub/folder.md", "a.md%00", "%zz",
	} {
		if got, err := LocalFile(dir, bad); err == nil {
			t.Errorf("allowed %q as %q", bad, got)
		}
	}
}
