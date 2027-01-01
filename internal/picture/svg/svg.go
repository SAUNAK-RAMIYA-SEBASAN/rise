// Package svg draws SVG files. It knows the parts of the format that logos,
// icons and diagrams use, and refuses the rest instead of drawing it wrong.
//
// A file can only cost a fixed amount of work: every step takes something from
// a budget, and drawing ends with ErrCostly when it is used up. Nothing in here
// opens a file or a connection, and scripts are ignored.
package svg

import (
	"bytes"
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"io"
	"math"
	"regexp"
	"strings"
	"time"

	"golang.org/x/text/encoding/charmap"
)

const (
	MaxFile = 2 << 20

	maxNodes  = 50_000
	maxDepth  = 100
	maxAttrs  = 200
	maxWork   = 400_000_000 // about two seconds
	maxTime   = 5 * time.Second
	maxLayers = 64 << 20 // bytes, for transparency, clips and masks
)

var (
	ErrCostly = errors.New("it would take too much memory or time")
	ErrBroken = errors.New("damaged image")
)

// unsupported is an error about a part of the format. The name must be one of
// ours, never text from the file.
func unsupported(what string) error {
	return errors.New("it uses " + what + ", which rise cannot draw")
}

type node struct {
	name  string // empty for text
	text  string
	attrs []xml.Attr
	kids  []*node
	up    *node

	id      string
	classes []string
	size    int // of all attributes, which is what reading them costs
}

func (n *node) attr(name string) string {
	for _, a := range n.attrs {
		if a.Name.Local == name && (a.Name.Space == "" || name == "href" || name == "space") {
			return a.Value
		}
	}
	return ""
}

// Draw draws the picture in data, no larger than w×h and than its own size,
// which it returns as well.
func Draw(data []byte, w, h int) (img *image.RGBA, width, height int, err error) {
	if len(data) > MaxFile {
		return nil, 0, 0, ErrCostly
	}
	defer func() {
		switch r := recover().(type) {
		case nil:
		case stop:
			img, err = nil, r.error
		default: // a bug in here must not end the program
			if crash {
				panic(r)
			}
			img, err = nil, ErrBroken
		}
	}()
	c := &canvas{work: maxWork, end: time.Now().Add(timeLimit), ids: map[string]*node{}}
	root := c.parse(data)
	fw, fh, box, _ := c.frame(root, 0, 0)
	if fw <= 0 || fh <= 0 || fw > 1e5 || fh > 1e5 {
		return nil, 0, 0, ErrBroken
	}
	scale := min(1, float64(max(w, 1))/fw, float64(max(h, 1))/fh)
	size := func(v float64) int { return max(int(v+0.5), 1) }
	c.scale = scale
	c.w, c.h = size(fw*scale), size(fh*scale)
	if c.w*c.h > 24_000_000 {
		return nil, 0, 0, ErrCostly
	}
	c.dst = image.NewRGBA(image.Rect(0, 0, c.w, c.h))
	m := fit(box, float64(c.w), float64(c.h), root.attr("preserveAspectRatio"))
	st := c.style(root, initial(box))
	if st.display {
		end := c.effects(&st, m, false)
		c.children(root, st, m)
		end()
	}
	c.background(st.background)
	return c.dst, size(fw), size(fh), nil
}

// Tests change these: to notice bugs, and to allow for the race detector.
var (
	crash     bool
	timeLimit = maxTime
)

// stop is what ends drawing from deep inside.
type stop struct{ error }

func fail(err error) { panic(stop{err}) }

type canvas struct {
	w, h   int
	scale  float64 // from the size the file asks for to pixels
	dst    *image.RGBA
	clip   []uint8 // how much of each pixel may be drawn on; nil means all
	work   int
	end    time.Time
	calls  int
	layers int // bytes in use for layers and clips
	nodes  int
	depth  int
	uses   int
	ids    map[string]*node
	rules  []rule
	vars   bool // a style sheet sets variables, which we do not follow
	raster raster
	fonts  map[string]*face

	// The last clip path, as charts put the same one on every line.
	lastKey  clipKey
	lastClip []uint8
}

type clipKey struct {
	n    *node
	m    matrix
	view rect
	in   *uint8
}

// spend takes work from the budget. One unit is roughly a pixel or an edge.
func (c *canvas) spend(n int) {
	if n < 0 || n > c.work {
		fail(ErrCostly)
	}
	c.work -= n
	// Should something cost more than was thought, the clock still ends it.
	if c.calls++; n > 100_000 || c.calls%256 == 0 {
		if time.Now().After(c.end) {
			fail(ErrCostly)
		}
	}
}

// read is spend for going through n bytes of text.
func (c *canvas) read(n int) { c.spend(12 * n) }

func (c *canvas) hold(bytes int) {
	if c.layers += bytes; c.layers > maxLayers {
		fail(ErrCostly)
	}
}

var entities = regexp.MustCompile(`<!ENTITY\s+(\w{1,30})\s+"([^"&<]{0,100})"\s*>`)

const namespace = "http://www.w3.org/2000/svg"

func (c *canvas) parse(data []byte) *node {
	if bytes.Contains(data, []byte("<!ENTITY")) && bytes.Count(data, []byte("&")) > 2000 {
		fail(ErrCostly) // each can stand for much more than it takes
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Entity = map[string]string{"nbsp": "\u00a0"}
	d.CharsetReader = func(name string, in io.Reader) (io.Reader, error) {
		switch strings.ToLower(name) {
		case "us-ascii", "ascii", "utf8":
			return in, nil
		case "iso-8859-1", "latin1", "windows-1252":
			return charmap.Windows1252.NewDecoder().Reader(in), nil
		}
		return nil, ErrBroken
	}
	var root, at *node
	depth := 0
	for {
		t, err := d.Token()
		if err != nil {
			if root != nil && at == nil {
				break // whatever follows the picture does not matter
			}
			fail(ErrBroken)
		}
		switch t := t.(type) {
		case xml.StartElement:
			if t.Name.Space != "" && t.Name.Space != namespace {
				if at == nil {
					fail(ErrBroken)
				}
				if d.Skip() != nil { // notes that a drawing program left for itself
					fail(ErrBroken)
				}
				continue
			}
			c.nodes++
			if depth++; c.nodes > maxNodes || depth > maxDepth || len(t.Attr) > maxAttrs {
				fail(ErrCostly)
			}
			n := &node{name: t.Name.Local, attrs: t.Copy().Attr, up: at}
			if at != nil {
				at.kids = append(at.kids, n)
			} else if root != nil || n.name != "svg" {
				fail(ErrBroken)
			} else {
				root = n
			}
			for i, a := range n.attrs {
				n.attrs[i].Value = strings.TrimSpace(a.Value)
				n.size += len(a.Value)
			}
			c.read(n.size)
			n.classes = strings.Fields(n.attr("class"))
			if n.id = n.attr("id"); n.id != "" && c.ids[n.id] == nil {
				c.ids[n.id] = n
			}
			at = n
		case xml.EndElement:
			if at != nil {
				if at.name == "style" {
					for _, k := range at.kids {
						c.css(k.text)
					}
				}
				depth--
				at = at.up
			}
		case xml.Directive:
			// Some drawing programs shorten addresses this way. Go puts the
			// values in as they are, so they cannot refer to each other.
			for _, e := range entities.FindAllSubmatch(t, 100) {
				d.Entity[string(e[1])] = string(e[2])
			}
		case xml.CharData:
			if at != nil && (at.name == "text" || at.name == "tspan" || at.name == "a" || at.name == "style") {
				if c.nodes++; c.nodes > maxNodes {
					fail(ErrCostly)
				}
				at.kids = append(at.kids, &node{text: string(t), up: at})
			}
		}
	}
	c.sortRules()
	return root
}

type rect struct{ x, y, w, h float64 }

// frame reads the size of an svg element and the part of its drawing area that
// fills it. The sizes given are for percentages, or 0 at the top.
func (c *canvas) frame(n *node, pw, ph float64) (w, h float64, box rect, hasBox bool) {
	c.read(len(n.attr("viewBox")))
	if v := numbers(n.attr("viewBox")); len(v) == 4 && v[2] > 0 && v[3] > 0 {
		box, hasBox = rect{v[0], v[1], v[2], v[3]}, true
	}
	size := func(s string, of float64) float64 {
		if s == "" || s == "auto" || strings.HasSuffix(s, "%") && of == 0 {
			return 0
		}
		v, ok := length(s, of, 16)
		if !ok {
			fail(ErrBroken)
		}
		return v
	}
	w, h = size(n.attr("width"), pw), size(n.attr("height"), ph)
	switch {
	case w == 0 && h == 0 && pw > 0:
		w, h = pw, ph
	case w == 0 && h == 0 && hasBox:
		w, h = box.w, box.h
	case w == 0 && hasBox:
		w = h * box.w / box.h
	case h == 0 && hasBox:
		h = w * box.h / box.w
	}
	if w == 0 {
		w = 300 // as browsers do
	}
	if h == 0 {
		h = 150
	}
	if !hasBox {
		box = rect{0, 0, w, h}
	}
	return w, h, box, hasBox
}

// fit maps box to w×h.
func fit(box rect, w, h float64, how string) matrix {
	sx, sy := w/box.w, h/box.h
	if strings.HasPrefix(how, "none") {
		return matrix{sx, 0, 0, sy, -box.x * sx, -box.y * sy}
	}
	s := min(sx, sy)
	if strings.HasSuffix(how, "slice") {
		s = max(sx, sy)
	}
	at := func(low, high string, free float64) float64 {
		switch {
		case strings.Contains(how, low):
			return 0
		case strings.Contains(how, high):
			return free
		}
		return free / 2
	}
	return matrix{s, 0, 0, s, at("xMin", "xMax", w-box.w*s) - box.x*s, at("YMin", "YMax", h-box.h*s) - box.y*s}
}

func (c *canvas) children(n *node, st style, m matrix) {
	if c.depth++; c.depth > maxDepth {
		fail(ErrCostly)
	}
	for _, k := range n.kids {
		c.element(k, st, m)
	}
	c.depth--
}

// element draws n and what is in it.
func (c *canvas) element(n *node, parent style, m matrix) {
	switch n.name {
	case "g", "a", "svg", "use", "switch", "path", "rect", "circle", "ellipse", "line", "polyline", "polygon", "text":
	case "foreignObject", "image", "video", "audio", "iframe", "canvas", "mesh":
		fail(unsupported("<" + n.name + ">"))
	default:
		return // definitions, scripts, notes and animations
	}
	c.spend(100)
	st := c.style(n, parent)
	if !st.display {
		return
	}
	m = m.mul(st.transform)
	shape := n.name != "text" && n.name != "g" && n.name != "a" && n.name != "svg" && n.name != "use" && n.name != "switch"
	defer c.effects(&st, m, shape)()

	switch n.name {
	case "g", "a":
		c.children(n, st, m)
	case "switch": // the first that can be drawn; the rest are stand-ins for it
		for _, k := range n.kids {
			lang := k.attr("systemLanguage")
			if k.name != "foreignObject" && k.name != "" && (lang == "" || strings.HasPrefix(lang, "en")) {
				c.element(k, st, m)
				return
			}
		}
	case "svg":
		x, y := c.size(n.attr("x"), st.view.w, st), c.size(n.attr("y"), st.view.h, st)
		c.nested(n, st, m.mul(matrix{1, 0, 0, 1, x, y}), st.view.w, st.view.h)
	case "use":
		c.use(n, st, m)
	case "text":
		c.text(n, st, m)
	default:
		c.shape(n, st, m)
	}
}

func (c *canvas) nested(n *node, st style, m matrix, w, h float64) {
	w, h, box, hasBox := c.frame(n, w, h)
	if w < 0 || h < 0 {
		fail(ErrBroken)
	}
	if st.overflow != "visible" {
		defer c.restrict([]line{{pts: []point{{0, 0}, {w, 0}, {w, h}, {0, h}}, closed: true}}, m)()
	}
	if hasBox {
		m = m.mul(fit(box, w, h, n.attr("preserveAspectRatio")))
	}
	st.view = box
	st.overflow = ""
	c.children(n, st, m)
}

func (c *canvas) use(n *node, st style, m matrix) {
	href := n.attr("href")
	target := c.ids[strings.TrimPrefix(href, "#")]
	if !strings.HasPrefix(href, "#") || target == nil {
		return // other files are never opened
	}
	if c.uses++; c.uses > 20 { // also ends circles
		fail(ErrCostly)
	}
	defer func() { c.uses-- }()
	m = m.mul(matrix{1, 0, 0, 1, c.size(n.attr("x"), st.view.w, st), c.size(n.attr("y"), st.view.h, st)})
	if target.name != "symbol" && target.name != "svg" {
		c.element(target, st, m)
		return
	}
	w, h := c.size(n.attr("width"), st.view.w, st), c.size(n.attr("height"), st.view.h, st)
	in := c.style(target, st)
	if !in.display {
		return
	}
	if w == 0 && h == 0 && target.name == "symbol" && target.attr("width") == "" {
		w, h = st.view.w, st.view.h
	}
	if w > 0 && h > 0 {
		sized := *target
		sized.attrs = append([]xml.Attr{
			{Name: xml.Name{Local: "width"}, Value: format(w)}, {Name: xml.Name{Local: "height"}, Value: format(h)},
		}, target.attrs...)
		target = &sized
	}
	c.nested(target, in, m, w, h)
}

// size reads a length and fails if it is none.
func (c *canvas) size(s string, of float64, st style) float64 {
	if s == "" || s == "auto" {
		return 0
	}
	v, ok := length(s, of, st.fontSize)
	if !ok {
		fail(ErrBroken)
	}
	return v
}

func (c *canvas) shape(n *node, st style, m matrix) {
	value := func(name string) string { // styles go before attributes
		if v := st.place[name]; v != "" {
			return v
		}
		return n.attr(name)
	}
	get := func(name string, of float64) float64 { return c.size(value(name), of, st) }
	w, h := st.view.w, st.view.h
	diagonal := math.Hypot(w, h) / math.Sqrt2
	p := &pen{c: c, scale: m.scale()}
	if st.stroke.kind != noPaint && st.width > 0 {
		p.wide = min(st.width/2, 1e6)
		if st.fixedWidth && p.scale > 0 {
			p.wide *= c.scale / p.scale
		}
	}
	switch n.name {
	case "path":
		p.path(n.attr("d"))
	case "line":
		p.move(point{get("x1", w), get("y1", h)})
		p.line(point{get("x2", w), get("y2", h)})
		st.fill = paint{}
	case "polyline", "polygon":
		v := numbers(n.attr("points"))
		c.spend(len(v))
		for i := 0; i+1 < len(v); i += 2 {
			if i == 0 {
				p.move(point{v[0], v[1]})
			} else {
				p.line(point{v[i], v[i+1]})
			}
		}
		if n.name == "polygon" {
			p.close()
		}
	case "circle", "ellipse":
		rx, ry := get("rx", w), get("ry", h)
		if n.name == "circle" {
			rx = get("r", diagonal)
			ry = rx
		} else if value("rx") == "" {
			rx = ry
		} else if value("ry") == "" {
			ry = rx
		}
		if rx <= 0 || ry <= 0 {
			return
		}
		x, y := get("cx", w), get("cy", h)
		p.move(point{x + rx, y})
		p.arc(rx, ry, 0, false, true, point{x - rx, y})
		p.arc(rx, ry, 0, false, true, point{x + rx, y})
		p.close()
	case "rect":
		x, y, rw, rh := get("x", w), get("y", h), get("width", w), get("height", h)
		rx, ry := get("rx", w), get("ry", h)
		if value("rx") == "" {
			rx = ry
		} else if value("ry") == "" {
			ry = rx
		}
		if rw <= 0 || rh <= 0 {
			return
		}
		rx, ry = min(max(rx, 0), rw/2), min(max(ry, 0), rh/2)
		p.move(point{x + rx, y})
		p.line(point{x + rw - rx, y})
		p.arc(rx, ry, 0, false, true, point{x + rw, y + ry})
		p.line(point{x + rw, y + rh - ry})
		p.arc(rx, ry, 0, false, true, point{x + rw - rx, y + rh})
		p.line(point{x + rx, y + rh})
		p.arc(rx, ry, 0, false, true, point{x, y + rh - ry})
		p.line(point{x, y + ry})
		p.arc(rx, ry, 0, false, true, point{x + rx, y})
		p.close()
	}
	c.paint(p.lines, st, m)
}

// paint fills and strokes lines.
func (c *canvas) paint(lines []line, st style, m matrix) {
	if !st.visible || len(lines) == 0 {
		return
	}
	box := bounds(lines)
	if st.strokeFirst {
		c.paintStroke(lines, st, m, box)
		st.stroke = paint{}
	}
	if st.fill.kind != noPaint && st.fillOpacity > 0 {
		c.raster.reset(c)
		for _, l := range lines {
			c.raster.add(l.pts, m, false)
		}
		c.raster.draw(st.evenOdd, c.shader(st.fill, st.fillOpacity, box, m))
	}
	c.paintStroke(lines, st, m, box)
}

func (c *canvas) paintStroke(lines []line, st style, m matrix, box rect) {
	if st.stroke.kind != noPaint && st.strokeOpacity > 0 && st.width > 0 {
		c.raster.reset(c)
		if st.fixedWidth && m.scale() > 0 {
			st.width *= c.scale / m.scale()
		}
		if len(st.dash) > 0 {
			lines = c.dashes(lines, st.dash, st.dashOffset)
		}
		for _, l := range lines {
			c.stroke(l, st, m)
		}
		c.raster.draw(false, c.shader(st.stroke, st.strokeOpacity, box, m))
	}
}

// effects starts what applies to an element as a whole. The function it
// returns ends it.
func (c *canvas) effects(st *style, m matrix, shape bool) func() {
	end := func() {}
	if st.clipPath != "" {
		n := c.ids[st.clipPath]
		if n == nil || n.name != "clipPath" {
			fail(ErrBroken)
		}
		if n.attr("clipPathUnits") == "objectBoundingBox" {
			fail(unsupported("relative clip paths"))
		}
		key := clipKey{n: n, m: m, view: st.view}
		if c.clip != nil {
			key.in = &c.clip[0]
		}
		if key == c.lastKey {
			before := c.clip
			c.clip = c.lastClip
			end = func() { c.clip = before }
		} else {
			end = c.under(func() {
				clip := initial(st.view)
				inner := c.style(n, clip)
				inner.clipPath, inner.mask, inner.opacity = "", "", 1
				inner.clipping = true
				c.children(n, inner, m.mul(inner.transform))
			}, func(r, g, b, a uint8) uint8 { return a })
			c.lastKey, c.lastClip = key, c.clip
		}
	}
	if st.mask != "" {
		n := c.ids[st.mask]
		if n == nil || n.name != "mask" {
			fail(ErrBroken)
		}
		if n.attr("maskContentUnits") == "objectBoundingBox" {
			fail(unsupported("relative masks"))
		}
		before := end
		alpha := false
		undo := c.under(func() {
			inner := c.style(n, initial(st.view))
			alpha = inner.alphaMask
			inner.mask, inner.clipPath, inner.opacity = "", "", 1
			c.children(n, inner, m)
		}, func(r, g, b, a uint8) uint8 {
			if alpha {
				return a
			}
			return uint8((2126*int(r) + 7152*int(g) + 722*int(b)) / 10000)
		})
		end = func() { undo(); before() }
	}
	if simple := st.fill.kind == noPaint || st.stroke.kind == noPaint; simple && st.opacity < 1 && shape {
		st.fillOpacity *= st.opacity
		st.strokeOpacity *= st.opacity
		st.opacity = 1
	}
	if st.opacity < 1 {
		before, dst, clip, opacity := end, c.dst, c.clip, st.opacity
		size := len(dst.Pix)
		c.hold(size)
		c.spend(10 * c.w * c.h)
		c.dst = image.NewRGBA(dst.Rect)
		c.clip = nil
		end = func() {
			top := c.dst
			c.dst, c.clip = dst, clip
			for i := 0; i < len(top.Pix); i += 4 {
				if top.Pix[i+3] == 0 {
					continue
				}
				k := opacity
				if clip != nil {
					k *= float64(clip[i/4]) / 255
				}
				over(dst.Pix[i:i+4:i+4], [4]float64{
					float64(top.Pix[i]) * k, float64(top.Pix[i+1]) * k, float64(top.Pix[i+2]) * k, float64(top.Pix[i+3]) * k,
				})
			}
			c.layers -= size
			before()
		}
	}
	return end
}

// under limits drawing to where draw draws something, measured by value.
func (c *canvas) under(draw func(), value func(r, g, b, a uint8) uint8) (undo func()) {
	if c.uses++; c.uses > 20 { // a clip that needs itself
		fail(ErrCostly)
	}
	dst, clip := c.dst, c.clip
	size := len(dst.Pix)
	c.hold(size + size/4)
	c.spend(10 * c.w * c.h)
	c.dst, c.clip = image.NewRGBA(dst.Rect), nil
	draw()
	out := make([]uint8, c.w*c.h)
	for i := range out {
		p := c.dst.Pix[4*i : 4*i+4]
		v := value(p[0], p[1], p[2], p[3])
		if clip != nil {
			v = uint8(int(v) * int(clip[i]) / 255)
		}
		out[i] = v
	}
	c.dst, c.clip = dst, out
	c.layers -= size
	c.uses--
	return func() { c.clip = clip; c.layers -= size / 4 }
}

// restrict limits drawing to a shape.
func (c *canvas) restrict(lines []line, m matrix) (undo func()) {
	return c.under(func() {
		st := initial(rect{})
		c.paint(lines, st, m)
	}, func(r, g, b, a uint8) uint8 { return a })
}

// background puts a plain color behind a drawing that is see-through. Most of
// them are dark and made for white paper, so on a dark terminal nothing would
// be visible.
func (c *canvas) background(own color.NRGBA) {
	if own.A == 255 {
		for i := 0; i < len(c.dst.Pix); i += 4 {
			p := c.dst.Pix[i : i+4]
			rest := 255 - int(p[3])
			for j, v := range [4]uint8{own.R, own.G, own.B, 255} {
				p[j] = uint8(min(int(p[j])+int(v)*rest/255, 255))
			}
		}
		return
	}
	var light, solid float64
	clear := 0
	for i := 0; i < len(c.dst.Pix); i += 4 {
		p := c.dst.Pix[i : i+4]
		light += 0.2126*float64(p[0]) + 0.7152*float64(p[1]) + 0.0722*float64(p[2])
		solid += float64(p[3])
		if p[3] < 250 {
			clear++
		}
	}
	if clear*50 < c.w*c.h { // round corners, for example
		return
	}
	back := uint8(255)
	if light > 0.95*solid {
		back = 0
	}
	for i := 0; i < len(c.dst.Pix); i += 4 {
		p := c.dst.Pix[i : i+4]
		rest := uint8(int(back) * (255 - int(p[3])) / 255)
		p[0], p[1], p[2], p[3] = p[0]+rest, p[1]+rest, p[2]+rest, 255
	}
}
