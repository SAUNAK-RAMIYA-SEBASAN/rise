package textdiff

import (
	"fmt"
	"math/rand/v2"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/testspeed"
)

func show(r Result) string {
	var b strings.Builder
	for _, x := range r.Rows {
		switch x.Kind {
		case Gap:
			fmt.Fprintf(&b, "(%d)\n", x.Skipped)
		case Same:
			fmt.Fprintf(&b, "%d %s\n", x.Line+1, x.Text)
		case Old:
			fmt.Fprintf(&b, "%d-%s\n", x.Line+1, x.Text)
		case New:
			fmt.Fprintf(&b, "%d+%s\n", x.Line+1, x.Text)
		}
	}
	return b.String()
}

func TestCompare(t *testing.T) {
	ten := "1\n2\n3\n4\n5\n6\n7\n8\n9\n10"
	for _, c := range []struct{ old, new, want string }{
		{"a", "a", ""},
		{"", "a", "1-\n1+a\n"},
		{"a\n", "a", "1 a\n2-\n"},
		{"a\nb\nc", "a\nx\nc", "1 a\n2-b\n2+x\n3 c\n"},
		{ten, strings.Replace(ten, "5", "five", 1), "(1)\n2 2\n3 3\n4 4\n5-5\n5+five\n6 6\n7 7\n8 8\n(2)\n"},
		{ten, "0\n" + ten, "1+0\n2 1\n3 2\n4 3\n(7)\n"},
		{ten, ten + "\n11", "(7)\n8 8\n9 9\n10 10\n11+11\n"},
		{ten, "1\n" + strings.TrimPrefix(ten, "1\n2\n"), "1 1\n2-2\n2 3\n3 4\n4 5\n(5)\n"},
		{"a\r\nb\r\n", "a\nc\n", "1 a\n2-b\n2+c\n3 \n"},
	} {
		if got := show(Compare(c.old, c.new)); got != c.want {
			t.Errorf("%q to %q:\n%swant\n%s", c.old, c.new, got, c.want)
		}
	}
	if r := Compare("a\r\nb", "a\nb"); len(r.Rows) != 0 || !r.Endings {
		t.Errorf("line endings: %+v", r)
	}
	for _, c := range []struct {
		old, new string
		want     bool
	}{
		{"a\r\nb\n", "a\nb\r\n", true},
		{"a\r\nb\nc\n", "x\na\r\nb\nc\n", false},
		{"a\r\nb\nc\n", "x\na\r\nb\r\nc\n", true},
		{"a\nb\nc\n", "a\r\nB\r\nc\r\n", true},
		{"1\r\n2\n3\n4\n5\n6\n7\n8\nx", "1\n2\r\n3\n4\n5\n6\n7\n8\ny", true},
		{"x\n1\n2\n3\n4\n5\n6\n7\r\n8\n", "y\n1\n2\n3\n4\n5\n6\n7\n8\r\n", true},
		{"a", "b\r\n", false},
	} {
		if r := Compare(c.old, c.new); r.Endings != c.want {
			t.Errorf("%q to %q: endings differ: %v", c.old, c.new, r.Endings)
		}
	}
	r := Compare("x\nthe cät sat", "x\nthe cöt sat")
	if a, b := r.Rows[1], r.Rows[2]; a.Text[a.From:a.To] != "ä" || b.Text[b.From:b.To] != "ö" {
		t.Errorf("marked %q and %q", a.Text[a.From:a.To], b.Text[b.From:b.To])
	}
}

// The rows must tell how to make one text from the other, for any two texts.
func TestRandom(t *testing.T) {
	rng := rand.New(rand.NewPCG(3, 4))
	for n := range 20000 {
		lines := func() []string {
			out := make([]string, 1+rng.IntN(24))
			for i := range out {
				out[i] = string(rune('a' + rng.IntN(1+rng.IntN(6))))
			}
			return out
		}
		a := lines()
		b := lines()
		if n%2 == 0 { // a few edits, as is usual
			b = append([]string(nil), a...)
			for range rng.IntN(4) {
				b[rng.IntN(len(b))] = "new"
			}
		}
		r := Compare(strings.Join(a, "\n"), strings.Join(b, "\n"))
		i, j, changes := 0, 0, 0
		var last Kind
		for k, x := range r.Rows {
			if (x.Kind == Old || x.Kind == New) && (k == 0 || last == Same || last == Gap) {
				if changes >= len(r.Changes) || r.Changes[changes] != k {
					t.Fatalf("changes %v\n%s", r.Changes, show(r))
				}
				changes++
			}
			last = x.Kind
			bad := false
			switch x.Kind {
			case Gap:
				for range x.Skipped {
					bad = bad || a[i] != b[j]
					i, j = i+1, j+1
				}
			case Same:
				bad = a[i] != x.Text || b[j] != x.Text || x.Line != j
				i, j = i+1, j+1
			case Old:
				bad = a[i] != x.Text || x.Line != i
				i++
			case New:
				bad = b[j] != x.Text || x.Line != j
				j++
			}
			if bad {
				t.Fatalf("%q to %q:\n%s", a, b, show(r))
			}
		}
		if len(r.Rows) > 0 && (i != len(a) || j != len(b)) || changes != len(r.Changes) {
			t.Fatalf("%q to %q: incomplete\n%s", a, b, show(r))
		}
		if len(r.Rows) == 0 && strings.Join(a, "\n") != strings.Join(b, "\n") {
			t.Fatalf("%q to %q: no difference found", a, b)
		}
	}
}

func TestHostile(t *testing.T) {
	const size = 10 << 20
	rng := rand.New(rand.NewPCG(1, 2))
	noise := func(line, alphabet int) string {
		b := make([]byte, size)
		for i := range b {
			b[i] = byte('a' + rng.IntN(alphabet))
			if i%line == line-1 {
				b[i] = '\n'
			}
		}
		return string(b)
	}
	for name, c := range map[string][2]string{
		"line ends":     {strings.Repeat("\n", size), strings.Repeat("a\n", size/2)},
		"different":     {noise(60, 20), noise(60, 20)},
		"few kinds":     {noise(60, 1)[:size/2] + noise(2, 2)[:180_000], noise(2, 2)[:180_000] + noise(60, 1)[:size/2]},
		"one line":      {strings.Repeat("a", size), strings.Repeat("b", size)},
		"one character": {noise(50, 20), "x" + noise(50, 20)},
		"mixed endings": {strings.Repeat("a\r\nb\n", size/5), strings.Repeat("a\nb\r\n", size/5) + "c"},
		"line endings":  {strings.Repeat("\r\n", size/2), strings.Repeat("\n", size)},
	} {
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		r := Compare(c[0], c[1])
		took := time.Since(start)
		runtime.ReadMemStats(&after)
		used := (after.TotalAlloc - before.TotalAlloc) >> 20
		t.Logf("%s: %v, %d MB in all, %d rows, too many: %v", name, took, used, len(r.Rows), r.TooMany)
		if took > 3*time.Second*testspeed.Slower || used > 250 {
			t.Errorf("%s: %v, %d MB", name, took, used)
		}
		if len(r.Rows) == 0 && !r.TooMany {
			t.Errorf("%s: nothing found", name)
		}
	}
}
