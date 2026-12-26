package platform

import "testing"

func TestOrderedOutput(t *testing.T) {
	got := ""
	o := &orderedOutput{write: func(b []byte) (int, error) { got = string(b); return len(b), nil }}
	const pic = "\x1b]1337;File=inline=1:AAAA\a"
	for _, c := range [][2]string{
		{"text", "text"},
		{"\x1b[2;3H" + pic, "\x1b[2;3H\x1b[?25h" + pic},
		{"\x1b[?25l", "\x1b[?25l"},
		{"a" + pic + pic, "a\x1b[?25h" + pic + "\x1b[?25h" + pic + "\x1b[?25l"},
		{"\x1b[?25h" + pic, "\x1b[?25h\x1b[?25h" + pic},
	} {
		if n, err := o.Write([]byte(c[0])); n != len(c[0]) || err != nil || got != c[1] {
			t.Errorf("%q: %d, %v, %q", c[0], n, err, got)
		}
	}
}
