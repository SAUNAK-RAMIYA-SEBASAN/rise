package editor

import (
	"math/rand"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// wrapped returns the drawn text of each row, without the hanging indent.
func wrapped(t *testing.T, text string, width int) (rows []string, l *layout) {
	t.Helper()
	b := newBuffer(text)
	l = newLayout(b, 0, len(text), width)
	pos := 0
	for i := range l.rows {
		cs, next := l.row(b, 0, len(text), width, i)
		s, cells := "", l.indent(i)
		for _, c := range cs {
			if c.Start+l.rows[i].off != pos {
				t.Fatalf("row %d: cluster at %d, want %d", i, c.Start+l.rows[i].off, pos)
			}
			pos = l.rows[i].off + c.End
			s += c.Text
			cells += c.Width
		}
		if cells > width {
			t.Fatalf("row %d is %d cells, more than %d", i, cells, width)
		}
		if next != pos {
			t.Fatalf("row %d ends at %d, next starts at %d", i, pos, next)
		}
		rows = append(rows, s)
	}
	if pos != len(text) {
		t.Fatalf("rows cover %d of %d bytes", pos, len(text))
	}
	return rows, l
}

func TestWrap(t *testing.T) {
	tests := []struct {
		name, text string
		width      int
		want       []string
	}{
		{"empty", "", 10, []string{""}},
		{"fits exactly", "hello", 5, []string{"hello"}},
		{"at words", "hello big world", 10, []string{"hello big ", "world"}},
		{"space after a full row", "hello world", 5, []string{"hello", "world"}},
		{"long word", "abcdefgh", 3, []string{"abc", "def", "gh"}},
		{"long word after a short one", "a bcdefgh", 4, []string{"a ", "bcde", "fgh"}},
		{"only spaces", "       ", 3, []string{"   ", "   "}},
		{"wide at the edge", "a世界", 4, []string{"a世", "界"}},
		{"wide in one column", "世a", 1, []string{"\ufffd", "a"}},
		{"joined emoji", "👩‍💻👩‍💻", 3, []string{"👩‍💻", "👩‍💻"}},
		{"combining", "e\u0301e\u0301e\u0301", 2, []string{"e\u0301e\u0301", "e\u0301"}},
		{"tab clipped", "abc\tdef", 3, []string{"abc", "def"}},
		{"tab", "a\tb", 10, []string{"a   b"}},
		{"tab wider than the view", "\tb", 2, []string{"  ", "b"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got, _ := wrapped(t, tt.text, tt.width); !slices.Equal(got, tt.want) {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestHangingIndent(t *testing.T) {
	for _, tt := range []struct {
		prefix string
		hang   int
	}{
		{"", 0}, {"- ", 2}, {"* ", 2}, {"+ ", 2}, {"12. ", 4}, {"3) ", 3},
		{"  - ", 4}, {"> ", 2}, {"> > ", 4}, {">", 1}, {"> - ", 4}, {"- [ ] ", 6}, {"- [x] ", 6},
		{"-", 0}, {"**", 0}, {"12.", 0}, {"1234567890. ", 0}, {"    ", 0},
	} {
		text := tt.prefix + strings.Repeat("word ", 20)
		rows, l := wrapped(t, text, 40)
		if l.hang != tt.hang {
			t.Errorf("%q: indent %d, want %d", tt.prefix, l.hang, tt.hang)
		}
		if len(rows) < 2 {
			t.Errorf("%q did not wrap", tt.prefix)
		}
	}

	// Kept at exactly half of the width, dropped above it.
	if _, l := wrapped(t, "> > some words here", 8); l.hang != 4 {
		t.Errorf("indent at half the width = %d, want 4", l.hang)
	}
	if _, l := wrapped(t, "> > some words here", 7); l.hang != 0 {
		t.Errorf("indent above half the width = %d, want 0", l.hang)
	}
	// A long word gains nothing from leaving the marker alone on its row.
	if rows, _ := wrapped(t, "- abcdefghijkl", 8); rows[0] != "- abcdef" {
		t.Errorf("first row %q", rows[0])
	}
}

var nasty = []string{
	"a", "word ", " ", "   ", "\t", "- ", "> ", "1. ", "世", "界界", "e\u0301", "\u0301", "\u200d", "👩‍💻",
	"👩", "💻", "🇺🇸", "🇺", "\r", "\x1b[31m", "\x00", "\x08", "\x7f", "\u009b", "\u202e", "\u2066", "\u2028",
	"\ufeff", "\xff", "\xe4\xb8", "\x80", "\u0600", "\u1100", "\u1161", "\u200b", "averyveryverylongword",
}

func randomText(rng *rand.Rand, n int) string {
	var sb strings.Builder
	for range rng.Intn(n + 1) {
		sb.WriteString(nasty[rng.Intn(len(nasty))])
	}
	return sb.String()
}

func TestWrapCoversHostileText(t *testing.T) {
	t.Parallel()
	rng := rand.New(rand.NewSource(2))
	for range 3000 {
		wrapped(t, randomText(rng, 40), 1+rng.Intn(30))
	}
}

func TestLayoutUpdateMatchesFullWrap(t *testing.T) {
	t.Parallel()
	for seed := range int64(8) {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			checkLayoutUpdates(t, rand.New(rand.NewSource(seed)))
		})
	}
}

func checkLayoutUpdates(t *testing.T, rng *rand.Rand) {
	for range 500 {
		width := 1 + rng.Intn(25)
		text := randomText(rng, 120)
		b := newBuffer(text)
		l := newLayout(b, 0, len(text), width)
		for range 6 {
			at := rng.Intn(b.size + 1)
			del := min(rng.Intn(6), b.size-at)
			ins := randomText(rng, 2)
			b.replace(at, del, ins)
			l = l.update(b, 0, b.size, width, at, del, len(ins))
			if want := newLayout(b, 0, b.size, width); !reflect.DeepEqual(l, want) {
				t.Fatalf("width %d, %q after +%q at %d -%d:\n got %+v\nwant %+v", width, b.String(), ins, at, del, l, want)
			}
		}
	}
}
