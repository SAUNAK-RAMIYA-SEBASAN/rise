package mermaid

import (
	"cmp"
	"math"
	"slices"
)

// A flowchart is laid out in layers. Everything here uses two directions of its
// own: lines run along v, from one layer to the next, and boxes stand side by
// side along u. Only view turns that into columns and rows, so all four
// directions of a chart are the same work.
//
// To keep lines from being misread, each box has one place (port) for every
// line that arrives, and lines that leave share a port only if they look the
// same. Lines turn only between two layers, each group in a track of its own.

type partKind uint8

const (
	isBox   partKind = iota
	isPass           // where a longer line passes a layer
	isLabel          // the text of a line
	isTurn           // where a line goes back to its own box
)

// part is anything that has a place in a layer.
type part struct {
	kind  partKind
	node  int // for a box
	text  []string
	sty   stroke
	layer int
	pos   int // in its layer

	size  int // along u
	depth int // along v
	u     int
	lid   int // cells at the start of u where no line may end
	want  float64

	in  []int   // segs from the layer before, in the order of their ports
	out [][]int // segs to the next layer, by port
}

// seg is the piece of a line between two layers that follow each other.
type seg struct {
	a, b     int  // parts, a in the layer before
	atA, atB head // heads at either end
	sty      stroke
	alone    bool // shares no port
	portA    int  // places on u
	portB    int
	slot     int // which of the ports of a
}

type layout struct {
	flow    *flow
	across  bool // v runs along the columns
	limit   int  // cells of a line of text
	spread  int  // more room between some parts, if lines got tangled without
	parts   []part
	segs    []seg
	layers  [][]int
	heads   []bool // whether there are heads before a layer
	tails   []bool // the same right after it
	v       []int  // where each layer starts
	depth   []int
	tracks  [][]net // between a layer and the next
	w, h    int     // along u and v
	passing int
	work    *int // what is left to be used
}

func drawFlow(lines []string, first, width int, work *int) (*canvas, *Error) {
	f, err := parseFlow(lines, first)
	if err != nil {
		return nil, err
	}
	dirs := []string{f.dir}
	if f.dir == "LR" || f.dir == "RL" {
		dirs = append(dirs, "TB")
	}
	for _, d := range dirs {
		for _, limit := range []int{32, 20, 12} {
			var c *canvas
			if c, err = f.draw(d, limit, width, work); err == nil {
				return c, nil
			}
			if err != errWide && err != errTangled {
				return nil, err
			}
		}
	}
	return nil, err
}

func (f *flow) draw(dir string, limit, width int, work *int) (*canvas, *Error) {
	for spread := range 4 {
		c, err := f.try(dir, limit, width, spread, work)
		if err != errTangled {
			return c, err
		}
	}
	return nil, errTangled
}

func (f *flow) try(dir string, limit, width, spread int, work *int) (*canvas, *Error) {
	l := &layout{flow: f, across: dir == "LR" || dir == "RL", limit: limit, spread: spread, work: work}
	if err := l.build(); err != nil {
		return nil, err
	}
	// The work is paid for before it is done: first what grows with the number
	// of lines, then in route the sorting of those that run side by side.
	if l.narrowest() > width {
		return nil, errWide
	}
	if !spend(work, 40*(len(l.parts)+len(l.segs))) {
		return nil, errWork
	}
	l.order()
	l.place()
	if err := l.route(); err != nil {
		return nil, err
	}
	w := l.w
	if l.across {
		w = l.h
	}
	if w > width {
		return nil, errWide
	}
	c, err := l.draw(dir)
	if err != nil {
		return nil, err
	}
	if _, ok := c.rows(); !ok {
		return nil, errTangled
	}
	return c, nil
}

// build finds the layer of every box and cuts the lines into pieces.
func (l *layout) build() *Error {
	f := l.flow
	n := len(f.nodes)
	out := make([][]int, n)
	for i, e := range f.edges {
		if e.from != e.to {
			out[e.from] = append(out[e.from], i)
		}
	}
	// Turn around the lines that lead back, or there would be no first layer.
	back := make([]bool, len(f.edges))
	state := make([]uint8, n)
	var order []int // ends before starts
	var visit func(int)
	visit = func(a int) {
		state[a] = 1
		for _, e := range out[a] {
			switch b := f.edges[e].to; state[b] {
			case 0:
				visit(b)
			case 1:
				back[e] = true
			}
		}
		state[a] = 2
		order = append(order, a)
	}
	hasIn := make([]bool, n)
	for _, e := range f.edges {
		hasIn[e.to] = hasIn[e.to] || e.from != e.to
	}
	for a := range n {
		if !hasIn[a] && state[a] == 0 {
			visit(a)
		}
	}
	for a := range n {
		if state[a] == 0 {
			visit(a)
		}
	}
	slices.Reverse(order)
	ends := func(i int) (a, b int) {
		e := f.edges[i]
		if back[i] {
			return e.to, e.from
		}
		return e.from, e.to
	}
	next := make([][]int, n)
	first := make([]bool, n)
	for i := range first {
		first[i] = true
	}
	for i, e := range f.edges {
		if e.from != e.to {
			a, b := ends(i)
			next[a] = append(next[a], i)
			first[b] = false
		}
	}
	rank := make([]int, n)
	for _, a := range order {
		for _, e := range next[a] {
			_, b := ends(e)
			rank[b] = max(rank[b], rank[a]+f.edges[e].length)
		}
	}
	for _, a := range slices.Backward(order) { // close to what follows
		if first[a] && len(next[a]) > 0 {
			near := math.MaxInt
			for _, e := range next[a] {
				_, b := ends(e)
				near = min(near, rank[b]-f.edges[e].length)
			}
			rank[a] = near
		}
	}
	// Drop ranks without a box, and make room for the text of lines.
	used := map[int]bool{}
	for _, r := range rank {
		used[r] = true
	}
	ranks := 0
	for r := range used {
		ranks = max(ranks, r+1)
	}
	extra := make([]bool, ranks) // a layer for text after this rank
	textAt := make([]int, len(f.edges))
	for i, e := range f.edges {
		a, b := ends(i)
		switch {
		case e.from == e.to:
			textAt[i] = rank[a]
		case back[i]:
			textAt[i] = rank[b] - 1
		default:
			textAt[i] = rank[a]
		}
		if len(e.text) > 0 || e.from == e.to {
			extra[textAt[i]] = true
		}
	}
	layerOf := make([]int, ranks)
	textLayer := make([]int, ranks)
	count := 0
	for r := range ranks {
		layerOf[r] = count
		count++
		if extra[r] {
			textLayer[r] = count
			count++
		}
	}
	l.layers = make([][]int, count)

	for i, nd := range f.nodes {
		t := wrap(nd.text, l.limit)
		p := part{kind: isBox, node: i, text: t, layer: layerOf[rank[i]]}
		p.size, p.depth = widest(t)+4, len(t)+2
		if nd.shape == cylinder {
			p.depth++
		}
		if l.across {
			p.size, p.depth = p.depth, p.size
			if nd.shape == cylinder {
				p.lid = 1
			}
		}
		l.parts = append(l.parts, p)
	}
	for i, e := range f.edges {
		a, b := ends(i)
		t := wrap(e.text, l.limit)
		if a == b {
			p := part{kind: isTurn, text: t, sty: e.sty, layer: textLayer[rank[a]], size: 3, depth: 1}
			if len(t) > 0 {
				if l.across {
					p.size, p.depth = max(3, len(t)), 2+widest(t)
				} else {
					p.size, p.depth = max(3, widest(t)), 1+len(t)
				}
			}
			l.parts = append(l.parts, p)
			to := len(l.parts) - 1
			l.segs = append(l.segs,
				seg{a: a, b: to, atA: e.tail, sty: e.sty, alone: true},
				seg{a: a, b: to, atA: e.head, sty: e.sty, alone: true})
			continue
		}
		tail, head := e.tail, e.head
		if back[i] {
			tail, head = head, tail
		}
		at, last := a, layerOf[rank[b]]
		for y := layerOf[rank[a]] + 1; y <= last; y++ {
			s := seg{a: at, b: b, sty: e.sty}
			if at == a {
				s.atA, s.alone = tail, tail != noHead
			}
			if y < last {
				if l.passing++; l.passing > maxPasses {
					return errLarge
				}
				p := part{kind: isPass, sty: e.sty, layer: y, size: 1, depth: 1}
				if len(t) > 0 && extra[textAt[i]] && y == textLayer[textAt[i]] {
					p.kind, p.text = isLabel, t
					p.size, p.depth = widest(t), len(t)
					if l.across {
						p.size, p.depth = len(t), widest(t)+2
					}
				}
				l.parts = append(l.parts, p)
				at = len(l.parts) - 1
				s.b = at
			} else {
				s.atB = head
			}
			l.segs = append(l.segs, s)
		}
	}
	// Ports.
	for i := range l.segs {
		s := &l.segs[i]
		b := &l.parts[s.b]
		b.in = append(b.in, i)
		a := &l.parts[s.a]
		k := -1
		if !s.alone {
			k = slices.IndexFunc(a.out, func(g []int) bool {
				o := l.segs[g[0]]
				return !o.alone && o.sty == s.sty
			})
		}
		if k < 0 {
			a.out = append(a.out, nil)
			k = len(a.out) - 1
		}
		a.out[k] = append(a.out[k], i)
	}
	for i := range l.parts {
		p := &l.parts[i]
		k := max(len(p.in), len(p.out))
		for p.kind == isBox && (p.mid()-(k-1) < 1+p.lid || p.mid()+(k-1) > p.size-2) {
			p.size++
		}
	}
	return nil
}

// mid is the middle of a part, from its start.
func (p *part) mid() int { return p.lid + (p.size-p.lid)/2 }

// port is where the i-th of n ports is, from the start of a part.
func (p *part) port(i, n int) int { return p.mid() + 2*i - (n - 1) }

// order sorts the parts of each layer so that few lines cross.
func (l *layout) order() {
	seen := make([]bool, len(l.parts))
	var visit func(int)
	visit = func(i int) {
		if seen[i] {
			return
		}
		seen[i] = true
		p := &l.parts[i]
		l.layers[p.layer] = append(l.layers[p.layer], i)
		for _, g := range p.out {
			for _, s := range g {
				visit(l.segs[s].b)
			}
		}
	}
	for i := range l.parts {
		if len(l.parts[i].in) == 0 {
			visit(i)
		}
	}
	l.number()
	best, least := l.copyLayers(), l.crossings()
	for round := 0; round < 12 && least > 0; round++ {
		for i := range l.layers {
			if round%2 == 1 {
				i = len(l.layers) - 1 - i
			}
			l.sortLayer(i, round%2 == 0)
		}
		if n := l.crossings(); n < least {
			best, least = l.copyLayers(), n
		}
	}
	l.layers = best
	l.number()
}

func (l *layout) copyLayers() [][]int {
	out := make([][]int, len(l.layers))
	for i, y := range l.layers {
		out[i] = slices.Clone(y)
	}
	return out
}

func (l *layout) number() {
	for _, y := range l.layers {
		for i, p := range y {
			l.parts[p].pos = i
		}
	}
}

func (l *layout) sortLayer(i int, forward bool) {
	for _, n := range l.layers[i] {
		p := &l.parts[n]
		sum, count := 0.0, 0.0
		if forward {
			for _, s := range p.in {
				sum, count = sum+float64(l.parts[l.segs[s].a].pos), count+1
			}
		} else {
			for _, g := range p.out {
				for _, s := range g {
					sum, count = sum+float64(l.parts[l.segs[s].b].pos), count+1
				}
			}
		}
		if p.want = float64(p.pos); count > 0 {
			p.want = sum / count
		}
	}
	slices.SortStableFunc(l.layers[i], func(a, b int) int { return cmp.Compare(l.parts[a].want, l.parts[b].want) })
	for k, n := range l.layers[i] {
		l.parts[n].pos = k
	}
}

// crossings counts the lines that cross, with a Fenwick tree for each layer.
func (l *layout) crossings() int {
	total := 0
	var ends [][2]int
	for i := 0; i+1 < len(l.layers); i++ {
		ends = ends[:0]
		for _, n := range l.layers[i] {
			for _, g := range l.parts[n].out {
				for _, s := range g {
					ends = append(ends, [2]int{l.parts[n].pos, l.parts[l.segs[s].b].pos})
				}
			}
		}
		slices.SortFunc(ends, func(a, b [2]int) int { return cmp.Or(a[0]-b[0], a[1]-b[1]) })
		tree := make([]int, len(l.layers[i+1])+1)
		for k, e := range ends {
			after := k
			for j := e[1] + 1; j > 0; j -= j & -j {
				after -= tree[j]
			}
			total += after
			for j := e[1] + 1; j < len(tree); j += j & -j {
				tree[j]++
			}
		}
	}
	return total
}

// gap is the room between two neighbors.
func (l *layout) gap(a, b *part) int {
	more := 0
	if (a.pos+a.layer)%2 == 0 {
		more = l.spread
	}
	return more + l.near(a, b)
}

// narrowest is how many columns a layout needs at least.
func (l *layout) narrowest() int {
	most, sum := 0, 0
	for _, y := range l.layers {
		size, depth := 0, 0
		for _, n := range y {
			size += l.parts[n].size + 1
			depth = max(depth, l.parts[n].depth)
		}
		most = max(most, size-1)
		sum += depth + 3
	}
	if l.across {
		return sum - 3
	}
	return most
}

func (l *layout) near(a, b *part) int {
	switch {
	case a.kind == isPass && b.kind == isPass, l.across:
		return 1
	case a.kind == isBox && b.kind == isBox:
		return 3
	}
	return 2
}

// place finds u for every part, so that lines are as straight as possible.
func (l *layout) place() {
	for _, y := range l.layers {
		u := 0
		for i, n := range y {
			if i > 0 {
				u += l.gap(&l.parts[y[i-1]], &l.parts[n])
			}
			l.parts[n].u = u
			u += l.parts[n].size
		}
	}
	l.ports()
	for round := range 16 {
		forward := round%2 == 0
		for i := range l.layers {
			if !forward {
				i = len(l.layers) - 1 - i
			}
			l.settle(i, forward, false)
			// Only these depend on where the parts of this layer are.
			if i > 0 {
				l.portsOut(i - 1)
			}
			l.portsOut(i)
			l.portsIn(i)
		}
	}
	for i := range l.layers {
		l.settle(i, true, true)
	}
	least, most := math.MaxInt, 0
	for _, p := range l.parts {
		least = min(least, p.u)
	}
	for i := range l.parts {
		l.parts[i].u -= least
		most = max(most, l.parts[i].u+l.parts[i].size)
	}
	l.w = most
	l.ports()
}

// settle moves the parts of a layer toward what they are connected to. Blocks
// of parts that would overlap move together, to where all of them are off the
// least.
//
// With ends, only parts that nothing follows move. Otherwise the last round,
// which puts parts above what follows them, would leave these to one side.
func (l *layout) settle(i int, forward, ends bool) {
	type block struct {
		sum, weight float64
		n           int
	}
	var blocks []block
	layer := l.layers[i]
	offs := make([]int, len(layer))
	var near []int
	for k, n := range layer {
		p := &l.parts[n]
		if k > 0 {
			q := &l.parts[layer[k-1]]
			offs[k] = offs[k-1] + q.size + l.gap(q, p)
		}
		near = near[:0]
		if ends && len(p.out) > 0 {
			// stays
		} else if forward {
			for _, s := range p.in {
				s := l.segs[s]
				near = append(near, s.portA-(s.portB-p.u))
			}
		} else {
			for _, g := range p.out {
				for _, s := range g {
					s := l.segs[s]
					near = append(near, s.portB-(s.portA-p.u))
				}
			}
		}
		want, weight := float64(p.u), 0.01
		if ends && len(p.out) > 0 {
			weight = 1e6
		}
		if n := len(near); n > 0 {
			// The one in the middle, so that its line is straight.
			slices.Sort(near)
			want, weight = float64(near[(n-1)/2]+near[n/2])/2, 1
			if p.kind == isPass {
				weight = 4
			}
		}
		b := block{(want - float64(offs[k])) * weight, weight, 1}
		for len(blocks) > 0 && blocks[len(blocks)-1].sum/blocks[len(blocks)-1].weight > b.sum/b.weight {
			o := blocks[len(blocks)-1]
			b = block{b.sum + o.sum, b.weight + o.weight, b.n + o.n}
			blocks = blocks[:len(blocks)-1]
		}
		blocks = append(blocks, b)
	}
	k := 0
	for _, b := range blocks {
		at := int(math.Floor(b.sum/b.weight + 0.5))
		for range b.n {
			l.parts[layer[k]].u = at + offs[k]
			k++
		}
	}
}

// ports gives every line its place at both of its ends. Lines arrive in the
// order of where they come from, so that they do not cross on the last step.
func (l *layout) ports() {
	for i := range l.layers {
		l.portsOut(i)
	}
	for i := range l.layers {
		l.portsIn(i)
	}
}

func (l *layout) portsOut(layer int) {
	mid := func(i int) int { return 2*l.parts[i].u + l.parts[i].size }
	for _, i := range l.layers[layer] {
		p := &l.parts[i]
		mean := func(g []int) float64 {
			sum := 0
			for _, s := range g {
				sum += mid(l.segs[s].b)
			}
			return float64(sum) / float64(len(g))
		}
		if len(p.out) > 1 {
			slices.SortStableFunc(p.out, func(a, b []int) int { return cmp.Compare(mean(a), mean(b)) })
		}
		for k, g := range p.out {
			for _, s := range g {
				l.segs[s].slot = k
				l.segs[s].portA = p.u + p.port(k, len(p.out))
			}
		}
	}
}

func (l *layout) portsIn(layer int) {
	for _, i := range l.layers[layer] {
		p := &l.parts[i]
		slices.SortStableFunc(p.in, func(a, b int) int {
			a1, b1 := &l.segs[a], &l.segs[b]
			return cmp.Or(l.parts[a1.a].pos-l.parts[b1.a].pos, a1.slot-b1.slot)
		})
		for k, s := range p.in {
			l.segs[s].portB = p.u + p.port(k, len(p.in))
		}
	}
}

// net is a group of lines that leave one port.
type net struct {
	from   int   // on u
	to     []int // the same
	segs   []int
	lo, hi int
	track  int // -1 if it is straight
}

func (n *net) ends(u int) bool { return slices.Contains(n.to, u) }

// cost counts the crossings between two nets when a is in an earlier track.
func (n *net) cost(below *net) int {
	c := 0
	for _, u := range n.to { // these go on past the other track
		if u > below.lo && u < below.hi {
			c++
		}
	}
	if below.from > n.lo && below.from < n.hi {
		c++
	}
	return c
}

// route gives each net a track, and every layer its place on v.
func (l *layout) route() *Error {
	n := len(l.layers)
	l.tracks = make([][]net, n)
	l.v, l.depth = make([]int, n), make([]int, n)
	for i, layer := range l.layers {
		for _, p := range layer {
			l.depth[i] = max(l.depth[i], l.parts[p].depth)
		}
	}
	v := 0
	for i, layer := range l.layers {
		l.v[i] = v
		v += l.depth[i]
		if i == n-1 {
			break
		}
		var nets []net
		tail, head := 0, 0
		for _, p := range layer {
			for _, g := range l.parts[p].out {
				w := net{from: l.segs[g[0]].portA, segs: g, track: -1}
				w.lo, w.hi = w.from, w.from
				for _, s := range g {
					s := l.segs[s]
					w.to = append(w.to, s.portB)
					w.lo, w.hi = min(w.lo, s.portB), max(w.hi, s.portB)
					if s.atA != noHead {
						tail = 1
					}
					if s.atB != noHead {
						head = 1
					}
				}
				nets = append(nets, w)
			}
		}
		if !spend(l.work, len(nets)*len(nets)) {
			return errWork
		}
		count, ok := assign(nets)
		if !ok {
			return errTangled
		}
		styled := 0
		for _, w := range nets {
			s := l.segs[w.segs[0]]
			if s.sty != solid && slices.ContainsFunc(w.segs, func(i int) bool { return l.parts[l.segs[i].b].kind == isBox }) {
				styled = 1 // a piece of straight line, or nobody could tell
			}
		}
		room := max(tail+count+styled+head, 1)
		if tail > 0 && count == 0 {
			room = tail + 1 + head // also some line between two heads
		}
		if l.across { // lines look better with a start and an end
			if room = tail + count + head + 1; count > 0 {
				room++
				tail++
			}
			room = max(room, 3)
			if head > 0 {
				room = max(room, 4)
			}
		}
		for k := range nets {
			if nets[k].track >= 0 {
				nets[k].track += v + tail
			}
		}
		l.tracks[i] = nets
		v += room
	}
	l.h = v
	return nil
}

// assign puts nets that would overlap into different tracks. It reports false
// if two need to be above each other.
func assign(nets []net) (count int, ok bool) {
	var left []int
	for i := range nets {
		if nets[i].lo < nets[i].hi {
			left = append(left, i)
		}
	}
	// How many others have to come first, and how many more crossings there are
	// if a net comes before the rest than if it comes after.
	first, cost := make([]int, len(nets)), make([]int, len(nets))
	tell := func(i, j, by int) {
		a, b := &nets[i], &nets[j]
		if a.ends(b.from) { // a line down to some place starts below one that leaves there
			first[i] += by
		}
		if a.lo <= b.hi && b.lo <= a.hi {
			cost[i] += by * (a.cost(b) - b.cost(a))
		}
	}
	for _, i := range left {
		for _, j := range left {
			if i != j {
				tell(i, j, 1)
			}
		}
	}
	for len(left) > 0 {
		var ready []int
		for _, i := range left {
			if first[i] == 0 {
				ready = append(ready, i)
			}
		}
		if len(ready) == 0 {
			return 0, false
		}
		slices.SortStableFunc(ready, func(a, b int) int {
			return cmp.Or(cost[a]-cost[b], nets[a].lo-nets[b].lo)
		})
		var placed []int
		for k, r := range ready {
			if k > 0 && cost[r] > 0 {
				break
			}
			n := &nets[r]
			if !slices.ContainsFunc(placed, func(o int) bool { return n.lo <= nets[o].hi && nets[o].lo <= n.hi }) {
				n.track = count
				placed = append(placed, r)
			}
		}
		left = slices.DeleteFunc(left, func(i int) bool { return nets[i].track >= 0 })
		for _, i := range left {
			for _, j := range placed {
				tell(i, j, -1)
			}
		}
		count++
	}
	return count, true
}

// view draws on a canvas in the directions of a layout.
type view struct {
	*canvas
	dir string
	h   int
}

func (w *view) spot(u, v int) (x, y int) {
	switch w.dir {
	case "BT":
		return u, w.h - 1 - v
	case "LR":
		return v, u
	case "RL":
		return w.h - 1 - v, u
	}
	return u, v
}

// turn maps the sides: up is toward the layer before, left toward lower u.
func (w *view) turn(d dirs) dirs {
	var to [4]dirs // for up, down, left, right
	switch w.dir {
	case "BT":
		to = [4]dirs{down, up, left, right}
	case "LR":
		to = [4]dirs{left, right, up, down}
	case "RL":
		to = [4]dirs{right, left, up, down}
	default:
		return d
	}
	var out dirs
	for i, side := range []dirs{up, down, left, right} {
		if d&side != 0 {
			out |= to[i]
		}
	}
	return out
}

func (w *view) put(u, v int, to dirs, sty stroke, owner int32) {
	x, y := w.spot(u, v)
	w.line(x, y, line{owner, w.turn(to), sty, true, false})
}

// head draws the end of a line that points to one side.
func (w *view) head(u, v int, h head, to dirs) {
	x, y := w.spot(u, v)
	s := map[dirs]string{up: "▲", down: "▼", left: "◄", right: "►"}[w.turn(to)]
	switch h {
	case circle:
		s = "o"
	case cross:
		s = "╳"
	}
	w.mark(x, y, s)
}

func (l *layout) draw(dir string) (*canvas, *Error) {
	cw, ch := l.w, l.h
	if l.across {
		cw, ch = ch, cw
	}
	c, err := newCanvas(cw, ch)
	if err != nil {
		return nil, err
	}
	w := &view{c, dir, l.h}
	for i := range l.parts {
		l.drawPart(w, &l.parts[i], int32(i)+1)
	}
	owner := int32(len(l.parts))
	for i, nets := range l.tracks {
		for k := range nets {
			owner++
			l.drawNet(w, i, &nets[k], owner)
		}
	}
	return c, nil
}

func (l *layout) drawPart(w *view, p *part, owner int32) {
	v := l.v[p.layer]
	depth := l.depth[p.layer]
	mid := p.u + p.mid()
	// The top left corner on the screen.
	x, y := w.spot(p.u, v)
	x2, y2 := w.spot(p.u+p.size-1, v+p.depth-1)
	x, x2, y, y2 = min(x, x2), max(x, x2), min(y, y2), max(y, y2)
	cw, ch := x2-x+1, y2-y+1
	switch p.kind {
	case isBox:
		sh := l.flow.nodes[p.node].shape
		w.box(x, y, cw, ch, line{owner: owner, round: sh == round || sh == cylinder})
		inner := ch - 2
		if sh == cylinder {
			for i := x + 1; i < x+cw-1; i++ {
				w.line(i, y+1, line{owner: owner, to: left | right})
			}
			w.join(x, y+1, right)
			w.join(x+cw-1, y+1, left)
			y++
			inner--
		}
		if sh == diamond {
			for _, k := range [][2]int{{x, y}, {x2, y}, {x, y2}, {x2, y2}} {
				w.mark(k[0], k[1], "◇")
			}
		}
		w.lines(x+1, y+1+(inner-len(p.text))/2, cw-2, p.text)
	case isPass:
		for i := range depth {
			w.put(mid, v+i, up|down, p.sty, owner)
		}
	case isLabel:
		for i := p.depth; i < depth; i++ {
			w.put(mid, v+i, up|down, p.sty, owner)
		}
		w.lines(x, y, cw, p.text)
		// The line goes on beside the text, and through an empty row in it.
		for i := range p.depth {
			free := false
			if l.across {
				t := textWidth(p.text[p.mid()])
				at := (p.depth - t) / 2
				if w.dir == "RL" {
					at = p.depth - t - at
				}
				free = t == 0 || i < at-1 || i > at+t
			} else {
				k := i
				if w.dir == "BT" {
					k = p.depth - 1 - i
				}
				free = p.text[k] == ""
			}
			if free {
				w.put(mid, v+i, up|down, p.sty, owner)
			}
		}
	case isTurn:
		w.put(mid-1, v, up|right, p.sty, owner)
		w.put(mid, v, left|right, p.sty, owner)
		w.put(mid+1, v, up|left, p.sty, owner)
		if len(p.text) == 0 {
			return
		}
		switch w.dir {
		case "TB":
			y++
		case "LR":
			x += 2
			cw -= 2
		case "RL":
			cw -= 2
		}
		if l.across {
			y += (ch - len(p.text)) / 2
		}
		w.lines(x, y, cw, p.text)
	}
}

// lines writes text in the middle of some cells.
func (c *canvas) lines(x, y, w int, text []string) {
	for i, t := range text {
		c.text(x+(w-textWidth(t))/2, y+i, t)
	}
}

func (l *layout) drawNet(w *view, layer int, n *net, owner int32) {
	sty := l.segs[n.segs[0]].sty
	a := &l.parts[l.segs[n.segs[0]].a]
	start, end := l.v[layer]+a.depth, l.v[layer+1]
	if a.kind != isBox {
		start = l.v[layer] + l.depth[layer]
	}
	last := n.track // where the line turns
	if last < 0 {
		last = end
	}
	for v := start; v < last; v++ {
		w.put(n.from, v, up|down, sty, owner)
	}
	if n.track >= 0 {
		w.put(n.from, n.track, up, sty, owner)
		for u := n.lo; u <= n.hi; u++ {
			to := left | right
			if u == n.lo {
				to = right
			} else if u == n.hi {
				to = left
			}
			w.put(u, n.track, to, sty, owner)
		}
		for _, u := range n.to {
			w.put(u, n.track, down, sty, owner)
			for v := n.track + 1; v < end; v++ {
				w.put(u, v, up|down, sty, owner)
			}
		}
	}
	for _, i := range n.segs {
		s := l.segs[i]
		if s.atB != noHead {
			w.head(s.portB, end-1, s.atB, down)
		} else if l.parts[s.b].kind == isBox {
			x, y := w.spot(s.portB, end)
			w.join(x, y, w.turn(up))
		}
	}
	if a.kind != isBox {
		return
	}
	if h := l.segs[n.segs[0]].atA; h != noHead {
		w.head(n.from, start, h, up)
	} else {
		x, y := w.spot(n.from, start-1)
		w.join(x, y, w.turn(down))
	}
}
