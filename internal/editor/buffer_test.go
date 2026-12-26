package editor

import (
	"math/rand"
	"strings"
	"testing"
)

// checkBuffer compares the text and counts, and the bounds of the lines within
// reach of line near, or of all lines if near is negative.
func checkBuffer(t *testing.T, b *buffer, want string, near int) {
	t.Helper()
	if got := b.String(); got != want {
		t.Fatalf("text differs: %d bytes, want %d", len(got), len(want))
	}
	if b.nl != strings.Count(want, "\n") || b.crlf != strings.Count(want, "\r\n") || b.size != len(want) {
		t.Fatalf("counts nl=%d crlf=%d size=%d", b.nl, b.crlf, b.size)
	}
	off := 0
	lines := strings.SplitAfter(want, "\n")
	for i, l := range lines {
		// Always include the last lines, which every edit moves.
		if near >= 0 && (i < near-20 || i > near+20) && i < len(lines)-5 {
			off += len(l)
			continue
		}
		content := strings.TrimSuffix(l, "\n")
		if len(content) < len(l) {
			content = strings.TrimSuffix(content, "\r")
		}
		if s, e := b.lineBounds(i); s != off || e != off+len(content) {
			t.Fatalf("line %d bounds = %d,%d want %d,%d", i, s, e, off, off+len(content))
		}
		if got := b.lineOf(off); got != i {
			t.Fatalf("lineOf(%d) = %d want %d", off, got, i)
		}
		off += len(l)
	}
}

func TestBufferMatchesPlainString(t *testing.T) {
	t.Parallel()
	pieces := []string{"a", "\n", "\r\n", "\r", "héllo", "世界", strings.Repeat("long text\r\n", 900), ""}
	round := func(t *testing.T, seed int64) {
		rng := rand.New(rand.NewSource(seed))
		want := strings.Repeat("some line\nother\r\n", rng.Intn(700))
		b := newBuffer(want)
		checkBuffer(t, b, want, 0)
		for range 40 {
			off := rng.Intn(len(want) + 1)
			del := min(rng.Intn(20), len(want)-off)
			if rng.Intn(8) == 0 {
				del = rng.Intn(len(want) - off + 1)
			}
			ins := pieces[rng.Intn(len(pieces))]
			b.replace(off, del, ins)
			want = want[:off] + ins + want[off+del:]
			checkBuffer(t, b, want, strings.Count(want[:off], "\n"))
		}
		checkBuffer(t, b, want, -1)
	}
	for seed := range int64(30) {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			round(t, seed)
		})
	}
}

func TestBufferStaysCompact(t *testing.T) {
	b := newBuffer(strings.Repeat("x", 1<<20))
	for b.size > 1000 {
		b.replace(b.size/2, 100, "")
	}
	if len(b.chunks) > 4 {
		t.Errorf("%d chunks left for %d bytes", len(b.chunks), b.size)
	}
}

func TestEOLChoice(t *testing.T) {
	for text, want := range map[string]string{
		"":               "\n",
		"no ending":      "\n",
		"a\rb":           "\n",
		"a\nb\n":         "\n",
		"a\r\nb":         "\r\n",
		"a\r\nb\r\nc\nd": "\r\n",
		"a\nb\nc\r\nd":   "\n",
	} {
		if got := newBuffer(text).eol; got != want {
			t.Errorf("%q: eol %q, want %q", text, got, want)
		}
	}
}
