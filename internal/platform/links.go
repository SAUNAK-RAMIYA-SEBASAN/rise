// Package platform holds everything that differs between operating systems,
// plus the rules for which links may leave the app.
package platform

import (
	"errors"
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
		return unicode.IsControl(r) || unicode.IsSpace(r) || strings.ContainsRune("\"'`<>|^\\", r)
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
			return u.String()
		}
	case "mailto":
		if u.Opaque != "" {
			return u.String()
		}
	}
	return ""
}

// LocalFile resolves a relative link found in a file inside dir. It accepts
// only existing Markdown and text files, and never touches the network.
func LocalFile(dir, target string) (string, error) {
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
	switch strings.ToLower(filepath.Ext(name)) {
	case ".md", ".markdown", ".mdown", ".mkd", ".txt":
	default:
		return "", ErrUnsafeLink
	}
	path := filepath.Join(dir, filepath.FromSlash(name))
	info, err := os.Stat(path)
	if err != nil {
		return "", errors.New("linked file not found")
	}
	if !info.Mode().IsRegular() {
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
