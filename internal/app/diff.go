package app

import (
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/fileio"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/term"
	"github.com/SAUNAK-RAMIYA-SEBASAN/rise/v2/internal/textdiff"
)

// This file shows what differs between two versions of a file. The page is
// opened from a question and only leads back to it, so nothing can be changed
// or saved here.

// maxShown is how much of one line is laid out, in bytes.
const maxShown = 8 << 10

type diffView struct {
	back  dialog // the question it belongs to
	id    int
	name  string
	which int // of the recovered copies
	ready bool
	again bool      // a newer version is being compared
	told  bool      // that there was one
	shown time.Time // since when this version is on the screen
	res   textdiff.Result
	disk  fileio.State // what was compared
	note  string       // instead of differences
	mine  string       // what the + lines are

	width  int // that laid is for
	laid   map[int][]string
	top    diffPlace
	stay   textdiff.Row // the line to keep at the top when the file changes
	part   int          // of that line
	auto   diffPlace    // where that has put the top; elsewhere the user has moved
	also   string
	number int // width of the line numbers
}

// diffPlace is a row of the screen: part of a row of the comparison.
type diffPlace struct{ row, part int }

type diffMsg struct {
	id   int
	res  textdiff.Result
	disk fileio.State
	note string
	also string // what differs besides the lines
}

// compareAgain is for a file that changes while its differences are shown. They
// stay until the new ones are ready.
func (m *Model) compareAgain() tea.Cmd {
	d := m.diff
	cmd := m.showDiff(0)
	m.diffs++
	d.id, d.again = m.diffs, true
	m.diff = d
	return func() tea.Msg {
		msg := cmd().(diffMsg)
		msg.id = d.id
		return msg
	}
}

// showDiff compares the two versions that the open question is about.
func (m *Model) showDiff(which int) tea.Cmd {
	d := &diffView{back: m.dialog, which: which, mine: "yours", stay: textdiff.Row{Kind: textdiff.Gap}}
	if m.dialog == dialogDiff {
		d.back = m.diff.back
	}
	m.diffs++
	d.id = m.diffs
	id := d.id
	var get func() (path, text string, format fileio.Format, err error)
	if d.back == dialogRecover {
		c := m.found.Copies[which]
		d.mine, d.name = "recovered", "Untitled"
		if c.Path != "" {
			d.name = oneLine(filepath.Base(c.Path))
		}
		if n := len(m.found.Copies); n > 1 {
			d.name = strconv.Itoa(which+1) + " of " + strconv.Itoa(n) + ": " + d.name
		}
		get = func() (string, string, fileio.Format, error) {
			text, err := c.Text()
			return c.Path, text, c.Format, err
		}
	} else {
		d.name = m.tabName(m.tab)
		path, text, format := m.file.Path, m.ed.Text(), m.file.Format
		get = func() (string, string, fileio.Format, error) { return path, text, format, nil }
	}
	m.diff, m.dialog = d, dialogDiff
	m.notice = noticeMsg{} // it would hide the keys
	return func() tea.Msg {
		msg := diffMsg{id: id}
		path, text, format, err := get()
		if err != nil {
			msg.note = "This text could not be read: " + plainError(err)
			return msg
		}
		file := &fileio.File{}
		if path != "" {
			if file, err = fileio.Load(path); err != nil {
				msg.note = "The file could not be read: " + plainError(err)
				return msg
			}
		}
		msg.disk = file.Disk
		msg.res = textdiff.Compare(file.Text, text)
		var also []string
		if msg.res.Endings {
			also = append(also, "line endings (LF or CRLF)")
		}
		if file.Exists && file.Format != format {
			also = append(also, "encoding ("+file.Format.String()+" on disk, "+format.String()+" here)")
		}
		msg.also = strings.Join(also, " and ")
		switch {
		case msg.res.TooMany:
			msg.note = "These versions differ in too many lines to show them"
			if msg.also != "" {
				msg.note += ". Also different: " + msg.also
			}
		case len(msg.res.Rows) > 0:
		case msg.also != "":
			msg.note = "The text is the same. Only this differs: " + msg.also
		default:
			msg.note = "Both versions are the same"
		}
		return msg
	}
}

func (m *Model) diffReady(msg diffMsg) tea.Cmd {
	d := m.diff
	if m.dialog != dialogDiff || d == nil || msg.id != d.id {
		return nil
	}
	// The line at the top stays there, if the file has changed only elsewhere.
	again := d.again
	if d.top != d.auto {
		d.stay, d.part = textdiff.Row{Kind: textdiff.Gap}, d.top.part
		for i := d.top.row; d.top != (diffPlace{}) && i < len(d.res.Rows) && d.stay.Kind == textdiff.Gap; i++ {
			d.stay = d.res.Rows[i]
		}
	}
	at, news := d.stay, again && msg.also != "" && msg.also != d.also
	d.ready, d.again, d.res, d.disk, d.note = true, false, msg.res, msg.disk, oneLine(msg.note)
	d.also = msg.also
	d.laid, d.top, d.shown = nil, diffPlace{}, m.now()
	if msg.also != "" && len(d.res.Rows) > 0 {
		// It must not go unseen, so it scrolls with the rows in any window.
		d.res.Rows = append([]textdiff.Row{{Kind: textdiff.Gap, Text: "Also different: " + msg.also}}, d.res.Rows...)
		for i := range d.res.Changes {
			d.res.Changes[i]++
		}
	}
	last := 0
	for _, r := range d.res.Rows {
		last = max(last, r.Line+1)
	}
	d.number = len(strconv.Itoa(last))
	if at.Kind != textdiff.Gap {
		d.top.row = len(d.res.Rows)
		for i, r := range d.res.Rows {
			if r.Kind != textdiff.Gap && (r.Kind == textdiff.Old) == (at.Kind == textdiff.Old) && r.Line >= at.Line {
				d.top.row = i
				if r.Text == at.Text {
					d.top.part = d.part
				}
				break
			}
		}
		if d.top.row == len(d.res.Rows) {
			m.diffScroll(0)
		}
	}
	d.auto = d.top
	if news { // it can be out of sight
		return m.say("Now also different: "+msg.also, false)
	}
	if !again || d.told {
		return nil
	}
	d.told = true // once is enough, since it hides the keys
	return m.say("The file has changed again; this is the new version", false)
}

// leaveDiff goes back to the question.
func (m *Model) leaveDiff() {
	d, t := m.diff, m.tab
	m.dialog, m.diff = d.back, nil
	m.question++
	if d.back == dialogConflict && d.ready && t.conflict && d.disk.Exists && m.now().Sub(d.shown) >= 500*time.Millisecond {
		t.seen, t.asked = d.disk, d.disk // the user has had the time to see it
	}
}

func (m *Model) diffKey(s string, held bool) tea.Cmd {
	if held && (s == "v" || s == "V" || s == "q" || s == "tab") {
		return nil
	}
	d := m.diff
	_, height := m.diffBody()
	switch s {
	case "esc", "q", "v", "V":
		m.leaveDiff()
	case "up":
		m.diffScroll(-1)
	case "down":
		m.diffScroll(1)
	case "pgup":
		m.diffScroll(-max(1, height-1))
	case "pgdown", "space":
		m.diffScroll(max(1, height-1))
	case "home":
		d.top = diffPlace{}
	case "end":
		d.top = diffPlace{row: len(d.res.Rows)}
		m.diffScroll(0)
	case "n", "N":
		if i := m.diffAt() + 1; i < len(d.res.Changes) {
			m.diffTo(i)
		}
	case "p", "P":
		if i := m.diffAt() - 1; i >= 0 {
			m.diffTo(i)
		}
	case "tab":
		if d.back == dialogRecover && len(m.found.Copies) > 1 {
			return m.showDiff((d.which + 1) % len(m.found.Copies))
		}
	}
	return nil
}

// diffAt returns the difference that the top of the view is at.
func (m *Model) diffAt() int {
	d, at := m.diff, 0
	for i, row := range d.res.Changes {
		if d.before(row) <= d.top.row {
			at = i
		}
	}
	return at
}

// before returns the row to put at the top to show the difference at row: the
// line before it, if there is one.
func (d *diffView) before(row int) int {
	if row > 0 && d.res.Rows[row-1].Kind == textdiff.Same {
		return row - 1
	}
	return row
}

func (m *Model) diffTo(i int) {
	d := m.diff
	d.top = diffPlace{row: d.before(d.res.Changes[i])}
	// Not clamped at the end, or the last ones would all be the same place.
}

// diffBody returns where the rows go.
func (m *Model) diffBody() (top, height int) {
	switch h := m.height; {
	case h >= 8:
		return 2, h - 4
	case h >= 3:
		return 1, h - 2
	default:
		return 0, h
	}
}

func (m *Model) diffScroll(by int) {
	d := m.diff
	_, height := m.diffBody()
	at, n := d.top, len(d.res.Rows)
	for ; by < 0 && (at.row > 0 || at.part > 0); by++ {
		if at.part--; at.part < 0 {
			at.row--
			at.part = len(m.diffRows(at.row)) - 1
		}
	}
	// The last row belongs at the end of the view, not at its start.
	end, room := diffPlace{row: n}, height
	for room > 0 && (end.row > 0 || end.part > 0) {
		if end.part--; end.part < 0 {
			end.row--
			end.part = len(m.diffRows(end.row)) - 1
		}
		room--
	}
	past := func(a diffPlace) bool { return a.row > end.row || a.row == end.row && a.part >= end.part }
	if by > 0 && past(at) {
		return // where the key for the next difference went
	}
	for ; by > 0 && !past(at); by-- {
		if at.part++; at.part >= len(m.diffRows(at.row)) {
			at = diffPlace{row: at.row + 1}
		}
	}
	if at.row >= n {
		at = end
	}
	d.top = at
}

// diffRows lays out one row of the comparison.
func (m *Model) diffRows(i int) []string {
	d := m.diff
	if d.width != m.width || d.laid == nil || len(d.laid) > 2000 {
		d.width, d.laid = m.width, map[int][]string{}
	}
	if rows, ok := d.laid[i]; ok {
		return rows
	}
	r, t := d.res.Rows[i], m.theme
	gutter := d.number + 2
	if m.width < gutter+20 {
		gutter = 1
	}
	if r.Kind == textdiff.Gap {
		var rows []string
		if r.Text == "" {
			r.Text = "⋯ " + plural(r.Skipped, "equal line", "equal lines")
		}
		for _, p := range wrapPlain(r.Text, max(1, m.width-gutter)) {
			rows = append(rows, term.Fit(strings.Repeat(" ", gutter)+t.Muted.Render(text(p)), m.width))
		}
		d.laid[i] = rows
		return rows
	}
	sign, style := " ", t.Text
	switch r.Kind {
	case textdiff.Old:
		sign, style = "-", t.Removed
	case textdiff.New:
		sign, style = "+", t.Added
	}
	text, from, to, cut := r.Text, r.From, r.To, ""
	if len(text) > maxShown {
		// Keep the start of what differs.
		start := 0
		if from > 200 {
			start = from - 100
			for start > 0 && text[start]&0xc0 == 0x80 {
				start--
			}
		}
		end := min(start+maxShown, len(text))
		if r.Kind != textdiff.Same {
			end = min(end, to+200)
		}
		for end < len(text) && end > start && text[end]&0xc0 == 0x80 {
			end--
		}
		cut = "… the line has " + strconv.Itoa(start+len(text)-end) + " more bytes"
		text, from, to = text[start:end], max(from-start, 0), min(max(to-start, 0), end-start)
	}
	marked := r.Kind != textdiff.Same && (from > 0 || to < len(text)) && from < to
	strong := style.Underline(true)
	parts := wrapPlain(text, max(1, m.width-gutter-2))
	rows := make([]string, 0, len(parts)+1)
	line := func(body string) {
		number := ""
		if len(rows) == 0 {
			number = strconv.Itoa(r.Line + 1)
		}
		left := ""
		if gutter > 1 {
			left = strings.Repeat(" ", gutter-1-len(number)) + t.Muted.Render(number) + " "
		}
		rows = append(rows, term.Fit(left+style.Render(sign)+" "+body, m.width))
	}
	for _, p := range parts {
		var b strings.Builder
		for _, c := range p {
			s := style
			if marked && c.Start < to && c.End > from {
				s = strong
			}
			b.WriteString(s.Render(c.Text))
		}
		line(b.String())
	}
	if cut != "" {
		line(t.Muted.Render(cut))
	}
	d.laid[i] = rows
	return rows
}

// wrapPlain breaks a raw line at spaces, or anywhere if a word is too long. It
// returns pieces of text that is safe to draw.
func wrapPlain(text string, width int) [][]term.Cluster {
	cl := term.Clusters(text, 0)
	var out [][]term.Cluster
	start, w, space := 0, 0, -1
	for i := 0; i < len(cl); i++ {
		if w+cl[i].Width > width && i > start {
			end := i
			if space > start {
				end = space
			}
			out = append(out, cl[start:end])
			start, w, space = end, 0, -1
			for _, c := range cl[start:i] {
				w += c.Width
			}
		}
		w += cl[i].Width
		if strings.HasPrefix(cl[i].Text, " ") {
			space = i + 1
		}
	}
	return append(out, cl[start:])
}

func (m *Model) diffPage() string {
	d, t := m.diff, m.theme
	top, height := m.diffBody()
	rows := make([]string, m.height)
	if top > 0 {
		count := ""
		if n := len(d.res.Changes); n > 0 {
			count = strconv.Itoa(m.diffAt()+1) + " of " + plural(n, "difference", "differences")
		}
		legend := t.Removed.Render("- on disk") + "  " + t.Added.Render("+ "+d.mine)
		left := " " + legend + "   "
		name := term.Fit(d.name, min(lipgloss.Width(d.name), max(0, m.width-lipgloss.Width(left)-len(count)-2)))
		rows[0] = left + t.Strong.Render(name)
		if gap := m.width - lipgloss.Width(rows[0]) - len(count) - 1; gap > 0 {
			rows[0] += strings.Repeat(" ", gap) + t.Muted.Render(count)
		}
		hints := []string{"Esc back", "n next", "p previous", "↑ ↓ scroll"}
		if d.back == dialogRecover && len(m.found.Copies) > 1 {
			hints = append(hints, "Tab next file")
		}
		line := ""
		for _, h := range hints {
			if lipgloss.Width(line)+lipgloss.Width(h)+3 <= m.width {
				line += " " + h + "  "
			}
		}
		rows[m.height-1] = t.Muted.Render(line)
		if m.notice.text != "" {
			style := t.Text
			if m.notice.bad {
				style = t.Error
			}
			rows[m.height-1] = " " + style.Render(m.notice.text)
		}
	}
	switch {
	case !d.ready:
		rows[top] = " Comparing…"
	case d.note != "":
		for i, p := range wrapPlain(d.note, max(1, m.width-2)) {
			if i < height {
				rows[top+i] = " " + text(p)
			}
		}
	default:
		if d.top.row < len(d.res.Rows) { // a new width can need fewer rows
			d.top.part = min(d.top.part, len(m.diffRows(d.top.row))-1)
		}
		y := 0
		for i := d.top.row; i < len(d.res.Rows) && y < height; i++ {
			lines := m.diffRows(i)
			if i == d.top.row {
				lines = lines[d.top.part:]
			}
			for _, l := range lines {
				if y < height {
					rows[top+y] = l
					y++
				}
			}
		}
	}
	for i := range rows {
		rows[i] = term.Fit(rows[i], m.width)
	}
	return strings.Join(rows, "\n")
}

func text(cl []term.Cluster) string {
	var b strings.Builder
	for _, c := range cl {
		b.WriteString(c.Text)
	}
	return b.String()
}
