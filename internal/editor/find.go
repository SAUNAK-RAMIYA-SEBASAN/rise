package editor

import (
	"runtime"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
)

const (
	searchPiece  = 64 << 10  // bytes searched at a time
	longLine     = 64 << 10  // lines longer than this are not searched from their start
	nearby       = 1024      // bytes read to find where a cluster starts
	maxRecount   = 1 << 20   // larger edits make the matches be counted again
	fewMatches   = 200       // up to here each replacement is stored on its own
	maxReplaced  = 100 << 20 // most bytes the text may have after replacing all
	contextLines = 3         // rows kept above the line GoTo goes to
)

// Query is what to search for: plain text, not a pattern.
type Query struct {
	Text      string
	MatchCase bool
}

type span struct{ lo, hi int }

// finder is a query prepared for searching.
type finder struct {
	query    Query
	runes    []rune   // without case, only for a search that ignores it
	starts   []string // the ways a match can start
	overlaps bool     // two matches could share text, as "aa" in "aaa"
	never    bool     // it holds a line break, and matches stay in one line
}

// newFinder returns nil for an empty query.
func newFinder(q Query) *finder {
	if q.Text == "" {
		return nil
	}
	f := &finder{query: q, never: strings.Contains(q.Text, "\n"), starts: []string{q.Text}}
	runes := []rune(q.Text)
	if !q.MatchCase {
		for i := range runes {
			runes[i] = foldRune(runes[i])
		}
		f.runes, f.starts = runes, nil
		for r, more := runes[0], true; more; more = r != runes[0] {
			f.starts = append(f.starts, string(r))
			r = unicode.SimpleFold(r)
		}
		if runes[0] == 'i' {
			f.starts = append(f.starts, "İ")
		}
	}
	// The longest start that is also an end, as in the KMP search.
	border := make([]int, len(runes))
	for i := 1; i < len(runes); i++ {
		k := border[i-1]
		for k > 0 && runes[k] != runes[i] {
			k = border[k-1]
		}
		if runes[k] == runes[i] {
			k++
		}
		border[i] = k
	}
	f.overlaps = border[len(runes)-1] > 0
	return f
}

// foldRune maps all cases of a letter to one rune. It compares rune by rune, so
// a match always covers whole runes of the text, whatever their length.
func foldRune(r rune) rune {
	if r < utf8.RuneSelf {
		if r >= 'A' && r <= 'Z' {
			r += 'a' - 'A'
		}
		return r
	}
	if r == 'İ' { // its lower case is not one of its simple folds
		return 'i'
	}
	low := r
	for x := unicode.SimpleFold(r); x != r; x = unicode.SimpleFold(x) {
		low = min(low, x)
	}
	if low < utf8.RuneSelf {
		return foldRune(low)
	}
	return low
}

// matchAt returns the end of the match that starts at i, or -1.
func (f *finder) matchAt(s string, i int) int {
	for _, want := range f.runes {
		if i >= len(s) {
			return -1
		}
		r, n := rune(s[i]), 1
		if r >= utf8.RuneSelf {
			if r, n = utf8.DecodeRuneInString(s[i:]); r == utf8.RuneError && n == 1 {
				return -1
			}
		}
		if r != want && foldRune(r) != want {
			return -1
		}
		i += n
	}
	return i
}

// hits goes through the matches in s, from left to right and without overlaps.
type hits struct {
	f     *finder
	s     string
	pos   int
	ahead [5]int // next place of each start, if not before pos
	begun bool
	known int // a place between two clusters
}

func (h *hits) next() (m span, ok bool) {
	if h.f.never {
		return m, false
	}
	if !h.begun {
		h.begun = true
		for i := range h.ahead {
			h.ahead[i] = -1
		}
	}
	for {
		lo := len(h.s)
		for i, start := range h.f.starts {
			if h.ahead[i] < h.pos {
				h.ahead[i] = len(h.s)
				if n := strings.Index(h.s[h.pos:], start); n >= 0 {
					h.ahead[i] = h.pos + n
				}
			}
			lo = min(lo, h.ahead[i])
		}
		if lo == len(h.s) {
			return m, false
		}
		hi := lo + len(h.f.query.Text)
		if h.f.runes != nil {
			hi = h.f.matchAt(h.s, lo)
		}
		if hi >= 0 && h.boundary(lo) && h.boundary(hi) {
			h.pos, h.known = hi, hi
			return span{lo, hi}, true
		}
		_, n := utf8.DecodeRuneInString(h.s[lo:])
		h.pos = lo + n
	}
}

// boundary reports whether at is between two clusters.
func (h *hits) boundary(at int) bool {
	if at == 0 || at == h.known || at == len(h.s) {
		return true
	}
	if yes, sure := splits(h.s, at); sure {
		return yes
	}
	// Go back to a certain boundary and divide the text from there.
	from := at
	for from > max(h.known, at-nearby) {
		_, n := utf8.DecodeLastRuneInString(h.s[:from])
		from -= n
		if from == 0 {
			break
		}
		if yes, sure := splits(h.s, from); yes && sure {
			break
		}
	}
	// Only the next rune matters for whether a cluster ends before it.
	_, next := utf8.DecodeRuneInString(h.s[at:])
	for _, c := range term.Clusters(h.s[from:at+next], 0) {
		if from+c.Start > at {
			return false
		}
		if h.known = from + c.Start; h.known == at {
			return true
		}
	}
	return false
}

// splits reports whether two clusters meet at a place inside s. It is not sure
// when that depends on more than the two runes there.
func splits(s string, at int) (yes, sure bool) {
	a, b := s[at-1], s[at]
	if a < utf8.RuneSelf && b < utf8.RuneSelf {
		return a != '\r' || b != '\n', true
	}
	before, _ := utf8.DecodeLastRuneInString(s[:at])
	after, _ := utf8.DecodeRuneInString(s[at:])
	// In some Asian scripts a mark can join the letters on both sides.
	joins := after >= 0x900 && after < 0x1e00 || after >= 0xa000 && after < 0x1f000
	if standsAlone(after) && (standsAlone(before) || unicode.IsMark(before) && !joins) {
		return true, true
	}
	if standsAlone(before) && before >= ' ' && unicode.In(after, unicode.Mn, unicode.Me) {
		return false, true
	}
	return false, false
}

// standsAlone reports whether a rune is never joined to another one of these,
// or to a mark before it. It covers the runes that text mostly consists of.
func standsAlone(r rune) bool {
	switch {
	case r < 0x7f:
		return r >= ' ' || r == '\t' || r == '\n'
	case r < 0xa0:
		return false
	case r < 0x300:
		return r != 0xad
	case r >= 0x1100 && r <= 0x11ff, r >= 0xa960 && r <= 0xa97f, r >= 0xd7b0 && r <= 0xd7ff, // Hangul parts
		r >= 0x1cd0 && r <= 0x1cff, r == 0x0d4e, r == 0x0e33, r == 0x0eb3, r == 0xff9e, r == 0xff9f, r == utf8.RuneError:
		return false
	case r >= 0x1f300 && r <= 0x1f64f, r >= 0x1f680 && r <= 0x1f6ff, r >= 0x1f900 && r <= 0x1f9ff:
		return r < 0x1f3fb || r > 0x1f3ff // skin tones
	case r >= 0x11000 && r < 0x20000:
		return false
	}
	return unicode.IsLetter(r) || unicode.IsPunct(r)
}

// search is the query of an editor and what is known about its matches.
type search struct {
	f       *finder
	counted bool
	total   int
	// before is the number of matches that start before at. Moving at to
	// another match needs only the matches between the two places.
	at, before int
	// The last answer about whether the selection is a match.
	asked    selection
	version  uint64
	selected bool
}

// widen returns a range that holds lo to hi and can be searched on its own: whole
// lines, or in a very long line enough text around it.
func (m *model) widen(lo, hi int) (from, to int) {
	cut := func(off int) int {
		for off > 0 && off < m.buf.size && !utf8.RuneStart(m.buf.byteAt(off)) {
			off--
		}
		return off
	}
	margin := utf8.UTFMax*len(m.search.f.query.Text) + nearby
	from = m.buf.lineStart(m.buf.lineOf(lo))
	to = m.buf.lineStart(m.buf.lineOf(hi) + 1)
	// Matches that can overlap depend on the ones before them.
	if !m.search.f.overlaps {
		if lo-from > longLine+margin {
			from = cut(lo - margin)
		}
		if to-hi > longLine+margin {
			to = cut(hi + margin)
		}
	}
	return from, to
}

// eachMatch calls f with the matches in a range from widen, until it returns
// false.
func (m *model) eachMatch(from, to int, f func(span) bool) {
	for from < to {
		end := to
		if to-from > 2*searchPiece {
			end = min(to, m.buf.lineStart(m.buf.lineOf(from+searchPiece)+1))
		}
		h := hits{f: m.search.f, s: m.buf.slice(from, end)}
		for {
			s, ok := h.next()
			if !ok {
				break
			}
			if !f(span{from + s.lo, from + s.hi}) {
				return
			}
		}
		from = end
	}
}

// countMatches counts the matches that start from lo up to hi. A lot of text is
// divided among several goroutines, which only read it.
func (m *model) countMatches(lo, hi int) int {
	if lo >= hi {
		return 0
	}
	from, to := m.widen(lo, hi)
	parts := min(runtime.GOMAXPROCS(0), 8, (to-from)/(4*searchPiece)+1)
	counts := make([]int, parts)
	var wg sync.WaitGroup
	size := to - from
	for i := range parts {
		end := to
		if i < parts-1 {
			end = min(to, max(from, m.buf.lineStart(m.buf.lineOf(to-size+size/parts*(i+1))+1)))
		}
		part := func(from, end int) {
			n := 0
			m.eachMatch(from, end, func(s span) bool {
				if s.lo >= lo && s.lo < hi {
					n++
				}
				return s.lo < hi
			})
			counts[i] = n
		}
		if i == parts-1 {
			part(from, end)
		} else {
			wg.Add(1)
			go func(from int) {
				defer wg.Done()
				part(from, end)
			}(from)
		}
		from = end
	}
	wg.Wait()
	total := 0
	for _, n := range counts {
		total += n
	}
	return total
}

// count makes sure that the number of matches is known.
func (m *model) count() {
	if q := &m.search; !q.counted {
		q.counted, q.total, q.at, q.before = true, m.countMatches(0, m.buf.size), 0, 0
	}
}

// anyMatch reports whether there is a match. It counts them, which the find bar
// needs anyway and which is faster than looking for one that does not exist.
func (m *model) anyMatch() bool {
	if m.search.f == nil {
		return false
	}
	m.count()
	return m.search.total > 0
}

// firstMatch returns the first match that starts at off or later.
func (m *model) firstMatch(off int) (found span, ok bool) {
	from, to := m.widen(off, m.buf.size)
	m.eachMatch(from, to, func(s span) bool {
		if s.lo >= off {
			found, ok = s, true
		}
		return !ok
	})
	return found, ok
}

// lastMatch returns the last match that ends at off or before.
func (m *model) lastMatch(off int) (found span, ok bool) {
	for hi := off; ; {
		from, to := m.widen(max(hi-searchPiece, 0), hi)
		m.eachMatch(from, to, func(s span) bool {
			if s.hi <= off {
				found, ok = s, true
			}
			return s.hi <= off
		})
		if ok || from == 0 {
			return found, ok
		}
		hi = from
	}
}

// onMatch reports whether the selected text is one of the matches.
func (m *model) onMatch() bool {
	q := &m.search
	lo, hi := m.sel.bounds()
	if q.f == nil || lo == hi {
		return false
	}
	if q.asked != m.sel || q.version != m.hist.version {
		q.asked, q.version, q.selected = m.sel, m.hist.version, false
		from, to := m.widen(lo, hi)
		m.eachMatch(from, to, func(s span) bool {
			q.selected = q.selected || s == span{lo, hi}
			return s.lo < lo
		})
	}
	return q.selected
}

// uncount takes the matches around an edit out of the count, before it happens.
// The function it returns adds the new ones afterwards.
func (m *model) uncount(off, del, ins int) func() {
	q := &m.search
	if q.f == nil || !q.counted {
		return func() {}
	}
	if del+ins > maxRecount {
		q.counted = false
		return func() {}
	}
	from, to := m.widen(off, off+del)
	gone := 0
	m.eachMatch(from, to, func(s span) bool {
		gone++
		if s.lo < q.at && q.at < to {
			q.before--
		}
		return true
	})
	return func() {
		added := 0
		m.eachMatch(from, to+ins-del, func(span) bool { added++; return true })
		q.total += added - gone
		if q.at >= to {
			q.at += ins - del
			q.before += added - gone
		} else if q.at > from {
			q.at = from
		}
	}
}

func (e *Editor) selectMatch(s span, ok bool) bool {
	if ok {
		e.m.setCaret(s.lo, false)
		e.m.setCaret(s.hi, true)
	}
	return ok
}

// SetQuery marks the visible matches of q. An empty text clears them.
func (e *Editor) SetQuery(q Query) {
	if f := e.m.search.f; f != nil && f.query == q {
		return
	}
	e.m.search = search{f: newFinder(q)}
}

// FindNext selects the next match in one direction, starting from the selection
// and going on at the other end of the text. It returns false if there is none.
func (e *Editor) FindNext(forward bool) bool {
	m := &e.m
	if !m.anyMatch() {
		return false
	}
	lo, hi := m.sel.bounds()
	find, from, again := m.firstMatch, hi, 0
	if !forward {
		find, from, again = m.lastMatch, lo, m.buf.size
	}
	s, ok := find(from)
	if !ok {
		s, ok = find(again)
	}
	return e.selectMatch(s, ok)
}

// FindFrom selects the first match at or after a position, going on at the
// start of the text. It returns false if there is none.
func (e *Editor) FindFrom(line, col int) bool {
	m := &e.m
	if !m.anyMatch() {
		return false
	}
	s, ok := m.firstMatch(m.offsetOf(line, col))
	if !ok {
		s, ok = m.firstMatch(0)
	}
	return e.selectMatch(s, ok)
}

// Matches returns the number of the selected match, or 0 if none is selected,
// and the count of all.
func (e *Editor) Matches() (current, total int) {
	m, q := &e.m, &e.m.search
	if q.f == nil {
		return 0, 0
	}
	lo, _ := m.sel.bounds()
	m.count()
	if !m.onMatch() {
		return 0, q.total
	}
	// Count from the nearest place where the number is known.
	near := max(lo-q.at, q.at-lo)
	if lo < near {
		q.at, q.before = 0, 0
	} else if m.buf.size-lo < near {
		q.at, q.before = m.buf.size, q.total
	}
	q.before += m.countMatches(q.at, lo) - m.countMatches(lo, q.at)
	q.at = lo
	return q.before + 1, q.total
}

// Replace replaces the selected text if it is a match. Then it selects the next
// match, and returns false if there is none.
func (e *Editor) Replace(with string) bool {
	if e.m.onMatch() {
		e.m.insert(with, editOther)
		e.fit()
	}
	return e.FindNext(true)
}

// ReplaceAll replaces all matches as one undo step and returns their count. It
// does nothing, and returns 0, if the text would become larger than maxReplaced.
func (e *Editor) ReplaceAll(with string) int {
	m := &e.m
	if m.search.f == nil {
		return 0
	}
	with = m.buf.withEOL(with)
	text := m.buf.String()
	var found []span
	size := len(text)
	for h := (hits{f: m.search.f, s: text}); ; {
		s, ok := h.next()
		if !ok {
			break
		}
		found = append(found, s)
		size += len(with) - (s.hi - s.lo)
	}
	if len(found) == 0 || size > maxReplaced {
		return 0
	}
	m.replaceSpans(text, found, with)
	e.fit()
	return len(found)
}

// replaceSpans replaces parts of the text, given in order, as one undo step. The
// caret stays at the same place of the text.
func (m *model) replaceSpans(text string, spans []span, with string) {
	before, caret := m.sel, m.sel.caret
	for _, s := range spans {
		if s.lo >= m.sel.caret {
			break
		}
		caret += len(with) - (min(s.hi, m.sel.caret) - s.lo)
	}
	first := len(m.hist.done)
	apply := func(off int, old, new string) {
		if old == new {
			return
		}
		c := change{off: off, old: old, new: new, before: before, joins: len(m.hist.done) > first}
		m.splice(off, old, new)
		m.hist.push(c)
	}
	if len(spans) <= fewMatches {
		for i := len(spans) - 1; i >= 0; i-- { // backward, so the places stay right
			// A copy, since a part of text would keep all of it in memory.
			apply(spans[i].lo, strings.Clone(text[spans[i].lo:spans[i].hi]), with)
		}
	} else {
		lo, hi := spans[0].lo, spans[len(spans)-1].hi
		var sb strings.Builder
		at := lo
		for _, s := range spans {
			sb.WriteString(text[at:s.lo])
			sb.WriteString(with)
			at = s.hi
		}
		apply(lo, text[lo:hi], sb.String())
	}
	m.setCaret(m.snap(caret), false)
	for i := range m.hist.done[first:] {
		m.hist.done[first+i].after = m.sel
	}
}

// offsetOf returns the caret position after col clusters of a line. Both are
// limited to what there is.
func (m *model) offsetOf(line, col int) int {
	line = min(max(line, 0), m.buf.lineCount()-1)
	l := m.layout(line)
	r := len(l.rows) - 1
	for r > 0 && l.rows[r].col > col {
		r--
	}
	cs, pos := m.clusters(place{line, r})
	if col -= l.rows[r].col; col <= 0 || len(cs) == 0 {
		return pos
	}
	return pos + cs[min(col, len(cs))-1].End
}

// GoTo moves the caret to the start of a line and shows it near the top.
func (e *Editor) GoTo(line int) {
	m := &e.m
	line = min(max(line, 0), m.buf.lineCount()-1)
	m.setCaret(m.buf.lineStart(line), false)
	m.top = m.move(place{line: line}, -min(contextLines, m.height/4))
	m.reveal()
}
