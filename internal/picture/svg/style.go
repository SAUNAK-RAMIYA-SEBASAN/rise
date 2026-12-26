package svg

import (
	"cmp"
	"image/color"
	"math"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/image/colornames"
)

type paintKind uint8

const (
	noPaint paintKind = iota
	plainPaint
	gradientPaint
)

type paint struct {
	kind  paintKind
	color color.NRGBA
	ref   *node // a gradient
}

type style struct {
	// Passed on to what is inside.
	fill, stroke               paint
	fillOpacity, strokeOpacity float64
	color                      color.NRGBA
	width, miter, dashOffset   float64
	dash                       []float64
	round, square              bool // line ends
	join                       string
	evenOdd, visible           bool
	strokeFirst, fixedWidth    bool
	fontSize, spacing          float64
	bold, mono                 bool
	anchor, baseline           string
	view                       rect
	clipping                   bool // inside a clip path, where colors do not count

	// Only for the element itself.
	display        bool
	opacity        float64
	transform      matrix
	clipPath, mask string
	overflow       string
	alphaMask      bool
	background     color.NRGBA
	place          map[string]string // positions and sizes given as styles
}

func initial(view rect) style {
	black := color.NRGBA{A: 255}
	return style{
		fill: paint{kind: plainPaint, color: black}, fillOpacity: 1, strokeOpacity: 1, color: black,
		width: 1, miter: 4, visible: true, fontSize: 16, view: view, display: true, opacity: 1, transform: identity,
	}
}

type property struct{ name, value string }

type rule struct {
	path   []compound // of the ancestors, then of the element
	weight int
	set    []property
}

// compound is one part of a selector, such as rect.big.
type compound struct {
	tag, id string
	classes []string
}

func properties(s string) (out []property) {
	for part := range strings.SplitSeq(s, ";") {
		if name, value, ok := strings.Cut(part, ":"); ok {
			name, value = strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(value)
			if name == "font" {
				out = append(out, font(value)...)
				continue
			}
			out = append(out, property{name, value})
		}
	}
	return out
}

// font takes the short form apart, as in bold 12px/1.5 "Some Font", serif.
func font(v string) []property {
	words := strings.Fields(v)
	weight := "normal"
	for i, w := range words {
		size, _, _ := strings.Cut(w, "/")
		if _, ok := length(size, 1, 1); ok && numberEnd(size) < len(size) {
			return []property{{"font-weight", weight}, {"font-size", size}, {"font-family", strings.Join(words[i+1:], " ")}}
		}
		if n, _ := strconv.Atoi(w); w == "bold" || w == "bolder" || n > 0 {
			weight = w
		}
	}
	return nil
}

func (c *canvas) css(s string) {
	for {
		i := strings.Index(s, "/*")
		if i < 0 {
			break
		}
		n := strings.Index(s[i:], "*/")
		c.spend(len(s))
		if n < 0 {
			s = s[:i]
			break
		}
		s = s[:i] + " " + s[i+n+2:]
	}
	for {
		s = strings.TrimSpace(s)
		if strings.HasPrefix(s, "@") { // fonts, animations, other media: leave them out
			end := strings.IndexAny(s, ";{")
			if end < 0 {
				return
			}
			if s[end] == '{' {
				depth := 0
				for end < len(s) {
					if s[end] == '{' {
						depth++
					} else if s[end] == '}' {
						if depth--; depth == 0 {
							break
						}
					}
					end++
				}
			}
			s = s[min(end+1, len(s)):]
			continue
		}
		selectors, rest, ok := strings.Cut(s, "{")
		if !ok {
			return
		}
		body, after, _ := strings.Cut(rest, "}")
		s = after
		set := properties(body)
		for _, p := range set {
			c.vars = c.vars || strings.HasPrefix(p.name, "--")
		}
		for sel := range strings.SplitSeq(selectors, ",") {
			sel = strings.TrimSpace(sel)
			if sel == "" || strings.Contains(sel, ":") { // :hover and the like
				continue
			}
			if strings.ContainsAny(sel, ">+~[") {
				fail(unsupported("complex styles"))
			}
			r := rule{set: set}
			for part := range strings.FieldsSeq(sel) {
				var one compound
				kind, from := byte('t'), 0
				for i := 0; i <= len(part); i++ {
					if i < len(part) && part[i] != '.' && part[i] != '#' {
						continue
					}
					switch word := part[from:i]; {
					case word == "" || word == "*":
					case kind == 't':
						one.tag = word
						r.weight++
					case kind == '.':
						one.classes = append(one.classes, word)
						r.weight += 100
					default:
						one.id = word
						r.weight += 10000
					}
					if i < len(part) {
						kind = part[i]
					}
					from = i + 1
				}
				r.path = append(r.path, one)
			}
			if len(c.rules) >= 5000 {
				fail(ErrCostly)
			}
			c.rules = append(c.rules, r)
		}
	}
}

func (c *canvas) sortRules() {
	slices.SortStableFunc(c.rules, func(a, b rule) int { return cmp.Compare(a.weight, b.weight) })
}

func (c *canvas) fits(s compound, n *node) bool {
	c.spend(5)
	if s.tag != "" && s.tag != n.name || s.id != "" && s.id != n.id {
		return false
	}
	for _, want := range s.classes {
		c.spend(1 + len(n.classes))
		if !slices.Contains(n.classes, want) {
			return false
		}
	}
	return true
}

func (c *canvas) matches(r rule, n *node) bool {
	last := len(r.path) - 1
	if !c.fits(r.path[last], n) {
		return false
	}
	for i := last - 1; i >= 0; i-- {
		for n = n.up; n != nil && !c.fits(r.path[i], n); n = n.up {
		}
		if n == nil {
			return false
		}
	}
	return true
}

// style works out how n looks inside something that looks like parent.
func (c *canvas) style(n *node, parent style) style {
	st := parent
	st.display, st.opacity, st.transform = true, 1, identity
	st.clipPath, st.mask, st.overflow = "", "", ""
	st.alphaMask, st.background, st.place = false, color.NRGBA{}, nil

	c.read(n.size)
	var set []property
	for _, a := range n.attrs {
		if a.Name.Space == "" && a.Name.Local != "style" {
			set = append(set, property{a.Name.Local, a.Value})
		}
	}
	attrs := len(set)
	set = append(set, c.styled(n)...)
	c.spend(20 * len(set))
	animated := false
	for _, p := range set[attrs:] {
		switch p.name {
		case "x", "y", "width", "height", "r", "rx", "ry", "cx", "cy":
			if st.place == nil {
				st.place = map[string]string{}
			}
			st.place[p.name] = strings.TrimSpace(strings.TrimSuffix(p.value, "!important"))
		case "animation", "animation-name":
			animated = p.value != "none"
		}
	}
	for i, p := range set {
		if v, ok := strings.CutSuffix(p.value, "!important"); ok {
			set[i].value = strings.TrimSpace(v)
			set = append(set, set[i])
		}
	}
	// Other values depend on these two.
	for _, p := range set {
		switch p.name {
		case "font-size":
			if v, ok := length(p.value, parent.fontSize, parent.fontSize); ok && v >= 0 {
				st.fontSize = v
			}
		case "color":
			if v, ok := parseColor(p.value, st.color); ok {
				st.color = v
			}
		}
	}
	origin, box := "", ""
	for _, p := range set {
		if p.name == "transform-origin" {
			origin = p.value
		} else if p.name == "transform-box" {
			box = p.value
		} else if n.up == nil && (p.name == "background" || p.name == "background-color") {
			st.background = color.NRGBA{}
			if strings.HasPrefix(p.value, "var(") {
				continue
			}
			if col, ok := parseColor(p.value, st.color); ok {
				st.background = col
			}
		}
		c.apply(&st, p.name, p.value)
	}
	if origin != "" && st.transform != identity {
		if box != "" && box != "view-box" && box != "border-box" {
			fail(unsupported("a transformation"))
		}
		x, y := turnAround(origin, st)
		st.transform = matrix{1, 0, 0, 1, x, y}.mul(st.transform).mul(matrix{1, 0, 0, 1, -x, -y})
	}
	if st.opacity == 0 { // what fades in is shown the way it ends up
		for _, k := range n.kids {
			animated = animated || k.name == "animate" && k.attr("attributeName") == "opacity"
		}
		if animated {
			st.opacity = 1
		}
	}
	if st.clipping {
		st.fill, st.stroke = paint{kind: plainPaint, color: color.NRGBA{A: 255}}, paint{}
		st.fillOpacity, st.opacity = 1, 1
	}
	return st
}

// styled returns the properties that style sheets and the style attribute give n.
func (c *canvas) styled(n *node) (set []property) {
	for _, r := range c.rules {
		if c.matches(r, n) {
			c.spend(20 * len(r.set))
			if set = append(set, r.set...); len(set) > 5000 {
				fail(ErrCostly)
			}
		}
	}
	return append(set, properties(n.attr("style"))...)
}

// turnAround reads the point that a transformation leaves in place.
func turnAround(v string, st style) (x, y float64) {
	words := strings.Fields(v)
	at := [2]float64{st.view.w / 2, st.view.h / 2}
	for i, w := range words[:min(len(words), 2)] {
		of := []float64{st.view.w, st.view.h}[i]
		switch w {
		case "left", "top":
			at[i] = 0
		case "center":
			at[i] = of / 2
		case "right", "bottom":
			at[i] = of
		default:
			n, ok := length(w, of, st.fontSize)
			if !ok {
				fail(ErrBroken)
			}
			at[i] = n
		}
		if i == 0 && (w == "top" || w == "bottom") {
			fail(unsupported("a transformation"))
		}
	}
	return at[0], at[1]
}

func (c *canvas) apply(st *style, name, v string) {
	if v == "inherit" || v == "" {
		return
	}
	number := func(to *float64, of float64) {
		if n, ok := length(v, of, st.fontSize); ok {
			*to = n
		}
	}
	switch name {
	case "fill":
		st.fill = c.parsePaint(v, st.color, st.fill)
	case "stroke":
		st.stroke = c.parsePaint(v, st.color, st.stroke)
	case "fill-opacity":
		number(&st.fillOpacity, 1)
		st.fillOpacity = min(max(st.fillOpacity, 0), 1)
	case "stroke-opacity":
		number(&st.strokeOpacity, 1)
		st.strokeOpacity = min(max(st.strokeOpacity, 0), 1)
	case "opacity":
		number(&st.opacity, 1)
		st.opacity = min(max(st.opacity, 0), 1)
	case "stroke-width":
		number(&st.width, math.Hypot(st.view.w, st.view.h)/math.Sqrt2)
	case "stroke-miterlimit":
		number(&st.miter, 1)
	case "stroke-dashoffset":
		number(&st.dashOffset, 1)
	case "stroke-dasharray":
		st.dash = nil
		if v == "none" {
			return
		}
		for part := range strings.FieldsFuncSeq(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' || r == '\t' }) {
			n, ok := length(part, 1, st.fontSize)
			if !ok || n < 0 || len(st.dash) >= 100 {
				st.dash = nil
				return
			}
			st.dash = append(st.dash, n)
		}
	case "stroke-linecap":
		st.round, st.square = v == "round", v == "square"
	case "stroke-linejoin":
		st.join = v
	case "fill-rule":
		st.evenOdd = v == "evenodd" && !st.clipping
	case "clip-rule":
		if st.clipping {
			st.evenOdd = v == "evenodd"
		}
	case "paint-order":
		st.strokeFirst = strings.HasPrefix(v, "stroke") || strings.HasPrefix(v, "markers stroke")
	case "vector-effect":
		st.fixedWidth = v == "non-scaling-stroke"
	case "visibility":
		st.visible = v == "visible"
	case "display":
		st.display = v != "none"
	case "overflow":
		st.overflow = v
	case "transform":
		if v != "none" {
			st.transform = c.transform(v)
		}
	case "clip-path":
		st.clipPath = reference(v)
	case "mask-type":
		st.alphaMask = v == "alpha"
	case "mask":
		st.mask = reference(v)
	case "marker", "marker-start", "marker-mid", "marker-end":
		if v != "none" {
			fail(unsupported("arrow heads"))
		}
	case "mix-blend-mode":
		if v != "normal" {
			fail(unsupported("blended colors"))
		}
	case "font-weight":
		n, _ := strconv.Atoi(v)
		st.bold = v == "bold" || v == "bolder" || n >= 600
	case "font-family":
		low := strings.ToLower(v)
		st.mono = strings.Contains(low, "mono") || strings.Contains(low, "courier") || strings.Contains(low, "consolas")
	case "text-anchor":
		st.anchor = v
	case "dominant-baseline", "alignment-baseline":
		st.baseline = v
	case "letter-spacing":
		st.spacing = 0
		if v != "normal" {
			number(&st.spacing, st.fontSize)
		}
	}
}

// reference returns the id in url(#id), or "".
func reference(v string) string {
	v, ok := strings.CutPrefix(v, "url(")
	if !ok {
		return ""
	}
	v, _, _ = strings.Cut(v, ")")
	v = strings.Trim(v, `"' `)
	if !strings.HasPrefix(v, "#") {
		return ""
	}
	return v[1:]
}

// maxColor is longer than any color. They can be nested, and each level reads
// the rest again.
const maxColor = 500

func (c *canvas) parsePaint(v string, current color.NRGBA, old paint) paint {
	if len(v) > maxColor {
		fail(ErrCostly)
	}
	if strings.HasPrefix(v, "url(") {
		n := c.ids[reference(v)]
		_, other, _ := strings.Cut(v, ")")
		switch {
		case n == nil && strings.TrimSpace(other) != "":
			return c.parsePaint(strings.TrimSpace(other), current, old)
		case n == nil:
			return paint{}
		case n.name == "linearGradient" || n.name == "radialGradient":
			return paint{kind: gradientPaint, ref: n}
		}
		fail(unsupported("patterns"))
	}
	if c.vars && strings.Contains(v, "var(") {
		fail(unsupported("color variables"))
	}
	if low := strings.ToLower(v); low == "none" || low == "transparent" {
		return paint{}
	}
	if col, ok := parseColor(v, current); ok {
		return paint{kind: plainPaint, color: col}
	}
	return old
}

func parseColor(v string, current color.NRGBA) (color.NRGBA, bool) {
	if len(v) > maxColor {
		return color.NRGBA{}, false
	}
	v = strings.ToLower(strings.TrimSpace(v))
	if in, ok := strings.CutPrefix(v, "light-dark("); ok { // a drawing for both; take the light one
		depth := 0
		for i, r := range in {
			if r == '(' {
				depth++
			} else if r == ')' {
				depth--
			} else if r == ',' && depth == 0 {
				return parseColor(in[:i], current)
			}
		}
		return color.NRGBA{}, false
	}
	if in, ok := strings.CutPrefix(v, "var("); ok {
		_, other, ok := strings.Cut(strings.TrimSuffix(in, ")"), ",")
		if !ok {
			fail(unsupported("color variables"))
		}
		return parseColor(other, current)
	}
	if v == "currentcolor" {
		return current, true
	}
	if c, ok := colornames.Map[v]; ok {
		return color.NRGBA(c), true
	}
	if hex, ok := strings.CutPrefix(v, "#"); ok {
		if len(hex) == 3 || len(hex) == 4 {
			long := ""
			for _, r := range hex {
				long += string(r) + string(r)
			}
			hex = long
		}
		if len(hex) == 6 {
			hex += "ff"
		}
		n, err := strconv.ParseUint(hex, 16, 32)
		if err != nil || len(hex) != 8 {
			return color.NRGBA{}, false
		}
		return color.NRGBA{uint8(n >> 24), uint8(n >> 16), uint8(n >> 8), uint8(n)}, true
	}
	name, in, ok := strings.Cut(strings.TrimSuffix(v, ")"), "(")
	if !ok {
		return color.NRGBA{}, false
	}
	parts := strings.FieldsFunc(in, func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
	if len(parts) != 3 && len(parts) != 4 {
		return color.NRGBA{}, false
	}
	var val [4]float64
	val[3] = 1
	for i, p := range parts {
		of := 255.0
		if i == 3 || name[0] == 'h' {
			of = 1
		}
		if i == 0 && name[0] == 'h' {
			p = strings.TrimSuffix(p, "deg")
		}
		n, ok := length(p, of, 1)
		if !ok {
			return color.NRGBA{}, false
		}
		val[i] = n
	}
	to := func(x, most float64) uint8 { return uint8(min(max(x/most, 0), 1)*255 + 0.5) }
	switch name {
	case "rgb", "rgba":
		return color.NRGBA{to(val[0], 255), to(val[1], 255), to(val[2], 255), to(val[3], 1)}, true
	case "hsl", "hsla":
		h, s, l := math.Mod(val[0], 360)/30, min(max(val[1], 0), 1), min(max(val[2], 0), 1)
		if h < 0 {
			h += 12
		}
		f := func(n float64) uint8 {
			k := math.Mod(n+h, 12)
			return to(l-s*min(l, 1-l)*max(-1, min(k-3, 9-k, 1)), 1)
		}
		return color.NRGBA{f(0), f(8), f(4), to(val[3], 1)}, true
	}
	return color.NRGBA{}, false
}

// length reads a number with an optional unit. of is what 100% stands for.
func length(s string, of, em float64) (float64, bool) {
	s = strings.TrimSpace(s)
	n := numberEnd(s)
	v, err := strconv.ParseFloat(s[:n], 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return 0, false
	}
	switch strings.ToLower(s[n:]) {
	case "", "px":
	case "%":
		v *= of / 100
	case "em":
		v *= em
	case "rem":
		v *= 16
	case "ex", "ch":
		v *= em / 2
	case "pt":
		v *= 96.0 / 72
	case "pc":
		v *= 16
	case "in":
		v *= 96
	case "cm":
		v *= 96 / 2.54
	case "mm":
		v *= 96 / 25.4
	default:
		return 0, false
	}
	return v, true
}

// numberEnd returns where the number at the start of s ends.
func numberEnd(s string) int {
	digits := func(i int) int {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i
	}
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	from := i
	i = digits(i)
	if i < len(s) && s[i] == '.' {
		i = digits(i + 1)
	}
	if i == from {
		return 0
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if k := digits(j); k > j {
			return k
		}
	}
	return i
}

// numbers reads a list, up to the first thing that is no number.
func numbers(s string) (out []float64) {
	for {
		s = strings.TrimLeft(s, ", \t\r\n")
		n := numberEnd(s)
		if n == 0 {
			return out
		}
		v, err := strconv.ParseFloat(s[:n], 64)
		if err != nil {
			return out
		}
		out = append(out, v)
		s = s[n:]
	}
}

func format(v float64) string { return strconv.FormatFloat(v, 'g', -1, 64) }
