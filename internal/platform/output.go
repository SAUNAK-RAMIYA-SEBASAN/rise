package platform

import (
	"bytes"
	"os"
)

const (
	showCursor = "\x1b[?25h"
	hideCursor = "\x1b[?25l"
	inlineData = "\x1b]1337;"
)

// orderedOutput writes to a terminal behind an old version of ConPTY, the layer
// Windows puts between a program and its terminal. It passes pictures on at
// once, but tells where the cursor is only while the cursor is visible, so with
// a hidden one pictures end up in the wrong place. Bubble Tea writes each
// screen in one piece, which this relies on.
type orderedOutput struct {
	f      *os.File
	write  func([]byte) (int, error)
	hidden bool
}

// These four make it a terminal for Bubble Tea. Embedding the file would also
// offer ways to write past Write.
func (o *orderedOutput) Read(p []byte) (int, error) { return o.f.Read(p) }
func (o *orderedOutput) Close() error               { return o.f.Close() }
func (o *orderedOutput) Fd() uintptr                { return o.f.Fd() }

func (o *orderedOutput) Write(p []byte) (int, error) {
	if show, hide := bytes.LastIndex(p, []byte(showCursor)), bytes.LastIndex(p, []byte(hideCursor)); show != hide {
		o.hidden = hide > show
	}
	out := p
	if bytes.Contains(p, []byte(inlineData)) {
		out = bytes.ReplaceAll(p, []byte(inlineData), []byte(showCursor+inlineData))
		if o.hidden {
			out = append(out, hideCursor...)
		}
	}
	if n, err := o.write(out); err != nil {
		return min(n, len(p)), err
	}
	return len(p), nil
}
