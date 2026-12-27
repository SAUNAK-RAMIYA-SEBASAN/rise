package platform

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWebURL(t *testing.T) {
	for _, ok := range []string{"https://example.com/a?b=c&d#e", "HTTP://example.com", "mailto:a@example.com", "mailto:a@b.c?subject=Hi&body=x%20y&CC=d@e.f"} {
		if WebURL(ok) == "" {
			t.Errorf("refused %q", ok)
		}
	}
	for _, bad := range []string{
		"", "example.com", "https:", "https:///x", "javascript:alert(1)", "file:///c:/windows/system32/calc.exe",
		"calc.exe", `\\server\share`, "//server/share", "ms-settings:", "vscode://x", "data:text/html,x",
		"https://a.com/ & calc", "https://a.com/\"x", "https://a.com/\x1b]", "C:/x.md", "mailto:", "mailto:a@b?attach=C:/x", "mailto:a@b#?attach=C:/x", "mailto:a@b%3Fattach=C:/x", "mailto:a@b&attach=C:/x", "mailto:a@b%253Fattach=x", "mailto:a@b?subject=x&Attachment=y", "mailto:a@b?subject=x;attach=y",
	} {
		if got := WebURL(bad); got != "" {
			t.Errorf("allowed %q as %q", bad, got)
		}
	}
}

func TestWebURLKeepsTheAddress(t *testing.T) {
	for in, want := range map[string]string{
		"https://en.wikipedia.org/wiki/Rubik's_Cube": "https://en.wikipedia.org/wiki/Rubik's_Cube",
		"https://a.com/a%2Fb/\u00fc":                 "https://a.com/a%2Fb/%C3%BC",
	} {
		if got := WebURL(in); got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
}

func TestLocalFileRefusesLinks(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "secret.env"), nil, 0o644)
	if err := os.Symlink("secret.env", filepath.Join(dir, "a.md")); err != nil {
		t.Skip("cannot create links here:", err)
	}
	if got, err := LocalFile(dir, "a.md"); err == nil {
		t.Errorf("followed a link to %q", got)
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

func TestLocalMedia(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a.mp4", "b c.MP3", "x.exe", "x.mp4.exe", "list.m3u", "v.wmv", "a.md", "evil.mp4#.exe", "take#1.mp4"} {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "folder.mp4"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, ok := range []string{"a.mp4", "b%20c.MP3", "./a.mp4#t=10", "a.mp4?x", "take%231.mp4"} {
		if p, err := LocalMedia(dir, ok); err != nil || p == "" {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{
		"", "x.exe", "x.mp4.exe", "x.exe?.mp4", "x.exe#.mp4", "x.exe%00.mp4", "x.exe:a.mp4", "list.m3u", "v.wmv", "a.md", "folder.mp4", "missing.mp4",
		`\\server\share\a.mp4`, "//server/share/a.mp4", "%5C%5Cserver%5Cshare%5Ca.mp4", "/a.mp4", `C:\a.mp4`, "file:///C:/a.mp4", "a.mp4 ", "a.mp4.", "a.mp4/", "evil.mp4%23.exe", "evil.mp4%3F.exe",
	} {
		if p, err := LocalMedia(dir, bad); err == nil {
			t.Errorf("%q leads to %s", bad, p)
		}
		if OpenMedia(dir, bad) == nil {
			t.Errorf("%q was opened", bad)
		}
	}
}

func TestDroppedFiles(t *testing.T) {
	root := "/"
	if filepath.Separator == '\\' {
		root = `C:\`
	}
	a, b := root+"a.md", root+"b c.md"
	for in, want := range map[string][]string{
		a:                                   {a},
		" " + a + " ":                       {a},
		`"` + b + `"`:                       {b},
		"'" + b + "'":                       {b},
		`"` + b + `" ` + a:                  {b, a},
		"":                                  nil,
		"a.md":                              nil,
		"see " + a:                          nil,
		a + "\n" + a:                        nil,
		root + "a.exe":                      nil,
		`\\server\share\a.md`:               nil,
		"//server/share/a.md":               nil,
		`"\\server\share\a.md" "` + a + `"`: nil,
	} {
		if got := DroppedFiles(in); !slices.Equal(got, want) {
			t.Errorf("%q gives %q", in, got)
		}
	}
	for _, in := range []string{`/\server\share\x.md`, `\/server\share\x.md`, `/\?\UNC\server\share\x.md`, `\\?\C:\x.md`, `\\.\C:\x.md`, `\x.md`} {
		if got := DroppedFiles(in); filepath.Separator == '\\' && got != nil {
			t.Errorf("%q gives %q", in, got)
		}
	}
	if filepath.Separator == '\\' {
		if got := DroppedFiles(`C:\b c's.md`); !slices.Equal(got, []string{`C:\b c's.md`}) {
			t.Errorf("without quotes: %q", got)
		}
	} else if got := DroppedFiles(`/b\ c.md`); !slices.Equal(got, []string{"/b c.md"}) {
		t.Errorf("escaped: %q", got)
	}
}
