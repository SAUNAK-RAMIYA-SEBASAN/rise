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
		r >= 0x202a && r <= 0x202e, // bidirectional overrides
		r >= 0x2066 && r <= 0x2069, // bidirectional isolates
		r == 0x2028, r == 0x2029, r == 0xfeff:
		return 0xfffd
	}
	return r
}

// Safe applies SafeRune to all of s. Invalid UTF-8 becomes U+FFFD.
// The result has as many runes as s. It must be given raw text, never text
// that is already styled.
func Safe(s string) string {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c >= 0x7f || c < 0x20 && c != '\n' && c != '\t' {
			return strings.Map(SafeRune, strings.ToValidUTF8(s, "\ufffd"))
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

// Clusters splits one line, without its line ending, into the units a caret
// moves over. startCol is the cell column where s begins, which decides how
// wide its tabs are.
func Clusters(s string, startCol int) []Cluster {
	out := make([]Cluster, 0, len(s))
	col := startCol
	for i := 0; i < len(s); {
		n := 1
		// A printable ASCII byte followed by another ASCII byte stands alone.
		if c := s[i]; c < 0x20 || c > 0x7e || i+1 < len(s) && s[i+1] >= 0x80 {
			n = len(firstCluster(s[i:]))
		}
		c := Cluster{Start: i, End: i + n, Text: s[i : i+n], Width: 1}
		switch {
		case c.Text == "\t":
			c.Width = TabStop - col%TabStop
			c.Text = strings.Repeat(" ", c.Width)
		case n > 1 || s[i] < 0x20 || s[i] > 0x7e:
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
