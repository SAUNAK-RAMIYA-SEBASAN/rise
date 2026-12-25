package editor

import (
	"slices"
	"strings"
)

// chunkMax is the largest piece of text kept in one chunk, in bytes. It bounds
// how much an edit copies, while a 25 MB file still has only a few thousand
// chunks to walk over.
const chunkMax = 4096

type chunk struct {
	text string
	nl   int // newlines in text
}

// buffer stores the exact bytes of the file as a list of short chunks.
// Positions are byte offsets. It always holds at least one chunk.
type buffer struct {
	chunks []chunk
	size   int
	nl     int    // all "\n", including those in "\r\n"
	crlf   int    // "\r\n" pairs
	eol    string // ending for new lines
}

func newBuffer(text string) *buffer {
	b := &buffer{
		chunks: split(text),
		size:   len(text),
		nl:     strings.Count(text, "\n"),
		crlf:   strings.Count(text, "\r\n"),
		eol:    "\n",
	}
	b.pickEOL()
	return b
}

// pickEOL chooses the most common ending. When an edit removed every ending
// the previous choice stays, so rewriting a CRLF file from scratch keeps it so.
func (b *buffer) pickEOL() {
	switch {
	case b.nl == 0:
	case b.crlf > b.nl-b.crlf:
		b.eol = "\r\n"
	default:
		b.eol = "\n"
	}
}

func split(text string) []chunk {
	n := max(1, (len(text)+chunkMax-1)/chunkMax)
	out := make([]chunk, 0, n)
	for i := range n {
		// Equal parts, so an edit never leaves a tiny remainder.
		s := text[len(text)*i/n : len(text)*(i+1)/n]
		out = append(out, chunk{s, strings.Count(s, "\n")})
	}
	return out
}

// find returns the chunk holding the byte at off and the offset where that
// chunk starts. The end of the text belongs to the last chunk.
func (b *buffer) find(off int) (i, start int) {
	for i = range b.chunks {
		n := len(b.chunks[i].text)
		if off < start+n || i == len(b.chunks)-1 {
			return i, start
		}
		start += n
	}
	return i, start
}

func (b *buffer) byteAt(off int) byte {
	i, start := b.find(off)
	return b.chunks[i].text[off-start]
}

// slice returns the bytes from lo up to hi.
func (b *buffer) slice(lo, hi int) string {
	if lo >= hi {
		return ""
	}
	i, start := b.find(lo)
	if t := b.chunks[i].text; hi <= start+len(t) {
		return t[lo-start : hi-start]
	}
	var sb strings.Builder
	sb.Grow(hi - lo)
	for ; start < hi; i++ {
		t := b.chunks[i].text
		sb.WriteString(t[max(lo-start, 0):min(hi-start, len(t))])
		start += len(t)
	}
	return sb.String()
}

func (b *buffer) String() string { return b.slice(0, b.size) }

func (b *buffer) lineCount() int { return b.nl + 1 }

// lineStart returns the offset of a line's first byte, or the size of the text
// for the line after the last.
func (b *buffer) lineStart(line int) int {
	if line <= 0 {
		return 0
	}
	if line > b.nl {
		return b.size
	}
	start := 0
	for _, c := range b.chunks {
		if line > c.nl {
			line -= c.nl
			start += len(c.text)
			continue
		}
		at := 0
		for ; line > 0; line-- {
			at += strings.IndexByte(c.text[at:], '\n') + 1
		}
		return start + at
	}
	return b.size
}

// lineBounds returns where a line starts and where its content ends, not
// counting "\n" or "\r\n".
func (b *buffer) lineBounds(line int) (start, end int) {
	start = b.lineStart(line)
	if line >= b.nl {
		return start, b.size
	}
	end = b.lineStart(line+1) - 1
	if end > start && b.byteAt(end-1) == '\r' {
		end--
	}
	return start, end
}

// lineOf returns the line that holds off.
func (b *buffer) lineOf(off int) int {
	i, start := b.find(off)
	line := 0
	for _, c := range b.chunks[:i] {
		line += c.nl
	}
	return line + strings.Count(b.chunks[i].text[:off-start], "\n")
}

// replace swaps the del bytes at off for ins.
func (b *buffer) replace(off, del int, ins string) {
	around := func(n int) int {
		return strings.Count(b.slice(max(off-1, 0), min(off+n+1, b.size)), "\r\n")
	}
	b.crlf -= around(del)

	i, iStart := b.find(off)
	j, jStart := b.find(off + del)
	merged := b.chunks[i].text[:off-iStart] + ins + b.chunks[j].text[off+del-jStart:]
	// Join small leftovers with a neighbor, so deletions do not leave
	// thousands of nearly empty chunks behind.
	if len(merged) < chunkMax/4 {
		if j+1 < len(b.chunks) && len(merged)+len(b.chunks[j+1].text) <= chunkMax {
			j++
			merged += b.chunks[j].text
		} else if i > 0 && len(merged)+len(b.chunks[i-1].text) <= chunkMax {
			i--
			merged = b.chunks[i].text + merged
		}
	}
	for _, c := range b.chunks[i : j+1] {
		b.nl -= c.nl
	}
	parts := split(merged)
	for _, c := range parts {
		b.nl += c.nl
	}
	b.chunks = slices.Replace(b.chunks, i, j+1, parts...)
	b.size += len(ins) - del

	b.crlf += around(len(ins))
	b.pickEOL()
}

// withEOL converts every line ending in s, including the lone "\r" that
// terminals send when pasting, to the one this file uses.
func (b *buffer) withEOL(s string) string {
	if !strings.ContainsAny(s, "\r\n") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if b.eol != "\n" {
		s = strings.ReplaceAll(s, "\n", b.eol)
	}
	return s
}
