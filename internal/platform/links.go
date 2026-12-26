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
		if u.Opaque != "" {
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

// IsTextName reports whether a file name looks like Markdown or plain text.
func IsTextName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown", ".mdown", ".mkd", ".txt":
		return true
	}
	return false
}

// IsImageName reports whether a file name looks like an image rise can show.
func IsImageName(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg":
		return true
	}
	return false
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
