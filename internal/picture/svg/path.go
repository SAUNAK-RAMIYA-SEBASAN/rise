package svg

import (
	"math"
	"strconv"
	"strings"
)

type point struct{ x, y float64 }

// matrix maps (x, y) to (a·x + c·y + e, b·x + d·y + f).
type matrix struct{ a, b, c, d, e, f float64 }

var identity = matrix{a: 1, d: 1}

func (m matrix) mul(n matrix) matrix {
	return matrix{
		m.a*n.a + m.c*n.b, m.b*n.a + m.d*n.b,
		m.a*n.c + m.c*n.d, m.b*n.c + m.d*n.d,
		m.a*n.e + m.c*n.f + m.e, m.b*n.e + m.d*n.f + m.f,
	}
}

func (m matrix) apply(p point) point {
	return point{m.a*p.x + m.c*p.y + m.e, m.b*p.x + m.d*p.y + m.f}
}

func (m matrix) inverse() (matrix, bool) {
	det := m.a*m.d - m.b*m.c
	if det == 0 || math.IsNaN(det) || math.IsInf(det, 0) {
		return identity, false
	}
	return matrix{
		m.d / det, -m.b / det, -m.c / det, m.a / det,
		(m.c*m.f - m.d*m.e) / det, (m.b*m.e - m.a*m.f) / det,
	}, true
}

// scale is how much m enlarges, at most.
func (m matrix) scale() float64 { return max(math.Hypot(m.a, m.b), math.Hypot(m.c, m.d)) }

// transform reads the value of a transform attribute.
func (c *canvas) transform(s string) matrix {
	c.read(len(s))
	m := identity
	for {
		s = strings.TrimLeft(s, ", \t\r\n")
		if s == "" {
			return m
		}
		name, rest, ok := strings.Cut(s, "(")
		in, after, ok2 := strings.Cut(rest, ")")
		if !ok || !ok2 {
			fail(ErrBroken)
		}
		s = after
		// Styles use units here, attributes do not.
		var v []float64
		for part := range strings.FieldsFuncSeq(in, func(r rune) bool { return strings.ContainsRune(", \t\r\n", r) }) {
			if p, ok := strings.CutSuffix(part, "deg"); ok {
				part = p
			}
			list := numbers(part)
			if n, ok := length(part, 1, 16); ok {
				list = []float64{n}
			}
			if len(list) == 0 || len(v) > 6 {
				fail(ErrBroken)
			}
			v = append(v, list...)
		}
		get := func(i int, other float64) float64 {
			if i < len(v) {
				return v[i]
			}
			return other
		}
		rad := get(0, 0) * math.Pi / 180
		sin, cos := math.Sincos(rad)
		var t matrix
		switch strings.TrimSpace(name) {
		case "translate":
			t = matrix{1, 0, 0, 1, get(0, 0), get(1, 0)}
		case "translateX":
			t = matrix{1, 0, 0, 1, get(0, 0), 0}
		case "translateY":
			t = matrix{1, 0, 0, 1, 0, get(0, 0)}
		case "scale":
			t = matrix{get(0, 1), 0, 0, get(1, get(0, 1)), 0, 0}
		case "rotate":
			x, y := get(1, 0), get(2, 0)
			t = matrix{1, 0, 0, 1, x, y}.mul(matrix{cos, sin, -sin, cos, 0, 0}).mul(matrix{1, 0, 0, 1, -x, -y})
		case "skewX":
			t = matrix{1, 0, math.Tan(rad), 1, 0, 0}
		case "skewY":
			t = matrix{1, math.Tan(rad), 0, 1, 0, 0}
		case "matrix":
			if len(v) != 6 {
				fail(ErrBroken)
			}
			t = matrix{v[0], v[1], v[2], v[3], v[4], v[5]}
		default:
			fail(unsupported("a transformation"))
		}
		m = m.mul(t)
	}
}

// line is a path made of straight pieces.
type line struct {
	pts    []point
	closed bool
}

func bounds(lines []line) rect {
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, l := range lines {
		for _, p := range l.pts {
			x0, y0, x1, y1 = min(x0, p.x), min(y0, p.y), max(x1, p.x), max(y1, p.y)
		}
	}
	return rect{x0, y0, x1 - x0, y1 - y0}
}

// pen turns curves into lines.
type pen struct {
	c     *canvas
	scale float64 // from its units to pixels
	wide  float64 // half the width of the stroke
	lines []line
	at    point
	start point
	count int
}

func (p *pen) spend() {
	if p.count++; p.count > maxEdges {
		fail(ErrCostly)
	}
	p.c.spend(10)
}

func (p *pen) move(to point) {
	p.spend()
	p.lines = append(p.lines, line{pts: []point{to}})
	p.at, p.start = to, to
}

func (p *pen) line(to point) {
	p.spend()
	if len(p.lines) == 0 || p.lines[len(p.lines)-1].closed {
		p.move(p.at)
	}
	l := &p.lines[len(p.lines)-1]
	l.pts = append(l.pts, to)
	p.at = to
}

func (p *pen) close() {
	if len(p.lines) > 0 {
		p.lines[len(p.lines)-1].closed = true
		p.at = p.start
	}
}

// A line that stands in for a part of a curve may be this far from it, in
// pixels, and a curve has at most so many of them.
const (
	maxOff   = 0.1
	maxSteps = 400
)

// steps returns how many lines a curve needs. bend is the largest second
// derivative of the curve, and turn how far it turns at most. The outer edge of
// a wide stroke is longer than the curve itself.
func (p *pen) steps(bend, turn float64) int {
	n := math.Sqrt((bend + p.wide*turn*turn) * p.scale / (8 * maxOff))
	if math.IsNaN(n) {
		fail(ErrBroken)
	}
	return int(min(math.Ceil(n), maxSteps-2)) + 2
}

// turned returns the angle between the directions a to b and b to c.
func turned(a, b, c point) float64 {
	x1, y1, x2, y2 := b.x-a.x, b.y-a.y, c.x-b.x, c.y-b.y
	return math.Abs(math.Atan2(x1*y2-y1*x2, x1*x2+y1*y2))
}

// bent returns how far b is from the middle between a and c, twice.
func bent(a, b, c point) float64 { return math.Hypot(a.x-2*b.x+c.x, a.y-2*b.y+c.y) }

// along returns the place of point i of n. The first and the last are close to
// the ends, so that corners and line ends there point in the right direction.
func along(i, n int) float64 {
	const near = 0.002
	return min(max(float64(i)/float64(n), near), 1-near)
}

func distance(a, b point) float64 { return math.Hypot(a.x-b.x, a.y-b.y) }

func (p *pen) cubic(b, c, to point) {
	a := p.at
	n := p.steps(6*max(bent(a, b, c), bent(b, c, to)), turned(a, b, c)+turned(b, c, to))
	for i := range n + 1 {
		t := along(i, n)
		s := 1 - t
		k0, k1, k2, k3 := s*s*s, 3*s*s*t, 3*s*t*t, t*t*t
		p.line(point{k0*a.x + k1*b.x + k2*c.x + k3*to.x, k0*a.y + k1*b.y + k2*c.y + k3*to.y})
	}
	p.line(to)
}

func (p *pen) quad(b, to point) {
	a := p.at
	n := p.steps(2*bent(a, b, to), turned(a, b, to))
	for i := range n + 1 {
		t := along(i, n)
		s := 1 - t
		p.line(point{s*s*a.x + 2*s*t*b.x + t*t*to.x, s*s*a.y + 2*s*t*b.y + t*t*to.y})
	}
	p.line(to)
}

// arc follows the notes on arcs in the SVG specification.
func (p *pen) arc(rx, ry, angle float64, large, sweep bool, to point) {
	from := p.at
	rx, ry = math.Abs(rx), math.Abs(ry)
	if from == to {
		return
	}
	if rx == 0 || ry == 0 {
		p.line(to)
		return
	}
	sin, cos := math.Sincos(angle * math.Pi / 180)
	dx, dy := (from.x-to.x)/2, (from.y-to.y)/2
	x, y := cos*dx+sin*dy, -sin*dx+cos*dy
	if big := x*x/(rx*rx) + y*y/(ry*ry); big > 1 {
		rx, ry = rx*math.Sqrt(big), ry*math.Sqrt(big)
	}
	k := math.Sqrt(max(rx*rx*ry*ry-rx*rx*y*y-ry*ry*x*x, 0) / (rx*rx*y*y + ry*ry*x*x))
	if large == sweep {
		k = -k
	}
	cx, cy := k*rx*y/ry, -k*ry*x/rx
	mid := point{cos*cx - sin*cy + (from.x+to.x)/2, sin*cx + cos*cy + (from.y+to.y)/2}
	a0 := math.Atan2((y-cy)/ry, (x-cx)/rx)
	turn := math.Atan2((-y-cy)/ry, (-x-cx)/rx) - a0
	if sweep && turn < 0 {
		turn += 2 * math.Pi
	} else if !sweep && turn > 0 {
		turn -= 2 * math.Pi
	}
	n := p.steps(turn*turn*max(rx, ry), turn)
	for i := 1; i < n; i++ {
		s, c := math.Sincos(a0 + turn*float64(i)/float64(n))
		p.line(point{mid.x + rx*c*cos - ry*s*sin, mid.y + rx*c*sin + ry*s*cos})
	}
	p.line(to)
}

// path reads the d attribute. As the specification asks, a mistake in it ends
// the path but keeps what came before.
func (p *pen) path(d string) {
	p.c.read(len(d))
	var cmd, last byte
	var ctrl point // the last control point, for the short forms
	number := func() (float64, bool) {
		d = strings.TrimLeft(d, ", \t\r\n")
		n := numberEnd(d)
		v, err := strconv.ParseFloat(d[:n], 64)
		if err != nil {
			return 0, false
		}
		d = d[n:]
		return v, true
	}
	flag := func() (bool, bool) { // may stand without a space behind it
		d = strings.TrimLeft(d, ", \t\r\n")
		if d == "" || d[0] != '0' && d[0] != '1' {
			return false, false
		}
		v := d[0] == '1'
		d = d[1:]
		return v, true
	}
	for {
		d = strings.TrimLeft(d, ", \t\r\n")
		if d == "" {
			return
		}
		if ch := d[0]; ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' {
			cmd, d = ch, d[1:]
		} else if cmd == 0 || cmd|32 == 'z' {
			return
		} else if cmd == 'M' || cmd == 'm' { // more points after a move are lines
			cmd--
		}
		if last == 0 && cmd|32 != 'm' {
			return
		}
		var base point
		if cmd >= 'a' {
			base = p.at
		}
		ok := true
		value := func() float64 {
			v, good := number()
			ok = ok && good
			return v
		}
		next := func() point {
			x := value()
			return point{base.x + x, base.y + value()}
		}
		mirror := func(kinds string) point {
			if strings.IndexByte(kinds, last|32) < 0 {
				return p.at
			}
			return point{2*p.at.x - ctrl.x, 2*p.at.y - ctrl.y}
		}
		switch cmd | 32 {
		case 'm':
			if to := next(); ok {
				p.move(to)
			}
		case 'l':
			if to := next(); ok {
				p.line(to)
			}
		case 'h':
			if x := value(); ok {
				p.line(point{base.x + x, p.at.y})
			}
		case 'v':
			if y := value(); ok {
				p.line(point{p.at.x, base.y + y})
			}
		case 'c':
			if a, b, to := next(), next(), next(); ok {
				p.cubic(a, b, to)
				ctrl = b
			}
		case 's':
			a := mirror("cs")
			if b, to := next(), next(); ok {
				p.cubic(a, b, to)
				ctrl = b
			}
		case 'q':
			if a, to := next(), next(); ok {
				p.quad(a, to)
				ctrl = a
			}
		case 't':
			a := mirror("qt")
			if to := next(); ok {
				p.quad(a, to)
				ctrl = a
			}
		case 'a':
			rx, ry, angle := value(), value(), value()
			large, ok1 := flag()
			sweep, ok2 := flag()
			if to := next(); ok && ok1 && ok2 {
				p.arc(rx, ry, angle, large, sweep, to)
			} else {
				ok = false
			}
		case 'z':
			p.close()
		default:
			return
		}
		if !ok {
			return
		}
		last = cmd
	}
}

// dashes cuts lines into pieces.
func (c *canvas) dashes(lines []line, dash []float64, offset float64) []line {
	total := 0.0
	for _, d := range dash {
		total += d
	}
	if !(total > 0) || math.IsInf(total, 0) {
		return lines
	}
	if len(dash)%2 == 1 {
		dash = append(dash[:len(dash):len(dash)], dash...)
		total *= 2
	}
	if offset = math.Mod(offset, total); offset < 0 {
		offset += total
	}
	first := 0
	for offset >= dash[first] {
		offset -= dash[first]
		first = (first + 1) % len(dash)
	}
	var out []line
	for _, l := range lines {
		pts := l.pts
		if l.closed {
			pts = append(pts[:len(pts):len(pts)], pts[0])
		}
		at, left := first, dash[first]-offset
		var piece []point
		if at%2 == 0 {
			piece = []point{pts[0]}
		}
		for i := 1; i < len(pts); i++ {
			a, b := pts[i-1], pts[i]
			long := distance(a, b)
			if !(long < 1e9) {
				fail(ErrCostly)
			}
			done := 0.0
			for long-done > left {
				c.spend(20)
				done += left
				p := point{a.x + (b.x-a.x)*done/long, a.y + (b.y-a.y)*done/long}
				if at%2 == 0 {
					out = append(out, line{pts: append(piece, p)})
					piece = nil
				} else {
					piece = []point{p}
				}
				if len(out) > maxEdges/4 {
					fail(ErrCostly)
				}
				at = (at + 1) % len(dash)
				left = dash[at]
			}
			left -= long - done
			if at%2 == 0 {
				c.spend(1)
				piece = append(piece, b)
			}
		}
		if len(piece) > 1 {
			out = append(out, line{pts: piece})
		}
	}
	return out
}

// stroke adds the outline of a line. It is put together from simple shapes that
// overlap, which the rasterizer counts once.
func (c *canvas) stroke(l line, st style, m matrix) {
	r := st.width / 2
	// Points on top of each other have no direction.
	pts := make([]point, 0, len(l.pts)+1)
	for _, p := range l.pts {
		if len(pts) == 0 || p != pts[len(pts)-1] {
			pts = append(pts, p)
		}
	}
	closed := l.closed
	if closed && len(pts) > 1 && pts[0] == pts[len(pts)-1] {
		pts = pts[:len(pts)-1]
	}
	c.spend(10 * len(pts))
	disc := func(at point) {
		n := int(min(max(math.Pi/math.Sqrt(2*maxOff)*math.Sqrt(r*m.scale()), 8), maxSteps))
		round := make([]point, n)
		for i := range round {
			sin, cos := math.Sincos(2 * math.Pi * float64(i) / float64(n))
			round[i] = point{at.x + r*cos, at.y + r*sin}
		}
		c.raster.add(round, m, true)
	}
	if len(pts) == 1 {
		if p := pts[0]; st.round {
			disc(p)
		} else if st.square {
			c.raster.add([]point{{p.x - r, p.y - r}, {p.x + r, p.y - r}, {p.x + r, p.y + r}, {p.x - r, p.y + r}}, m, true)
		}
		return
	}
	n := len(pts) - 1
	if closed {
		n++
	}
	direction := func(i int) point {
		a, b := pts[i%len(pts)], pts[(i+1)%len(pts)]
		long := distance(a, b)
		return point{(b.x - a.x) / long, (b.y - a.y) / long}
	}
	for i := range n {
		a, b, d := pts[i], pts[(i+1)%len(pts)], direction(i)
		if !closed && st.square {
			if i == 0 {
				a = point{a.x - d.x*r, a.y - d.y*r}
			}
			if i == n-1 {
				b = point{b.x + d.x*r, b.y + d.y*r}
			}
		}
		x, y := -d.y*r, d.x*r
		c.raster.add([]point{{a.x + x, a.y + y}, {b.x + x, b.y + y}, {b.x - x, b.y - y}, {a.x - x, a.y - y}}, m, true)
		if i == n-1 && !closed {
			break
		}
		// The corner at b.
		b = pts[(i+1)%len(pts)]
		e := direction(i + 1)
		cross, dot := d.x*e.y-d.y*e.x, d.x*e.x+d.y*e.y
		if cross == 0 && dot > 0 {
			continue
		}
		if st.join == "round" && dot < 0.95 {
			disc(b)
			continue
		}
		side := r
		if cross > 0 {
			side = -r
		}
		p, q := point{b.x - d.y*side, b.y + d.x*side}, point{b.x - e.y*side, b.y + e.x*side}
		corner := []point{b, p, q}
		// 1/sin of half the angle between the lines is how far the tip is.
		if half := (1 + dot) / 2; st.join != "bevel" && st.join != "round" && half > 0 && 1/math.Sqrt(half) <= st.miter {
			k := side / (2 * half)
			corner = []point{b, p, {b.x + k*(-d.y-e.y), b.y + k*(d.x+e.x)}, q}
		}
		c.raster.add(corner, m, true)
	}
	if !closed && st.round {
		disc(pts[0])
		disc(pts[len(pts)-1])
	}
}
