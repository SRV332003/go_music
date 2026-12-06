package tui

import (
	"regexp"
	"strings"

	"github.com/fatih/color"
	"github.com/mattn/go-runewidth"
)

// The palette: one accent, two greys, and red for YouTube. Exported so the
// app colors its own lines (status, hints) the same way.
var (
	Accent  = color.New(color.FgCyan)
	AccentB = color.New(color.FgCyan, color.Bold)
	Bold    = color.New(color.Bold)
	Muted   = color.New(color.FgHiBlack)
	Dim     = color.New(color.FgHiBlack, color.Faint)
	Warn    = color.New(color.FgYellow)
	Red     = color.New(color.FgRed)
	RedB    = color.New(color.FgRed, color.Bold)
)

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// Width is the number of columns s takes, ignoring color escapes.
func Width(s string) int {
	w := 0
	var prev rune
	for _, r := range ansi.ReplaceAllString(s, "") {
		w += cellWidth(prev, r)
		prev = r
	}
	return w
}

// cellWidth is the columns rune r takes after prev. Terminals draw a
// narrow emoji followed by U+FE0F (emoji presentation) two columns wide.
func cellWidth(prev, r rune) int {
	if r == 0xFE0F {
		if runewidth.RuneWidth(prev) == 1 {
			return 1
		}
		return 0
	}
	return runewidth.RuneWidth(r)
}

// Truncate cuts s (which may hold color escapes) to w columns, ending with
// "…" when it was cut, and resets colors at the end.
func Truncate(s string, w int) string {
	if Width(s) <= w {
		return s
	}
	if w <= 0 {
		return ""
	}
	var b strings.Builder
	used := 0
	var prev rune
	for len(s) > 0 {
		if loc := ansi.FindStringIndex(s); loc != nil && loc[0] == 0 {
			b.WriteString(s[:loc[1]])
			s = s[loc[1]:]
			continue
		}
		r := []rune(s)[0]
		rw := cellWidth(prev, r)
		if used+rw > w-1 {
			break
		}
		b.WriteRune(r)
		used += rw
		prev = r
		s = s[len(string(r)):]
	}
	b.WriteString("…")
	if !color.NoColor {
		b.WriteString("\x1b[0m")
	}
	return b.String()
}

// Pad fills s with spaces to w columns (cutting it when longer).
func Pad(s string, w int) string {
	s = Truncate(s, w)
	if n := w - Width(s); n > 0 {
		s += strings.Repeat(" ", n)
	}
	return s
}

// Bar is a progress bar of w cells, filled to fraction f (0-1).
func Bar(f float64, w int) string {
	f = max(0, min(1, f))
	n := int(f*float64(w) + 0.5)
	return Accent.Sprint(strings.Repeat("━", n)) + Dim.Sprint(strings.Repeat("─", w-n))
}

func runesWidth(r []rune) int { return Width(string(r)) }

var sgr = regexp.MustCompile(`^\x1b\[[0-9;]*m`)

// Wrap breaks s (which may hold color escapes) into lines of at most w
// columns, at spaces when it can. Colors carry over to the next line.
func Wrap(s string, w int) []string {
	if Width(s) <= w {
		return []string{s}
	}
	type cell struct {
		esc string // escapes before the rune
		r   rune
		w   int
	}
	var cells []cell
	esc := ""
	for len(s) > 0 {
		if loc := ansi.FindStringIndex(s); loc != nil && loc[0] == 0 {
			esc += s[:loc[1]]
			s = s[loc[1]:]
			continue
		}
		r := []rune(s)[0]
		var prev rune
		if len(cells) > 0 {
			prev = cells[len(cells)-1].r
		}
		cells = append(cells, cell{esc, r, cellWidth(prev, r)})
		esc = ""
		s = s[len(string(r)):]
	}
	var out []string
	active := "" // the color escapes in effect at the start of a line
	for len(cells) > 0 {
		used, cut, lastSpace := 0, 0, -1
		for cut < len(cells) && used+cells[cut].w <= w {
			if cells[cut].r == ' ' {
				lastSpace = cut
			}
			used += cells[cut].w
			cut++
		}
		next := cut
		if cut < len(cells) && lastSpace > 0 {
			cut, next = lastSpace, lastSpace+1
		}
		// The next line does not start with the spaces we broke at.
		for next < len(cells) && cells[next].r == ' ' && cells[next].esc == "" {
			next++
		}
		var b strings.Builder
		b.WriteString(active)
		for _, c := range cells[:cut] {
			b.WriteString(c.esc)
			if c.esc != "" {
				if strings.HasSuffix(c.esc, "[0m") {
					active = ""
				} else if sgr.MatchString(c.esc) {
					active += c.esc
				}
			}
			b.WriteRune(c.r)
		}
		for _, c := range cells[cut:min(next, len(cells))] { // the space we broke at
			if c.esc != "" && sgr.MatchString(c.esc) {
				active += c.esc
			}
		}
		if active != "" && !color.NoColor {
			b.WriteString("\x1b[0m")
		}
		out = append(out, b.String())
		cells = cells[next:]
	}
	return out
}
