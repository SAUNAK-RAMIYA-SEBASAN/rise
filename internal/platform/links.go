// Package platform holds everything that differs between operating systems,
// plus the rules for which links may leave the app.
package platform

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
)

// ErrUnsupported is returned where this system has no direct clipboard access.
var ErrUnsupported = errors.New("not supported on this system")

// ErrUnsafeLink is returned for any link that is not explicitly allowed.
var ErrUnsafeLink = errors.New("this kind of link is not opened")

// WebURL returns the target if it is a web or mail address that may be handed
// to the system, and "" otherwise.
func WebURL(target string) string {
	if strings.ContainsFunc(target, func(r rune) bool {
		return unicode.IsControl(r) || unicode.IsSpace(r) || strings.ContainsRune("\"`<>|^\\", r)
	}) {
		return ""
	}
	u, err := url.Parse(target)
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host != "" {
			return escape(target)
		}
	case "mailto":
		if u.Opaque != "" && !strings.Contains(target, "#") && mailAddress(u.Opaque) && mailFields(u.RawQuery) {
			return escape(target)
		}
	}
	return ""
}

// escape percent-encodes only non-ASCII bytes, so the address opened is the
// address shown. url.URL.String would also rewrite escapes such as %2F.
func escape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] < 0x80 {
			b.WriteByte(s[i])
		} else {
			fmt.Fprintf(&b, "%%%02X", s[i])
		}
	}
	return b.String()
}

// IsMarkdownName reports whether a file name looks like Markdown.
func IsMarkdownName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown", ".mdown", ".mkd":
		return true
	}
	return false
}

// IsTextName reports whether a file name looks like Markdown or plain text.
func IsTextName(name string) bool {
	return IsMarkdownName(name) || strings.EqualFold(filepath.Ext(name), ".txt")
}

// IsImageName reports whether a file name looks like an image rise can show.
func IsImageName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg":
		return true
	}
	return false
}

// MediaKind returns "video" or "audio" if a link target looks like a file that
// a player may be started for, and "" otherwise. Never add a type that can run,
// or that can point to other files or addresses, such as playlists and Windows
// Media files.
func MediaKind(target string) string {
	target, _, _ = strings.Cut(target, "#")
	target, _, _ = strings.Cut(target, "?")
	return mediaFile(target)
}

// mediaFile is MediaKind for the name of a file, where # and ? mean nothing.
func mediaFile(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp4", ".m4v", ".webm", ".mkv", ".mov", ".ogv":
		return "video"
	case ".mp3", ".wav", ".ogg", ".oga", ".opus", ".flac", ".m4a", ".aac":
		return "audio"
	}
	return ""
}

// LocalMedia is LocalFile for videos and sounds.
func LocalMedia(dir, target string) (string, error) {
	return localFile(dir, target, func(name string) bool { return mediaFile(name) != "" })
}

// OpenMedia opens a video or sound in the user's player. It checks the path
// again, since the file may have changed since it was shown.
func OpenMedia(dir, target string) error {
	path, err := LocalMedia(dir, target)
	if err != nil {
		return err
	}
	if path, err = filepath.Abs(path); err != nil {
		return err
	}
	return openURL(path)
}

// DroppedFiles returns the paths in a text that has nothing but paths of
// Markdown and text files, the way terminals write files dropped on them. It
// does not look at the disk. Network paths are refused, since a pasted text
// could name a server that is not the user's.
func DroppedFiles(s string) []string {
	const most = 20
	s = strings.TrimSpace(s)
	if len(s) > 8<<10 || strings.ContainsFunc(s, unicode.IsControl) {
		return nil
	}
	usable := func(p string) bool {
		vol := filepath.VolumeName(p)
		if filepath.Separator == '/' {
			if strings.HasPrefix(p, "//") {
				return false
			}
		} else if len(vol) != 2 || vol[1] != ':' { // only drives; Windows knows many ways to write a server
			return false
		}
		return filepath.IsAbs(p) && IsTextName(p) && !strings.ContainsAny(p[len(vol):], "\":")
	}
	// On Windows a whole path with spaces needs no quotes to be clear.
	if usable(s) && (filepath.Separator != '/' || !strings.ContainsAny(s, `'\ `)) {
		return []string{s}
	}
	var out []string
	for _, p := range words(s) {
		if !usable(p) || len(out) == most {
			out = nil
			break
		}
		out = append(out, p)
	}
	return out
}

// words splits a line the way a shell does.
func words(s string) []string {
	var out []string
	var b strings.Builder
	quote, open := rune(0), false
	escaped := false
	for _, r := range s {
		switch {
		case escaped:
			b.WriteRune(r)
			escaped = false
		case r == '\\' && quote != '\'' && filepath.Separator == '/':
			escaped, open = true, true
		case quote != 0 && r == quote:
			quote = 0
		case quote == 0 && (r == '"' || r == '\''):
			quote, open = r, true
		case quote == 0 && r == ' ':
			if open {
				out = append(out, b.String())
			}
			b.Reset()
			open = false
		default:
			b.WriteRune(r)
			open = true
		}
	}
	if open {
		out = append(out, b.String())
	}
	return out
}

// LocalFile resolves a relative link found in a file inside dir. It accepts
// only existing Markdown and text files, and never touches the network.
func LocalFile(dir, target string) (string, error) { return localFile(dir, target, IsTextName) }

// LocalImage is LocalFile for images.
func LocalImage(dir, target string) (string, error) { return localFile(dir, target, IsImageName) }

func localFile(dir, target string, wanted func(name string) bool) (string, error) {
	target, _, _ = strings.Cut(target, "#")
	target, _, _ = strings.Cut(target, "?")
	name, err := url.PathUnescape(target)
	if err != nil || name == "" {
		return "", ErrUnsafeLink
	}
	// A colon means a scheme, a drive, or a hidden NTFS stream. A leading
	// slash means an absolute or network path.
	name = strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(name, "/") || strings.ContainsFunc(name, func(r rune) bool {
		return r == ':' || unicode.IsControl(r)
	}) {
		return "", ErrUnsafeLink
	}
	for _, part := range strings.Split(name, "/") {
		// IsLocal also rejects Windows device names such as CON.
		if part != "" && part != "." && part != ".." && !filepath.IsLocal(part) {
			return "", ErrUnsafeLink
		}
	}
	if !wanted(name) {
		return "", ErrUnsafeLink
	}
	// Refuse symbolic links and junctions on the way: they could lead to
	// another kind of file, or to a network share. Lstat does not follow them.
	path := dir
	var info os.FileInfo
	for _, part := range strings.Split(name, "/") {
		path = filepath.Join(path, part)
		if part == "" || part == "." || part == ".." {
			continue
		}
		if info, err = os.Lstat(path); err != nil {
			break
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return "", ErrUnsafeLink
		}
	}
	if err != nil {
		return "", errors.New("linked file not found")
	}
	if info == nil || !info.Mode().IsRegular() {
		return "", ErrUnsafeLink
	}
	return path, nil
}

// OpenURL opens a web or mail address in the user's default app.
func OpenURL(target string) error {
	safe := WebURL(target)
	if safe == "" {
		return ErrUnsafeLink
	}
	return openURL(safe)
}

// SameFile reports whether two paths lead to one file, also through links. It
// reads the disk.
func SameFile(a, b string) bool {
	if SamePath(a, b) {
		return true
	}
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}

// mailAddress reports whether no field hides in the address of a mail link.
func mailAddress(s string) bool {
	address, err := url.PathUnescape(s)
	return err == nil && !strings.ContainsAny(address, "?&#%")
}

// ThroughLink reports whether a folder on the way to a file is a link, which
// may lead to a server. It looks from the top, so that it follows none. Only on
// Windows: elsewhere such links are common, and opening a file asks no server
// for a login.
func ThroughLink(path string) bool {
	if filepath.Separator != '\\' {
		return false
	}
	for i := len(filepath.VolumeName(path)) + 1; i < len(path); i++ {
		if os.IsPathSeparator(path[i]) {
			if info, err := os.Lstat(path[:i]); err != nil || !info.IsDir() {
				return true
			}
		}
	}
	return false
}

// mailFields reports whether a mail link only fills in what the user sees.
// Some mail programs would also attach a file.
func mailFields(query string) bool {
	fields, err := url.ParseQuery(query)
	for name := range fields {
		switch strings.ToLower(name) {
		case "to", "cc", "bcc", "subject", "body":
		default:
			return false
		}
	}
	return err == nil
}
