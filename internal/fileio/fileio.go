// Package fileio loads and saves text files without changing anything the
// user did not edit: encoding, byte order mark and line endings all survive.
package fileio

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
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
	ErrChanged  = errors.New("another program has changed the file")
)

// File is a loaded file. Exists is false when the path is free to create.
type File struct {
	Path   string
	Text   string
	Format Format
	Exists bool
	Disk   State // the file as it was when it was last read or written
}

// State tells whether a file still holds what it held before. The zero value
// stands for a file that does not exist.
type State struct {
	Exists bool
	Size   int64
	Mod    time.Time
	Sum    [sha256.Size]byte // of the contents; zero if too large to be read
}

// Same reports whether both hold the same contents, whenever written.
func (s State) Same(o State) bool {
	if s.Exists != o.Exists || s.Size != o.Size || s.Sum != o.Sum {
		return false
	}
	return s.Sum != [sha256.Size]byte{} || s.Mod.Equal(o.Mod)
}

// Look returns the state of path now. If size and time still match last, it
// trusts them and does not read the file; pass State{} to be sure.
func Look(path string, last State) (State, error) {
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	if !info.Mode().IsRegular() {
		return State{}, fmt.Errorf("not a regular file: %s", path)
	}
	now := State{Exists: true, Size: info.Size(), Mod: info.ModTime()}
	if last.Exists && last.Size == now.Size && last.Mod.Equal(now.Mod) {
		return last, nil
	}
	if now.Size > MaxSize {
		return now, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return State{}, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxSize+1))
	if err != nil {
		return State{}, err
	}
	// The time is from before reading, so a write during it is noticed later.
	now.Size = int64(len(data))
	if now.Size <= MaxSize {
		now.Sum = sha256.Sum256(data)
	}
	return now, nil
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
	disk := State{Exists: true, Size: int64(len(data)), Mod: info.ModTime(), Sum: sha256.Sum256(data)}
	return &File{Path: abs, Text: text, Format: format, Exists: true, Disk: disk}, nil
}

// Read reads a text that is not in a file, such as the output of a program.
func Read(r io.Reader) (*File, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxSize+1))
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
	return &File{Text: text, Format: format}, nil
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
// interrupted save leaves the previous contents in place. known is the state
// the caller believes the file to have; State{} creates a new file. If the disk
// holds anything else, Save changes nothing and returns ErrChanged or ErrExists
// with the state it found. Because the file is replaced, other hard links to it
// keep the old contents.
func Save(path, text string, format Format, known State) (State, error) {
	return save(path, text, format, known, platform.Replace)
}

func save(path, text string, format Format, known State, replace func(tmp, dst string) error) (_ State, err error) {
	if !storable(text) {
		return State{}, errors.New("the text contains characters that cannot be saved")
	}
	data := encode(text, format)
	if len(data) > MaxSize {
		return State{}, ErrTooLarge // it could not be opened again
	}
	mode, now := fs.FileMode(0o644), State{}
	// Write to what a symbolic link points at instead of replacing the link.
	target, err := filepath.EvalSymlinks(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if _, lerr := os.Lstat(path); lerr == nil {
			return State{}, fmt.Errorf("link points to a missing file: %s", path)
		}
		if known.Exists {
			return State{}, ErrChanged
		}
		target = path
	case err != nil:
		return State{}, err
	default:
		info, err := os.Stat(target)
		if err != nil {
			return State{}, err
		}
		if !info.Mode().IsRegular() {
			if !known.Exists {
				return State{}, ErrExists
			}
			return State{}, fmt.Errorf("not a regular file: %s", path)
		}
		// Read it in full: size and time can miss a change.
		if now, err = Look(target, State{}); err != nil {
			return State{}, err
		}
		if !known.Exists {
			return now, ErrExists
		}
		if !now.Same(known) {
			return now, ErrChanged
		}
		if info.Mode().Perm()&0o200 == 0 {
			return now, fmt.Errorf("file is read-only: %s", path)
		}
		mode = info.Mode().Perm()
	}

	f, err := os.CreateTemp(filepath.Dir(target), ".rise-*.tmp")
	if err != nil {
		return State{}, err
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
		return State{}, err
	}
	saved := State{Exists: true, Size: int64(len(data)), Sum: sha256.Sum256(data)}
	if info, serr := os.Stat(tmp); serr == nil {
		saved.Mod = info.ModTime()
	}
	if !known.Exists {
		// Link fails if the name was taken in the meantime. Some file systems
		// cannot link, so fall back to the plain replacement below.
		if lerr := os.Link(tmp, target); lerr == nil {
			os.Remove(tmp)
			return saved, nil
		} else if errors.Is(lerr, fs.ErrExist) {
			err = ErrExists
			return State{}, err
		}
	}
	// Writing took a moment, so look once more. A change in the instant that is
	// left cannot be caught.
	again, err := Look(target, now)
	if err == nil && !again.Same(now) {
		err = ErrChanged
		if !known.Exists {
			err = ErrExists
		}
	}
	if err != nil {
		return again, err
	}
	if err = replace(tmp, target); err != nil {
		// If the original is gone, the temporary file is the only copy left.
		if _, serr := os.Stat(target); known.Exists && errors.Is(serr, fs.ErrNotExist) {
			keep = true
			return State{}, fmt.Errorf("%w; your text is in %s", err, tmp)
		}
		return State{}, err
	}
	return saved, nil
}
