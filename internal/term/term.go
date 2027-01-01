// Package term holds the display rules every view shares: making untrusted
// text safe, measuring it in terminal cells, and the ANSI-only theme.
//
// Text from a file must pass through Safe or Clusters before it is styled.
package term

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/rivo/uniseg"
)

// TabStop is the distance between tab stops, in cells.
const TabStop = 4

// SafeRune maps a rune that could control the terminal, or reorder the text
// around it, to one visible rune. Newline and tab are returned unchanged.
func SafeRune(r rune) rune {
	switch {
	case r == '\n' || r == '\t':
		return r
	case r < 0x20:
		return 0x2400 + r // Unicode "control pictures", such as ␛
	case r == 0x7f:
		return 0x2421
	case r >= 0x80 && r <= 0x9f,
		r >= 0x202a && r <= 0x202e,            // bidirectional overrides
		r >= 0x2066 && r <= 0x2069,            // bidirectional isolates
		r == 0x200e, r == 0x200f, r == 0x061c, // direction marks
		r == 0x200b, r >= 0x2060 && r <= 0x2064, // invisible
		isTag(r),
		r == 0x2028, r == 0x2029, r == 0xfeff:
		return 0xfffd
	}
	return r
}

// isTag reports whether r is an invisible copy of an ASCII character. Only the
// flags of England, Scotland and Wales use them.
func isTag(r rune) bool { return r >= 0xe0000 && r <= 0xe007f }

// mapUnsafe replaces each rune that SafeRune changes, except in such a flag.
func mapUnsafe(s string, to func(rune) rune) string {
	flag := false
	return strings.Map(func(r rune) rune {
		flag = r == 0x1f3f4 || flag && isTag(r)
		if flag || SafeRune(r) == r {
			return r
		}
		return to(r)
	}, strings.ToValidUTF8(s, "\ufffd"))
}

// Strip removes what Safe would replace.
func Strip(s string) string { return mapUnsafe(s, func(rune) rune { return -1 }) }

// Safe applies SafeRune to all of s. Invalid UTF-8 becomes U+FFFD.
// The result has as many runes as s. It must be given raw text, never text
// that is already styled.
func Safe(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 0x7f || c < 0x20 && c != '\n' && c != '\t' {
			return mapUnsafe(s, SafeRune)
		}
	}
	return s
}

// maxCluster is the most bytes one cluster may span. The longest real emoji
// sequences are under 60. Without a limit, a letter followed by a megabyte of
// accents would be a single unit that is measured again on every key press.
const maxCluster = 256

func firstCluster(s string) string {
	if len(s) > maxCluster {
		n := maxCluster
		for n > maxCluster-utf8.UTFMax && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	first, _, _, _ := uniseg.FirstGraphemeClusterInString(s, -1)
	return first
}

// Clean makes pasted or typed text storable: invalid UTF-8 and NUL, which
// would make the saved file unreadable, become U+FFFD.
func Clean(s string) string {
	return strings.ReplaceAll(strings.ToValidUTF8(s, "\ufffd"), "\x00", "\ufffd")
}

// Cluster is one user-visible character of a line.
type Cluster struct {
	Start, End int    // byte range in the string given to Clusters
	Text       string // safe text to draw; a tab becomes spaces
	Width      int    // cells taken by Text, always at least 1
}

// plain returns the length and the width of the first character of s if it is
// one that joins only with special ones, or 0. A control character ends a
// cluster too, except between \r and \n.
func plain(s string) (n, width int) {
	switch c := s[0]; {
	case c == '\r' || c == '\n':
		if len(s) > 1 && s[1] == '\n' || c == '\n' {
			return 0, 0
		}
		return 1, 1
	case c < 0x80:
		return 1, 1
	}
	r, n := utf8.DecodeRuneInString(s)
	switch {
	case r >= 0x80 && r <= 0x9f, r >= 0xc0 && r <= 0x24f, r >= 0x400 && r <= 0x481: // C1, Latin, Cyrillic
		return n, 1
	case r >= 0x3041 && r <= 0x3096, r >= 0x30a1 && r <= 0x30fa, r >= 0x4e00 && r <= 0x9fff, r >= 0xac00 && r <= 0xd7a3:
		return n, 2 // kana, Chinese characters, Hangul
	}
	return 0, 0
}

// Clusters splits one line, without its line ending, into the units a caret
// moves over. startCol is the cell column where s begins, which decides how
// wide its tabs are.
func Clusters(s string, startCol int) []Cluster {
	out := make([]Cluster, 0, len(s))
	col := startCol
	for i := 0; i < len(s); {
		// Two plain characters in a row never join, which is much faster to see
		// than to look for clusters.
		n, width := plain(s[i:])
		if n == 0 {
			n = len(firstCluster(s[i:]))
		} else if i+n < len(s) {
			if next, _ := plain(s[i+n:]); next == 0 {
				n, width = len(firstCluster(s[i:])), 0
			}
		}
		c := Cluster{Start: i, End: i + n, Text: s[i : i+n], Width: 1}
		switch {
		case c.Text == "\t":
			c.Width = TabStop - col%TabStop
			c.Text = "    "[:c.Width] // as long as TabStop
		case width > 0:
			c.Width = width
			if s[i] < 0x20 || s[i] == 0x7f || s[i] == 0xc2 {
				c.Text = Safe(c.Text)
			}
		default:
			c.Text = Safe(c.Text)
			c.Width = ansi.StringWidth(c.Text)
			if c.Width < 1 { // a lone combining or zero-width character
				c.Text, c.Width = "\ufffd", 1
			}
		}
		out = append(out, c)
		col += c.Width
		i += n
	}
	return out
}

// Fit cuts or pads an already styled single line to exactly width cells.
func Fit(styled string, width int) string {
	if width <= 0 {
		return ""
	}
	w := ansi.StringWidth(styled)
	if w > width {
		styled = ansi.Truncate(styled, width, "")
		w = ansi.StringWidth(styled)
	}
	return styled + strings.Repeat(" ", width-w)
}

// Theme is the full set of styles. It uses only the terminal's own default
// colors and 16-color palette, and every meaning also has a non-color cue.
type Theme struct {
	Text, Muted, Accent, Error          lipgloss.Style
	Selection, Bar, Active              lipgloss.Style
	Heading, Strong, Emphasis, Strike   lipgloss.Style
	Code, Quote, Link, LinkFocus, Mark  lipgloss.Style
	Math, Rule, ScrollTrack, ScrollGrip lipgloss.Style
	LineNumber, LineNumberCurrent       lipgloss.Style
	Match                               lipgloss.Style // a search result that is not selected
	Removed, Added                      lipgloss.Style // lines of a comparison; each also has a sign
	// Source code inside code blocks. Anything else uses Code.
	Keyword, String, Comment, Number, Function, Type lipgloss.Style
}

// NewTheme returns the theme.
func NewTheme() Theme {
	s := lipgloss.NewStyle
	return Theme{
		Text:        s(),
		Muted:       s().Faint(true),
		Accent:      s().Foreground(lipgloss.Cyan),
		Error:       s().Foreground(lipgloss.Red).Bold(true),
		Selection:   s().Reverse(true),
		Bar:         s(),
		Active:      s().Reverse(true).Bold(true),
		Heading:     s().Foreground(lipgloss.Blue).Bold(true),
		Strong:      s().Bold(true),
		Emphasis:    s().Italic(true),
		Strike:      s().Strikethrough(true),
		Code:        s().Foreground(lipgloss.Green),
		Quote:       s().Foreground(lipgloss.Yellow),
		Link:        s().Foreground(lipgloss.Cyan).Underline(true),
		LinkFocus:   s().Foreground(lipgloss.Cyan).Reverse(true),
		Mark:        s().Reverse(true),
		Math:        s().Foreground(lipgloss.Magenta),
		Rule:        s().Faint(true),
		ScrollTrack: s().Faint(true),
		ScrollGrip:  s(),

		LineNumber:        s().Faint(true),
		LineNumberCurrent: s().Bold(true),
		Match:             s().Foreground(lipgloss.Yellow).Underline(true),
		Removed:           s().Foreground(lipgloss.Red),
		Added:             s().Foreground(lipgloss.Green),

		Keyword:  s().Foreground(lipgloss.Magenta),
		String:   s().Foreground(lipgloss.Yellow),
		Comment:  s().Faint(true).Italic(true),
		Number:   s().Foreground(lipgloss.Cyan),
		Function: s().Foreground(lipgloss.Blue),
		Type:     s().Foreground(lipgloss.Red),
	}
}

// GutterWidth returns the cells the line-number column takes in a view of the
// given width, for a text of that many lines. It is 0 when the view is too
// narrow to spare them. Both views use it, so the text starts at one column.
func GutterWidth(lines, width int) int {
	n := max(3, len(strconv.Itoa(max(lines, 1)))) + 2
	if width < n+20 {
		return 0
	}
	return n
}

// Gutter draws one row of the column. line is 0-based; a negative line leaves
// the row blank, as on the continuation rows of a wrapped line.
func Gutter(t Theme, width, line int, current bool) string {
	if width <= 0 {
		return ""
	}
	if line < 0 {
		return strings.Repeat(" ", width)
	}
	style := t.LineNumber
	if current {
		style = t.LineNumberCurrent
	}
	num := strconv.Itoa(line + 1)
	return Fit(strings.Repeat(" ", max(0, width-1-len(num)))+style.Render(num), width)
}

// Scrollbar returns the character for each of height rows, already styled.
// total and top are in rows of content. It is blank when everything fits.
func Scrollbar(t Theme, height, total, top int) []string {
	out := make([]string, max(height, 0))
	if height <= 0 {
		return out
	}
	if total <= height {
		for i := range out {
			out[i] = " "
		}
		return out
	}
	grip := max(1, height*height/total)
	top = min(max(top, 0), total-height)
	start := top * (height - grip) / (total - height)
	for i := range out {
		if i >= start && i < start+grip {
			out[i] = t.ScrollGrip.Render("┃")
		} else {
			out[i] = t.ScrollTrack.Render("│")
		}
	}
	return out
}
