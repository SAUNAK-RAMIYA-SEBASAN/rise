package svg

import (
	"cmp"
	"image/color"
	"math"
	"slices"
	"strings"
)

const (
	maxEdges = 1_000_000
	samples  = 5 // rows of samples in a pixel; across, the area is exact
)

type edge struct {
	x, y0, y1 float64 // x is where it is at y0
	slope     float64
	at        float64 // where it is in the current row
	dir       int
}

// raster fills polygons.
type raster struct {
	c     *canvas
	edges []edge
	cover []float64
}

func (r *raster) reset(c *canvas) { r.c, r.edges = c, r.edges[:0] }

// add adds a polygon. With solid set it covers what is inside it whatever way
// around it goes, so that it can overlap others.
func (r *raster) add(pts []point, m matrix, solid bool) {
	r.c.spend(4 * len(pts))
	turn := 1
	if solid {
		area := 0.0
		for i, p := range pts {
			q := pts[(i+1)%len(pts)]
			area += p.x*q.y - q.x*p.y
		}
		if area*(m.a*m.d-m.b*m.c) < 0 {
			turn = -1
		}
	}
	if len(r.edges)+len(pts) > maxEdges {
		fail(ErrCostly)
	}
	first := m.apply(pts[0])
	a := first
	for i := range pts {
		b := first
		if i+1 < len(pts) {
			b = m.apply(pts[i+1])
		}
		if !(math.Abs(b.x) < 1e9 && math.Abs(b.y) < 1e9) { // also NaN
			fail(ErrBroken)
		}
		e := edge{x: a.x, y0: a.y, y1: b.y, dir: turn}
		if a.y > b.y {
			e = edge{x: b.x, y0: b.y, y1: a.y, dir: -turn}
		}
		if e.y1 > 0 && e.y0 < float64(r.c.h) && e.y0 != e.y1 {
			e.slope = (b.x - a.x) / (b.y - a.y)
			r.edges = append(r.edges, e)
		}
		a = b
	}
}

// shader returns the color of a pixel, premultiplied and up to 255.
type shader struct {
	plain [4]float64
	at    func(x, y int) [4]float64 // nil if all pixels are plain
}

func (r *raster) draw(evenOdd bool, shade shader) {
	if len(r.edges) == 0 {
		return
	}
	c, w := r.c, r.c.w
	c.spend(20 * len(r.edges))
	slices.SortFunc(r.edges, func(a, b edge) int { return cmp.Compare(a.y0, b.y0) })
	if len(r.cover) != w+2 {
		r.cover = make([]float64, w+2)
	}
	bottom := 0.0
	for _, e := range r.edges {
		bottom = max(bottom, e.y1)
	}
	next := 0
	var active []edge
	for y := max(int(r.edges[0].y0), 0); y < min(int(math.Ceil(bottom)), c.h); y++ {
		left, right := w, 0
		for s := range samples {
			at := float64(y) + (float64(s)+0.5)/samples
			before := next
			for next < len(r.edges) && r.edges[next].y0 <= at {
				active = append(active, r.edges[next])
				next++
			}
			active = slices.DeleteFunc(active, func(e edge) bool { return e.y1 <= at })
			c.spend(1 + 8*len(active))
			for i := range active {
				e := &active[i]
				e.at = min(max(e.x+(at-e.y0)*e.slope, 0), float64(w))
			}
			if next-before > 30 {
				c.spend(60 * len(active))
				slices.SortFunc(active, func(a, b edge) int { return cmp.Compare(a.at, b.at) })
			} else {
				// They are almost in order from the row before.
				for i := 1; i < len(active); i++ {
					e, j := active[i], i
					for ; j > 0 && active[j-1].at > e.at; j-- {
						active[j] = active[j-1]
					}
					if j < i {
						c.spend(2 * (i - j))
						active[j] = e
					}
				}
			}
			wind := 0
			for i := 0; i+1 < len(active); i++ {
				wind += active[i].dir
				from, to := active[i].at, active[i+1].at
				if wind == 0 || evenOdd && wind&1 == 0 || from == to {
					continue
				}
				// Each end changes the sum of everything to its right.
				a, b := int(from), int(to)
				fa, fb := from-float64(a), to-float64(b)
				r.cover[a] += 1 - fa
				r.cover[a+1] += fa
				r.cover[b] -= 1 - fb
				r.cover[b+1] -= fb
				left, right = min(left, a), max(right, b+1)
			}
		}
		if left >= right {
			continue
		}
		simple := shade.at == nil && shade.plain[3] == 255 && c.clip == nil
		if simple {
			c.spend(2 * (right - left))
		} else {
			c.spend(10 * (right - left))
		}
		sum := 0.0
		for x := left; x < min(right, w); x++ {
			sum += r.cover[x]
			k := min(sum/samples, 1)
			if c.clip != nil {
				k *= float64(c.clip[y*w+x]) / 255
			}
			if k < 1.0/512 {
				continue
			}
			at := 4 * (y*w + x)
			v := shade.plain
			if simple && k > 0.999 {
				for i := range v {
					c.dst.Pix[at+i] = uint8(v[i] + 0.5)
				}
				continue
			}
			if shade.at != nil {
				v = shade.at(x, y)
			}
			for i := range v {
				v[i] *= k
			}
			over(c.dst.Pix[at:at+4:at+4], v)
		}
		clear(r.cover[left:min(right+1, w+2)])
	}
}

// over puts a color, premultiplied, on top of a pixel.
func over(dst []uint8, v [4]float64) {
	rest := 1 - v[3]/255
	for i := range v {
		dst[i] = uint8(min(v[i]+float64(dst[i])*rest+0.5, 255))
	}
}

func premultiplied(c color.NRGBA, opacity float64) [4]float64 {
	a := float64(c.A) * opacity
	return [4]float64{float64(c.R) * a / 255, float64(c.G) * a / 255, float64(c.B) * a / 255, a}
}

// shader prepares a paint for a shape whose size in its own units is box.
func (c *canvas) shader(p paint, opacity float64, box rect, m matrix) shader {
	plain := func(col color.NRGBA) shader { return shader{plain: premultiplied(col, opacity)} }
	if p.kind != gradientPaint {
		return plain(p.color)
	}
	// A gradient may take what it lacks from another one.
	chain := []*node{p.ref}
	for n := p.ref; len(chain) < 10; {
		href := n.attr("href")
		if n = c.ids[strings.TrimPrefix(href, "#")]; !strings.HasPrefix(href, "#") || n == nil {
			break
		}
		chain = append(chain, n)
	}
	get := func(name string) string {
		for _, n := range chain {
			if v := n.attr(name); v != "" {
				return v
			}
		}
		return ""
	}
	type mark struct {
		at    float64
		color [4]float64
		plain color.NRGBA
	}
	var marks []mark
	for _, n := range chain {
		c.read(n.size)
		for _, k := range n.kids {
			if k.name != "stop" {
				continue
			}
			if len(marks) >= 1000 {
				fail(ErrCostly)
			}
			at, _ := length(k.attr("offset"), 1, 1)
			at = min(max(at, 0), 1)
			if len(marks) > 0 {
				at = max(at, marks[len(marks)-1].at)
			}
			col, alpha := c.stop(k)
			marks = append(marks, mark{at, premultiplied(col, alpha*opacity), col})
		}
		if len(marks) > 0 {
			break
		}
	}
	switch len(marks) {
	case 0:
		return shader{}
	case 1:
		return shader{plain: marks[0].color}
	}
	const size = 256
	c.spend(size + len(marks))
	table := make([][4]float64, size+1)
	k := 0
	for i := range table {
		t := float64(i) / size
		for k+1 < len(marks) && marks[k+1].at <= t {
			k++
		}
		table[i] = marks[k].color
		if t < marks[0].at {
			table[i] = marks[0].color
		} else if k+1 < len(marks) {
			f := (t - marks[k].at) / (marks[k+1].at - marks[k].at)
			for j := range table[i] {
				table[i][j] += (marks[k+1].color[j] - marks[k].color[j]) * f
			}
		}
	}

	gw, gh := 1.0, 1.0 // what percentages refer to
	if get("gradientUnits") == "userSpaceOnUse" {
		gw, gh = c.view(p.ref)
	} else {
		if box.w <= 0 || box.h <= 0 {
			return plain(marks[len(marks)-1].plain)
		}
		m = m.mul(matrix{box.w, 0, 0, box.h, box.x, box.y})
	}
	if t := get("gradientTransform"); t != "" {
		m = m.mul(c.transform(t))
	}
	back, ok := m.inverse()
	if !ok {
		return plain(marks[len(marks)-1].plain)
	}
	value := func(name, other string, of float64) float64 {
		s := get(name)
		if s == "" {
			s = other
		}
		v, ok := length(s, of, 16)
		if !ok {
			fail(ErrBroken)
		}
		return v
	}
	spread := get("spreadMethod")
	look := func(t float64) [4]float64 {
		switch spread {
		case "repeat":
			t -= math.Floor(t)
		case "reflect":
			if t = math.Mod(math.Abs(t), 2); t > 1 {
				t = 2 - t
			}
		}
		if !(t > 0) {
			t = 0
		}
		return table[int(min(t, 1)*size+0.5)]
	}
	if p.ref.name == "linearGradient" {
		x, y := value("x1", "0%", gw), value("y1", "0%", gh)
		dx, dy := value("x2", "100%", gw)-x, value("y2", "0%", gh)-y
		long := dx*dx + dy*dy
		if long == 0 {
			return plain(marks[len(marks)-1].plain)
		}
		return shader{at: func(px, py int) [4]float64 {
			q := back.apply(point{float64(px) + 0.5, float64(py) + 0.5})
			return look(((q.x-x)*dx + (q.y-y)*dy) / long)
		}}
	}
	cx, cy := value("cx", "50%", gw), value("cy", "50%", gh)
	r := value("r", "50%", math.Hypot(gw, gh)/math.Sqrt2)
	fx, fy := cx, cy
	if get("fx") != "" {
		fx = value("fx", "", gw)
	}
	if get("fy") != "" {
		fy = value("fy", "", gh)
	}
	if r <= 0 {
		return plain(marks[len(marks)-1].plain)
	}
	// The focus has to be inside the circle.
	if d := math.Hypot(fx-cx, fy-cy); d > r*0.99 {
		fx, fy = cx+(fx-cx)*r*0.99/d, cy+(fy-cy)*r*0.99/d
	}
	ex, ey := fx-cx, fy-cy
	inside := ex*ex + ey*ey - r*r
	return shader{at: func(px, py int) [4]float64 {
		q := back.apply(point{float64(px) + 0.5, float64(py) + 0.5})
		dx, dy := q.x-fx, q.y-fy
		a := dx*dx + dy*dy
		if a == 0 {
			return look(0)
		}
		// How far beyond q the ray from the focus meets the circle.
		b := dx*ex + dy*ey
		return look(a / (math.Sqrt(max(b*b-a*inside, 0)) - b))
	}}
}

// stop reads the color of one stop of a gradient.
func (c *canvas) stop(n *node) (color.NRGBA, float64) {
	col, alpha := color.NRGBA{A: 255}, 1.0
	set := []property{{"stop-color", n.attr("stop-color")}, {"stop-opacity", n.attr("stop-opacity")}}
	c.read(n.size)
	set = append(set, c.styled(n)...)
	c.spend(150 + 10*len(set))
	for _, p := range set {
		switch p.name {
		case "stop-color":
			if v, ok := parseColor(p.value, color.NRGBA{A: 255}); ok {
				col = v
			}
		case "stop-opacity":
			if v, ok := length(p.value, 1, 1); ok {
				alpha = min(max(v, 0), 1)
			}
		}
	}
	return col, alpha
}

// view returns the size of the drawing area around n.
func (c *canvas) view(n *node) (w, h float64) {
	for n.up != nil {
		n = n.up
	}
	_, _, box, _ := c.frame(n, 0, 0)
	return box.w, box.h
}
