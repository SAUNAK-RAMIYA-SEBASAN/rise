package svg

import (
	"strings"
	"unicode"

	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// face is one of the fonts that are built in. The fonts a file asks for are
// not looked up, so that a picture is the same on every computer.
type face struct {
	font   *sfnt.Font
	buf    sfnt.Buffer
	units  float64
	glyphs map[rune]*glyph
}

type glyph struct {
	segments sfnt.Segments
	advance  float64 // for a font size of 1
}

func (c *canvas) face(st style) *face {
	name, data := "regular", goregular.TTF
	if st.mono {
		name, data = "mono", gomono.TTF
	} else if st.bold {
		name, data = "bold", gobold.TTF
	}
	if f := c.fonts[name]; f != nil {
		return f
	}
	font, err := sfnt.Parse(data)
	if err != nil {
		fail(err)
	}
	f := &face{font: font, units: float64(font.UnitsPerEm()), glyphs: map[rune]*glyph{}}
	if c.fonts == nil {
		c.fonts = map[string]*face{}
	}
	c.fonts[name] = f
	return f
}

func (f *face) glyph(r rune) *glyph {
	if g := f.glyphs[r]; g != nil {
		return g
	}
	i, err := f.font.GlyphIndex(&f.buf, r)
	if err != nil || i == 0 {
		fail(unsupported("letters or symbols"))
	}
	size := fixed.I(int(f.units))
	segments, err := f.font.LoadGlyph(&f.buf, i, size, nil)
	if err != nil {
		fail(ErrBroken)
	}
	advance, err := f.font.GlyphAdvance(&f.buf, i, size, 0)
	if err != nil {
		fail(ErrBroken)
	}
	g := &glyph{append(sfnt.Segments(nil), segments...), float64(advance) / 64 / f.units}
	f.glyphs[r] = g
	return g
}

// letter is a character and where it goes. A part starts at each one with a
// position of its own.
type letter struct {
	r      rune
	st     *style
	starts bool
	x, y   float64 // the position of a start
	dx, dy float64
	length float64 // of the whole part, if the file says
}

type writer struct {
	c       *canvas
	letters []letter
	space   bool // the last character was a space, so another one is not shown
}

func (c *canvas) text(n *node, st style, m matrix) {
	w := &writer{c: c, space: true}
	w.collect(n, st, true)
	for i := len(w.letters) - 1; i >= 0 && w.letters[i].r == ' ' && n.attr("space") != "preserve"; i-- {
		w.letters = w.letters[:i]
	}
	at := point{}
	for from := 0; from < len(w.letters); {
		to := from + 1
		for to < len(w.letters) && !w.letters[to].starts {
			to++
		}
		at = c.write(w.letters[from:to], at, m)
		from = to
	}
}

func (w *writer) collect(n *node, st style, top bool) {
	if w.c.depth++; w.c.depth > maxDepth {
		fail(ErrCostly)
	}
	defer func() { w.c.depth-- }()
	list := func(name string, of float64) (out []float64) {
		for part := range strings.FieldsFuncSeq(n.attr(name), func(r rune) bool { return r == ',' || unicode.IsSpace(r) }) {
			out = append(out, w.c.size(part, of, st))
		}
		w.c.spend(len(out))
		return out
	}
	x, y := list("x", st.view.w), list("y", st.view.h)
	dx, dy := list("dx", st.view.w), list("dy", st.view.h)
	for _, v := range list("rotate", 1) {
		if v != 0 {
			fail(unsupported("turned letters"))
		}
	}
	if top {
		if len(x) == 0 {
			x = []float64{0}
		}
		if len(y) == 0 {
			y = []float64{0}
		}
	}
	first := len(w.letters)
	keep := n.attr("space") == "preserve"
	for _, k := range n.kids {
		switch k.name {
		case "":
			for _, r := range k.text {
				w.c.spend(5)
				if unicode.IsSpace(r) && r != '\u00a0' {
					if r = ' '; w.space && !keep {
						continue
					}
				}
				if r == '\u00a0' {
					r = ' '
				}
				w.space = r == ' '
				if unicode.Is(unicode.Cf, r) || r < ' ' {
					continue
				}
				w.c.spend(100)
				if len(w.letters) >= 100_000 {
					fail(ErrCostly)
				}
				w.letters = append(w.letters, letter{r: r, st: &st})
			}
		case "tspan", "a":
			in := w.c.style(k, st)
			if in.opacity < 1 {
				in.fillOpacity *= in.opacity
				in.strokeOpacity *= in.opacity
			}
			if in.display {
				w.collect(k, in, false)
			}
		case "textPath", "tref", "altGlyph":
			fail(unsupported("text along a line"))
		}
	}
	own := w.letters[first:]
	for i := range own {
		l := &own[i]
		if i < len(x) && !l.starts {
			l.starts, l.x = true, x[i]
			l.y = none
		}
		if i < len(y) && (!l.starts || l.y == none) {
			if !l.starts {
				l.starts, l.x = true, none
			}
			l.y = y[i]
		}
		if i < len(dx) {
			l.dx += dx[i]
		}
		if i < len(dy) {
			l.dy += dy[i]
		}
	}
	if s := n.attr("textLength"); s != "" && len(own) > 0 && len(x) <= 1 {
		own[0].length = w.c.size(s, st.view.w, st)
	}
}

// none stands for a coordinate that goes on from the letter before.
const none = -1e300

// write draws one part and returns where the next one goes on.
func (c *canvas) write(letters []letter, at point, m matrix) point {
	first := letters[0]
	if first.x != none {
		at.x = first.x
	}
	if first.y != none {
		at.y = first.y
	}
	wide := 0.0
	for _, l := range letters {
		wide += l.dx + c.face(*l.st).glyph(l.r).advance*l.st.fontSize + l.st.spacing
	}
	stretch := 1.0
	if first.length > 0 && wide > 0 {
		stretch = first.length / wide
	}
	switch first.st.anchor {
	case "middle":
		at.x -= wide * stretch / 2
	case "end":
		at.x -= wide * stretch
	}
	var lines []line
	for i, l := range letters {
		f := c.face(*l.st)
		g := f.glyph(l.r)
		at.x += l.dx * stretch
		at.y += l.dy
		k := l.st.fontSize / f.units / 64
		base := at.y
		switch l.st.baseline {
		case "middle", "central":
			base += 0.35 * l.st.fontSize
		case "hanging", "text-before-edge", "text-top":
			base += 0.75 * l.st.fontSize
		}
		p := &pen{c: c, scale: m.scale(), lines: lines}
		to := func(q fixed.Point26_6) point {
			return point{at.x + float64(q.X)*k*stretch, base + float64(q.Y)*k}
		}
		for _, s := range g.segments {
			switch s.Op {
			case sfnt.SegmentOpMoveTo:
				p.close()
				p.move(to(s.Args[0]))
			case sfnt.SegmentOpLineTo:
				p.line(to(s.Args[0]))
			case sfnt.SegmentOpQuadTo:
				p.quad(to(s.Args[0]), to(s.Args[1]))
			case sfnt.SegmentOpCubeTo:
				p.cubic(to(s.Args[0]), to(s.Args[1]), to(s.Args[2]))
			}
		}
		p.close()
		lines = p.lines
		at.x += (g.advance*l.st.fontSize + l.st.spacing) * stretch
		if i+1 == len(letters) || letters[i+1].st != l.st || len(lines) > 2000 {
			st := *l.st
			st.evenOdd = false
			c.paint(lines, st, m)
			lines = nil
		}
	}
	return at
}
