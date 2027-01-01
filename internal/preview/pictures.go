package preview

import (
	"bytes"
	"image"
	"math"
	"strconv"

	tea "charm.land/bubbletea/v2"
	"github.com/yuin/goldmark/ast"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/platform"
)

// This file lays out and shows images, and table.go does the same in cells. Only an image that is not part of a
// line of text becomes a picture. Until its file was read, and when it cannot
// be shown, its text stands in for it. The layout only asks what is known: the
// app loads what Wanted returns, then calls PicturesChanged.

const maxTarget = 1000

// imageIn returns the image that n is, also inside a link of its own.
func imageIn(n ast.Node) (*ast.Image, *ast.Link) {
	switch n := n.(type) {
	case *ast.Image:
		return n, nil
	case *ast.Link:
		if img, ok := n.FirstChild().(*ast.Image); ok && img.NextSibling() == nil {
			return img, n
		}
	}
	return nil, nil
}

// imagePart is a piece of a paragraph or table cell that has only images: a
// picture with the words below it, or the text of some that cannot be shown.
type imagePart struct {
	pic   *pic // nil for text
	runs  []run
	line  int32
	width int // cells that runs need without wrapping; only for a cell
}

// images reads a paragraph or cell that has nothing but images, and at most
// limit of them. It returns false if n is something else. want is how wide to
// load a picture that is not known yet.
func (r *layout) images(n ast.Node, line int32, limit int, want int32) ([]imagePart, bool) {
	some := 0
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		r.tick()
		if img, _ := imageIn(c); img != nil {
			some++
		} else if t, ok := c.(*ast.Text); !ok || len(bytes.TrimSpace(t.Segment.Value(r.src))) > 0 {
			return nil, false
		}
	}
	if some == 0 || some > limit {
		return nil, false
	}
	var out []imagePart
	var text []ast.Node // shown as text, in one paragraph
	var notes []string
	flush := func() {
		if len(text) == 0 {
			return
		}
		out = append(out, imagePart{line: line, runs: r.inlines(line, func(in *inliner) {
			for i, c := range text {
				if i > 0 {
					in.str(" ", 0, 0)
				}
				in.node(c, 0, 0)
				if notes[i] != "" {
					in.str(notes[i], sMuted, 0)
				}
			}
		})})
		text, notes = nil, nil
	}
	for c := n.FirstChild(); c != nil && !r.stopped(); c = c.NextSibling() {
		img, link := imageIn(c)
		if img == nil {
			continue
		}
		if len(img.Destination) > maxTarget { // embedded data
			text, notes = append(text, c), append(notes, "")
			continue
		}
		target := string(unescape(img.Destination))
		r.charge(rowCost + len(target))
		p := pic{target: target, want: want}
		if known := r.source.Get(target); known != nil {
			p.loaded, p.known = true, *known
			p.known.Image = nil
		}
		if p.known.Width == 0 {
			r.pics = append(r.pics, p)
			note := p.known.Problem
			switch media := platform.MediaKind(target) != ""; {
			case p.known.Bytes > 0:
				note = " · " + size(p.known.Bytes)
			case note != "" && media:
				note = " · " + note
			case note != "":
				note = " not shown: " + note
			}
			text, notes = append(text, c), append(notes, note)
			continue
		}
		flush()
		at := r.lineOf(c, line)
		// The words below it matter where a picture is only coarse blocks.
		out = append(out, imagePart{pic: &p, line: at, runs: r.inlines(at, func(in *inliner) {
			if link == nil {
				in.children(img, sMuted, 0)
				return
			}
			dest := unescape(link.Destination)
			if len(dest) == 0 || !r.room(len(dest)) {
				in.children(img, sMuted, 0)
				return
			}
			r.charge(len(dest))
			r.links = append(r.links, linkTo(dest))
			id := int32(len(r.links))
			start := len(in.buf)
			in.children(img, sLink, id)
			if len(in.buf) == start {
				in.add(dest, sLink, id)
			} else {
				in.target(dest, 0, id)
			}
		})})
	}
	flush()
	return out, true
}

// pictures lays out a paragraph that has nothing but images. It returns false
// if n is something else.
func (r *layout) pictures(n ast.Node, width int, line int32) ([]row, bool) {
	if r.source == nil || n.Kind() != ast.KindParagraph && n.Kind() != ast.KindTextBlock {
		return nil, false
	}
	parts, ok := r.images(n, line, math.MaxInt, 0)
	if !ok {
		return nil, false
	}
	var out []row
	for _, p := range parts {
		if p.pic != nil {
			rows := r.picture(p, width)
			r.pics = append(r.pics, *p.pic)
			rows[0].pic, rows[0].pics = int32(len(r.pics)), 1
			out = append(out, rows...)
		}
		out = append(out, r.wrapRuns(p.runs, width)...)
	}
	return out, true
}

// picture returns the empty rows that a picture is drawn over.
func (r *layout) picture(p imagePart, width int) []row {
	cols, rows := r.source.Cells(&p.pic.known, width)
	p.pic.cols, p.pic.rows = int32(cols), int32(rows)
	out := make([]row, rows)
	for i := range out {
		r.chargeRow()
		out[i] = row{spans: []span{spaces(cols)}, w: int32(cols), line: p.line, num: i == 0}
	}
	return out
}

func linkTo(dest []byte) link { return link{url: string(dest)} }

func size(n int64) string {
	switch {
	case n < 1<<20:
		return strconv.FormatInt((n+1023)>>10, 10) + " KB"
	case n < 1<<30:
		return strconv.FormatInt((n+1<<19)>>20, 10) + " MB"
	}
	return strconv.FormatFloat(float64(n)/(1<<30), 'f', 1, 64) + " GB"
}

// forgetPictures drops the layouts that are based on something else than what
// is known about their images now. It reports whether there were any.
func (d *Document) forgetPictures() bool {
	if d.pictures == nil {
		return false
	}
	changed := false
	for i := range d.sections {
		s := &d.sections[i]
		if s.body == nil || s.heavy || s.kind != sectionPart || !d.outdated(s.body) {
			continue
		}
		s.body, changed = nil, true
		if s.pinned {
			s.pinned = false
		} else {
			for j, at := range d.live {
				if at == i {
					d.live = append(d.live[:j], d.live[j+1:]...)
					break
				}
			}
		}
	}
	return changed
}

func (d *Document) outdated(l *laid) bool {
	for _, b := range l.blocks {
		for _, p := range b.pics {
			now := d.pictures.Get(p.target)
			if now == nil {
				continue
			}
			known := *now
			known.Image = nil
			if !p.loaded || known != p.known {
				return true
			}
		}
	}
	return false
}

// PicturesChanged lays out again what depends on pictures that were loaded
// since. What is at the top of the view stays there.
func (p *Preview) PicturesChanged() {
	d := p.doc
	if d == nil || d.pictures == nil || len(d.sections) == 0 {
		return
	}
	line := d.lineAt(p.top)
	from := d.placeFor(line)
	into, same := 0, d.lay(from.sec).sameLine(from.row)
	if from.sec == p.top.sec {
		into = max(p.top.row-from.row, 0)
	}
	focus, _ := d.link(p.focus)
	if !d.forgetPictures() {
		return
	}
	if focus != nil {
		if l, _ := d.link(p.focus); l == nil || !l.same(focus) {
			p.focus = noFocus
		}
	}
	p.search = search{}
	if p.asked != noLineAsked {
		p.scrollTo(d.placeFor(p.asked))
		return
	}
	to := d.placeFor(line)
	if now := d.lay(to.sec).sameLine(to.row); now != same {
		into = min(into*now/max(same, 1), now-1)
	}
	to.row += into
	p.scrollTo(to)
}

// Wanted returns a function that loads the next image: first one on the screen,
// then one that is a page away. It is nil if nothing is missing. It blocks, so
// call it in the background, then call PicturesChanged.
func (p *Preview) Wanted() func() {
	d := p.doc
	if d == nil || d.pictures == nil || p.height == 0 || len(d.sections) == 0 {
		return nil
	}
	var target, near *pic
	d.eachBlock(d.move(p.top, -p.height), 3*p.height, func(at place, b *placed) bool {
		if len(b.pics) == 0 {
			return true
		}
		top := d.distance(p.top, at, 2*p.height+1)
		if top < 0 {
			top = -d.distance(at, p.top, 2*p.height+len(b.rows))
		}
		for i := range b.pics {
			pc := &b.pics[i]
			first, last := top, top+len(b.rows)
			if pc.rows > 0 {
				first = top + int(pc.row)
				last = first + int(pc.rows)
			}
			if last <= -p.height || first >= 2*p.height {
				continue
			}
			visible := first < p.height && last > 0
			if (near == nil || visible) && d.pictures.Need(pc.target, visible, int(pc.want)) {
				if visible {
					target = pc
					return false
				}
				near = pc
			}
		}
		return true
	})
	if target == nil {
		target = near
	}
	if target == nil {
		return nil
	}
	name, want := target.target, int(target.want)
	return func() { d.pictures.Load(name, want) }
}

// eachBlock calls f for the blocks in the rows after from, until it returns
// false.
func (d *Document) eachBlock(from place, rows int, f func(at place, b *placed) bool) {
	left := rows + from.row
	first := from.row
	for i := from.sec; i < len(d.sections) && left > 0; i++ {
		body := d.lay(i)
		for j := range body.blocks {
			b := &body.blocks[j]
			if b.top+len(b.rows) <= first {
				continue
			}
			if b.top >= left {
				return
			}
			if !f(place{i, b.top}, b) {
				return
			}
		}
		left -= body.rows
		first = 0
	}
}

// Pictures returns the images to draw over the view, whose top-left cell is at
// x and y of the screen.
func (p *Preview) Pictures(x, y int) []tea.Image {
	d := p.doc
	if d == nil || d.pictures == nil || p.width < 2 || p.height == 0 || len(d.sections) == 0 {
		return nil
	}
	d.pictures.NextFrame()
	clip := image.Rect(x, y, x+p.width-1, y+p.height)
	left, _ := p.margins()
	var out []tea.Image
	d.eachBlock(p.top, p.height, func(at place, b *placed) bool {
		if len(b.pics) == 0 {
			return true
		}
		top := d.distance(p.top, at, p.height+1)
		if top < 0 {
			top = -d.distance(at, p.top, len(b.rows)+1)
		}
		for _, pc := range b.pics {
			first := top + int(pc.row)
			if pc.rows == 0 || first >= p.height || first+int(pc.rows) <= 0 {
				continue
			}
			known := d.pictures.Show(pc.target)
			if known == nil || known.Image == nil {
				continue
			}
			col := p.gutter() + left + int(b.left) + int(b.rows[pc.row].w-pc.after-pc.cols)
			out = append(out, tea.Image{
				Image: known.Image, X: x + col, Y: y + first,
				Width: int(pc.cols), Height: int(pc.rows), Clip: &clip,
			})
		}
		return true
	})
	return out
}
