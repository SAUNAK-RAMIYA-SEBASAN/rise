// Package fileio loads and saves text files without changing anything the
// user did not edit: encoding, byte order mark and line endings all survive.
package fileio

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"rise/internal/platform"
)

// MaxSize is the largest file that will be read or written.
const MaxSize = 10 << 20

// Encoding is how a file's text is stored.
type Encoding int

// Supported encodings. UTF-16 is recognized only by its byte order mark.
const (
	UTF8 Encoding = iota
	UTF16LE
	UTF16BE
)

// Format is what must be kept to write a file back the way it was.
type Format struct {
	Encoding Encoding
	BOM      bool
}

func (f Format) String() string {
	switch {
	case f.Encoding == UTF16LE:
		return "UTF-16 LE"
	case f.Encoding == UTF16BE:
		return "UTF-16 BE"
	case f.BOM:
		return "UTF-8 BOM"
	}
	return "UTF-8"
}

// Errors a caller may want to tell apart.
var (
	ErrTooLarge = fmt.Errorf("file is larger than %d MB", MaxSize>>20)
	ErrNotText  = errors.New("not a text file in UTF-8 or UTF-16")
	ErrExists   = errors.New("a file with that name already exists")
)

// File is a loaded file. Exists is false when the path is free to create.
type File struct {
	Path   string
	Text   string
	Format Format
	Exists bool
}

// Load reads path. A missing file is not an error: it gives an empty File.
func Load(path string) (*File, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if errors.Is(err, fs.ErrNotExist) {
		dir, err := os.Stat(filepath.Dir(abs))
		if err != nil || !dir.IsDir() {
			return nil, fmt.Errorf("folder does not exist: %s", filepath.Dir(abs))
		}
		return &File{Path: abs}, nil
	}
	if err != nil {
		return nil, err
	}
	// Opening a pipe or device could block forever.
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("not a regular file: %s", abs)
	}
	if info.Size() > MaxSize {
		return nil, ErrTooLarge
	}
	f, err := os.Open(abs)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// The file may have grown since Stat.
	data, err := io.ReadAll(io.LimitReader(f, MaxSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxSize {
		return nil, ErrTooLarge
	}
	text, format, err := decode(data)
	if err != nil {
		return nil, err
	}
	return &File{Path: abs, Text: text, Format: format, Exists: true}, nil
}

var utf8BOM = []byte{0xef, 0xbb, 0xbf}

func decode(data []byte) (string, Format, error) {
	var text string
	var format Format
	switch {
	case bytes.HasPrefix(data, utf8BOM):
		format.BOM = true
		text = string(data[3:])
	case bytes.HasPrefix(data, []byte{0xff, 0xfe}):
		format = Format{UTF16LE, true}
		text = decode16(data[2:], binary.LittleEndian)
	case bytes.HasPrefix(data, []byte{0xfe, 0xff}):
		format = Format{UTF16BE, true}
		text = decode16(data[2:], binary.BigEndian)
	default:
		text = string(data)
	}
	if !storable(text) {
		return "", Format{}, ErrNotText
	}
	// Refuse anything that would not be written back identically.
	if !bytes.Equal(encode(text, format), data) {
		return "", Format{}, ErrNotText
	}
	return text, format, nil
}

// storable reports whether Load would accept text again after a save.
func storable(text string) bool {
	return utf8.ValidString(text) && strings.IndexByte(text, 0) < 0
}

func decode16(data []byte, order binary.ByteOrder) string {
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = order.Uint16(data[2*i:])
	}
	return string(utf16.Decode(units))
}

func encode(text string, format Format) []byte {
	if format.Encoding == UTF8 {
		if format.BOM {
			return append(bytes.Clone(utf8BOM), text...)
		}
		return []byte(text)
	}
	var order binary.AppendByteOrder = binary.LittleEndian
	if format.Encoding == UTF16BE {
		order = binary.BigEndian
	}
	out := make([]byte, 0, 2*len(text)+2)
	if format.BOM {
		out = order.AppendUint16(out, 0xfeff)
	}
	for _, r := range text {
		if r1, r2 := utf16.EncodeRune(r); r1 != utf8.RuneError {
			out = order.AppendUint16(order.AppendUint16(out, uint16(r1)), uint16(r2))
		} else {
			out = order.AppendUint16(out, uint16(r))
		}
	}
	return out
}

// Save writes text to path through a temporary file in the same folder, so an
// interrupted save leaves the previous contents in place. With create set it
// refuses to replace a file that already exists. Because the file is replaced,
// other hard links to it keep the old contents.
func Save(path, text string, format Format, create bool) error {
	return save(path, text, format, create, platform.Replace)
}

func save(path, text string, format Format, create bool, replace func(tmp, dst string) error) (err error) {
	if !storable(text) {
		return errors.New("the text contains characters that cannot be saved")
	}
	data := encode(text, format)
	if len(data) > MaxSize {
		return ErrTooLarge // it could not be opened again
	}
	mode, existed := fs.FileMode(0o644), false
	// Write to what a symbolic link points at instead of replacing the link.
	target, err := filepath.EvalSymlinks(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if _, lerr := os.Lstat(path); lerr == nil {
			return fmt.Errorf("link points to a missing file: %s", path)
		}
		target = path
	case err != nil:
		return err
	case create:
		return ErrExists
	default:
		info, err := os.Stat(target)
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("not a regular file: %s", path)
		}
		if info.Mode().Perm()&0o200 == 0 {
			return fmt.Errorf("file is read-only: %s", path)
		}
		mode, existed = info.Mode().Perm(), true
	}

	f, err := os.CreateTemp(filepath.Dir(target), ".rise-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	keep := false
	defer func() {
		if err != nil && !keep {
			os.Remove(tmp)
		}
	}()
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if create {
		// Link fails if the name was taken in the meantime. Some file systems
		// cannot link, so fall back to the plain replacement below.
		if lerr := os.Link(tmp, target); lerr == nil {
			os.Remove(tmp)
			return nil
		} else if errors.Is(lerr, fs.ErrExist) {
			return ErrExists
		}
	}
	if err = replace(tmp, target); err != nil {
		// If the original is gone, the temporary file is the only copy left.
		if _, serr := os.Stat(target); existed && errors.Is(serr, fs.ErrNotExist) {
			keep = true
			return fmt.Errorf("%w; your text is in %s", err, tmp)
		}
		return err
	}
	return nil
}
