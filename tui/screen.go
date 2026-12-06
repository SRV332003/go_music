package tui

import (
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

type size struct{ w, h int }

func termSize() size {
	if w, h, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 && h > 0 {
		return size{w, h}
	}
	return size{80, 24}
}

// geometry is where the boxes go. Widths and heights include the borders;
// logsW is 0 when the logs box is not shown.
type geometry struct {
	x, y, mainW, h int
	logsW          int
}

// The smallest screen that holds the layout intact: the main box's borders
// and the whole input box, with room to type. Below it the screen shows only
// a note asking for a bigger terminal.
const (
	minScreenW = 20
	minScreenH = 5
)

func (u *ui) geometry() geometry { return geometryFor(termSize(), u.shownWidth(), u.showLogs) }

// geometryFor places the boxes on a w×h screen for a width percent.
func geometryFor(sz size, pct int, showLogs bool) geometry {
	if sz.w < 40 || sz.h < 12 { // too small for margins: use it all
		return geometry{x: 0, y: 0, mainW: sz.w, h: sz.h}
	}
	var g geometry
	total := boxCols(sz.w, pct)
	g.h = sz.h - 2
	g.mainW = total
	if showLogs && total >= LogsMinTotal {
		g.logsW = total * LogsPercent / 100
		g.mainW = total - g.logsW - 1
	}
	group := g.mainW
	if g.logsW > 0 {
		group += 1 + g.logsW
	}
	g.x = (sz.w - group) / 2
	g.y = (sz.h - g.h) / 2
	return g
}

// boxCols is how many columns the boxes take on a w-column screen at pct:
// pct of w, but never fewer than MinCols (or w, when it is smaller).
func boxCols(w, pct int) int {
	return min(w, max(w*clampWidth(pct)/100, MinCols))
}

// widthFloor is the smallest percent that changes the layout on a w-column
// screen: below it the boxes stay MinCols wide.
func widthFloor(w int) int {
	if w <= 0 {
		return MinWidth
	}
	return max(MinWidth, min(MaxWidth, (MinCols*100+w-1)/w))
}

func (u *ui) mainContentWidth() int { return max(10, u.geometry().mainW-4) }

func (u *ui) logsContentWidth() int { return max(10, u.geometry().logsW-4) }

// tail is the n rows of lines (wrapped to w) that end scroll rows before the
// newest one, top-aligned when there are fewer. It returns the scroll it
// used (clamped to the content) and whether there are rows above.
func tail(lines []string, w, n, scroll int) (rows []string, used int, more bool) {
	if n <= 0 {
		return nil, 0, false
	}
	var rev []string // rows, newest first
	i := len(lines) - 1
	for ; i >= 0 && len(rev) < n+scroll+1; i-- {
		parts := Wrap(expandTabs(lines[i]), w)
		for j := len(parts) - 1; j >= 0; j-- {
			rev = append(rev, parts[j])
		}
	}
	total := len(rev) // rows known so far (all of them when i < 0)
	if i < 0 {
		scroll = min(scroll, max(0, total-n))
	}
	end := min(total, scroll+n)
	for k := end - 1; k >= scroll; k-- {
		rows = append(rows, rev[k])
	}
	more = end < total || i >= 0
	for len(rows) < n {
		rows = append(rows, "")
	}
	return rows, scroll, more
}

// border is a box's top or bottom line, with a title on the left and a
// note on the right.
func border(left, right string, w int, top bool, title, note string) string {
	l, r := "╭", "╮"
	if !top {
		l, r = "╰", "╯"
	}
	s := Dim.Sprint(l + "─")
	used := 2
	if title != "" {
		t := " " + Truncate(title, w-8) + " "
		s += t
		used += Width(t)
	}
	noteS := ""
	if note != "" {
		noteS = " " + note + " "
	}
	dashes := w - used - Width(noteS) - 2
	if dashes < 0 {
		noteS, dashes = "", w-used-1
	}
	return left + s + Dim.Sprint(strings.Repeat("─", max(0, dashes))) + noteS + Dim.Sprint("─"+r) + right
}

func boxRow(content string, w int) string {
	return Dim.Sprint("│") + " " + Pad(content, w-4) + " " + Dim.Sprint("│")
}

func (u *ui) redrawLocked() {
	if !u.active {
		return
	}
	sz := termSize()
	if sz.w < minScreenW || sz.h < minScreenH {
		u.drawTooSmall(sz)
		return
	}
	g := u.geometry()
	cw := g.mainW - 4
	inner := g.h - 2

	// The main box: output, a blank line, then the status, input and list,
	// which frame fits into the box (the input box always shows).
	bottom, cursorLine, col := u.frame(cw, inner)
	blank := 0 // a blank row between the output and the status line
	if inner > len(bottom) {
		blank = 1
	}
	hist := inner - len(bottom) - blank
	u.histRows = hist
	out, used, more := tail(u.out, cw, hist, u.scroll)
	u.scroll = used
	main := make([]string, 0, g.h)
	note := ""
	if u.scroll > 0 {
		note = Muted.Sprintf("↓ %d newer · pgdn", u.scroll)
	} else if more {
		note = Dim.Sprint("pgup ↑")
	}
	widthNote := "" // while the width changes or is previewed
	if u.previewPct != 0 || !u.widthNoteUntil.IsZero() {
		widthNote = Muted.Sprintf("width %d%%", u.shownWidth())
		if u.shownWidth() < widthFloor(sz.w) {
			widthNote = Muted.Sprintf("width %d cols (min)", g.mainW+g.logsW)
		} else if u.shownWidth() == widthFloor(sz.w) && u.shownWidth() > MinWidth {
			widthNote += Muted.Sprint(" (min)")
		}
	}
	main = append(main, border("", "", g.mainW, true, AccentB.Sprint(u.cfg.Title), widthNote))
	for _, l := range out {
		main = append(main, boxRow(l, g.mainW))
	}
	if blank == 1 {
		main = append(main, boxRow("", g.mainW))
	}
	for _, l := range bottom {
		main = append(main, boxRow(l, g.mainW))
	}
	for len(main) < g.h-1 {
		main = append(main, boxRow("", g.mainW))
	}
	main = append(main, border("", "", g.mainW, false, "", note))

	// The logs box.
	var logs []string
	if g.logsW > 0 {
		lw := g.logsW - 4
		rows, lused, lmore := tail(u.logs, lw, inner, u.logScroll)
		u.logScroll = lused
		lnote := ""
		if u.logScroll > 0 {
			lnote = Muted.Sprintf("↓ %d newer", u.logScroll)
		} else if lmore {
			lnote = Dim.Sprint("alt+pgup ↑")
		}
		logs = append(logs, border("", "", g.logsW, true, Muted.Sprint("logs"), ""))
		for _, l := range rows {
			logs = append(logs, boxRow(Dim.Sprint(stripANSI(l)), g.logsW))
		}
		logs = append(logs, border("", "", g.logsW, false, "", lnote))
	}

	// The screen's rows, then only the ones that changed go out.
	screen := make([]string, sz.h)
	pad := strings.Repeat(" ", g.x)
	for y := range screen {
		if r := y - g.y; r >= 0 && r < len(main) {
			screen[y] = pad + main[r]
			if g.logsW > 0 && r < len(logs) {
				screen[y] += " " + logs[r]
			}
		}
	}
	// The cursor, in the input box.
	cy := g.y + 1 + hist + blank + cursorLine
	u.present(sz, screen, cursor{y: cy, x: g.x + 2 + col, show: true})
}

// cursor is where the terminal's cursor goes (0-based), and whether it shows.
type cursor struct {
	y, x int
	show bool
}

// screenOut is where frames are written (a test may swap it).
var screenOut io.Writer = os.Stdout

// present puts rows (one per screen line) on screen, writing only the rows
// that differ from what is there, then the cursor. It repaints every row
// on the first frame, after a resize and after invalidate (Ctrl+L). Each
// row ends with a color reset and an erase to its end, so a row stands
// alone: it does not depend on the rows written before it. Call with u.mu
// held.
func (u *ui) present(sz size, rows []string, c cursor) {
	full := len(u.lastRows) != len(rows) || sz.w != u.lastW || sz.h != u.lastH
	var b strings.Builder
	for y, r := range rows {
		if !full && r == u.lastRows[y] {
			continue
		}
		if b.Len() == 0 {
			b.WriteString("\x1b[?2026h\x1b[?25l") // synchronized update; hide the cursor
		}
		fmt.Fprintf(&b, "\x1b[%d;1H%s\x1b[0m\x1b[K", y+1, r)
	}
	rowsChanged := b.Len() > 0
	if !rowsChanged && c == u.lastCursor {
		return // nothing changed
	}
	if c.show {
		fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[?25h", c.y+1, c.x+1)
	} else if !rowsChanged {
		b.WriteString("\x1b[?25l")
	}
	if rowsChanged {
		b.WriteString("\x1b[?2026l")
	}
	u.lastRows = append(u.lastRows[:0], rows...)
	u.lastW, u.lastH, u.lastCursor = sz.w, sz.h, c
	io.WriteString(screenOut, b.String())
}

// invalidate makes the next frame repaint every row. Call with u.mu held.
func (u *ui) invalidate() { u.lastRows = nil }

func stripANSI(s string) string { return ansi.ReplaceAllString(s, "") }

// drawTooSmall fills a screen too small for the layout with a note.
func (u *ui) drawTooSmall(sz size) {
	rows := make([]string, sz.h)
	msg := []string{"Too small", fmt.Sprintf("need %d×%d", minScreenW, minScreenH)}
	for y := range rows {
		if i := y - (sz.h-len(msg))/2; i >= 0 && i < len(msg) {
			rows[y] = Muted.Sprint(Truncate(msg[i], sz.w))
		}
	}
	u.present(sz, rows, cursor{})
}
