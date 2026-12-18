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

// geometry is where the boxes go. Widths and heights include the borders.
// sideW is 0 when the right side is not shown. When sideW > 0 there are two
// stacked boxes in the right column: an output box (height outH) on top and a
// logs box (height h - outH) below.
type geometry struct {
	x, y, mainW, h int
	sideW, outH    int // right column width and output box height; 0 when hidden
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
	if showLogs && total >= SideMinTotal && g.h >= 2*SideMinHeight {
		g.sideW = total * SidePercent / 100
		g.mainW = total - g.sideW - 1
		g.outH = (g.h + 1) / 2 // output gets the larger half on odd heights
	}
	group := g.mainW
	if g.sideW > 0 {
		group += 1 + g.sideW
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

func (u *ui) logsContentWidth() int { return max(10, u.geometry().sideW-4) }

// outContentWidth is the content width of the output box: the right column
// when it is shown, the main box otherwise.
func (u *ui) outContentWidth() int {
	g := u.geometry()
	if g.sideW > 0 {
		return max(10, g.sideW-4)
	}
	return max(10, g.mainW-4)
}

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
		var parts []string
		if strings.Contains(lines[i], Sep) {
			parts = []string{splitRow(lines[i], w)}
		} else {
			parts = Wrap(expandTabs(lines[i]), w)
		}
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

// splitRow lays out a line holding Sep in one row of w columns: the part
// before Sep on the left (cut short when needed), the part after it at the
// right edge (dropped when there is no room for both).
func splitRow(line string, w int) string {
	left, right, _ := strings.Cut(line, Sep)
	right = strings.ReplaceAll(right, Sep, " ")
	rw := Width(right)
	if rw == 0 || rw+12 > w {
		return Truncate(left, w)
	}
	left = Truncate(left, w-rw-2)
	return left + strings.Repeat(" ", w-Width(left)-rw) + right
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

	// The main box: the panel, output, a blank line, then the status, input
	// and list, which frame fits into the box (the input box always shows).
	bottom, cursorLine, col := u.frame(cw, inner)
	blank := 0 // a blank row between the output and the status line
	if inner > len(bottom) {
		blank = 1
	}
	var panel []string
	if u.browse == nil && len(u.panel) > 0 {
		// The panel was made for the room at the last tick; the list may
		// have grown since, so it gives way (top rows kept).
		room := inner - len(bottom) - blank - minHist - 1
		if room >= 3 {
			panel = u.panel[:min(len(u.panel), room)]
		}
	}
	panelRows := 0
	if len(panel) > 0 {
		panelRows = len(panel) + 1 // and a blank row under it
	}
	hist := inner - len(bottom) - blank - panelRows
	u.histRows = hist
	main := make([]string, 0, g.h)
	note := ""
	h := hitMap{mainX0: g.x + 2, mainX1: g.x + 2 + cw, statusY: -1}

	widthNote := "" // while the width changes or is previewed
	if u.previewPct != 0 || !u.widthNoteUntil.IsZero() {
		widthNote = Muted.Sprintf("width %d%%", u.shownWidth())
		if u.shownWidth() < widthFloor(sz.w) {
			widthNote = Muted.Sprintf("width %d cols (min)", g.mainW+g.sideW)
		} else if u.shownWidth() == widthFloor(sz.w) && u.shownWidth() > MinWidth {
			widthNote += Muted.Sprint(" (min)")
		}
	} else if u.logAlert && !u.showLogs {
		widthNote = Red.Sprint("●") + Muted.Sprint(" logs · /logs")
	}
	title := ""
	if u.cfg.Title != "" {
		title = AccentB.Sprint(u.cfg.Title)
	}
	main = append(main, border("", "", g.mainW, true, title, widthNote))
	if len(panel) > 0 {
		h.panelY0, h.panelN = g.y+1, len(panel)
		for _, l := range panel {
			main = append(main, boxRow(l, g.mainW))
		}
		main = append(main, boxRow("", g.mainW))
	}
	if b := u.browse; b != nil {
		rows, y0 := u.browseRows(b, cw, hist)
		h.browseY0, h.browseN, h.browseTop = g.y+1+panelRows+y0, b.limit, b.top
		for _, l := range rows {
			main = append(main, boxRow(l, g.mainW))
		}
	} else {
		out, used, more := tail(u.out, cw, hist, u.scroll)
		u.scroll = used
		if u.scroll > 0 {
			note = Muted.Sprintf("↓ %d newer · pgdn", u.scroll)
		} else if more {
			note = Dim.Sprint("pgup ↑")
		}
		for _, l := range out {
			main = append(main, boxRow(l, g.mainW))
		}
	}
	if u.flash != "" {
		note = Accent.Sprint(u.flash)
	}
	if blank == 1 {
		main = append(main, boxRow("", g.mainW))
	}
	bottomY := len(main) // index of the first bottom line in main
	for _, l := range bottom {
		main = append(main, boxRow(l, g.mainW))
	}
	for len(main) < g.h-1 {
		main = append(main, boxRow("", g.mainW))
	}
	main = append(main, border("", "", g.mainW, false, "", note))
	if u.statusAt >= 0 {
		h.statusY = g.y + bottomY + u.statusAt
	}
	if u.listN > 0 {
		h.listY0, h.listN, h.listTop = g.y+bottomY+u.listAt, u.listN, u.listTop
	}

	// The song's color in place of the accent (not in the logs box).
	if r := tinter(); r != nil {
		for i := range main {
			main[i] = r.Replace(main[i])
		}
	}

	// The right column: output box (top) and logs box (bottom), stacked.
	var side []string
	if g.sideW > 0 {
		sw := g.sideW - 4

		// Logs box (top).
		logsInner := g.outH - 2
		logRows, logUsed, logMore := tail(u.logs, sw, logsInner, u.logScroll)
		u.logScroll = logUsed
		logNote := ""
		if u.logScroll > 0 {
			logNote = Muted.Sprintf("↓ %d newer", u.logScroll)
		} else if logMore {
			logNote = Dim.Sprint("alt+pgup ↑")
			if u.mouse {
				logNote = Dim.Sprint("scroll ↑")
			}
		}
		side = append(side, border("", "", g.sideW, true, Muted.Sprint("logs"), ""))
		for _, l := range logRows {
			side = append(side, boxRow(l, g.sideW))
		}
		for len(side) < g.outH-1 {
			side = append(side, boxRow("", g.sideW))
		}
		side = append(side, border("", "", g.sideW, false, "", logNote))

		// Song list box (bottom).
		songsH := g.h - g.outH
		songInner := songsH - 2
		songs := u.songList
		total := len(songs)
		if u.songScroll > max(0, total-songInner) {
			u.songScroll = max(0, total-songInner)
		}
		start, end := u.songScroll, min(u.songScroll+songInner, total)
		hoverIdx := -1
		if u.hoverSong >= start && u.hoverSong < end {
			hoverIdx = u.hoverSong - start
		}
		drawn := drawRows(songs[start:end], hoverIdx, sw)
		songNote := ""
		if u.songScroll > 0 {
			songNote = Muted.Sprintf("↑ %d newer · scroll", u.songScroll)
		} else if total > songInner {
			songNote = Dim.Sprint("scroll ↓")
		}
		side = append(side, border("", "", g.sideW, true, Muted.Sprint("songs"), ""))
		for _, l := range drawn {
			side = append(side, boxRow(l, g.sideW))
		}
		for len(side) < g.h-1 {
			side = append(side, boxRow("", g.sideW))
		}
		side = append(side, border("", "", g.sideW, false, "", songNote))

		h.logsX0, h.logsX1 = g.x+g.mainW+1, g.x+g.mainW+1+g.sideW
		h.sideLogsY0 = g.y + g.outH
		h.songY0, h.songN, h.songTop = g.y+g.outH+1, end-start, start

		// Apply the song's tint color to the song list box rows (not logs).
		if r := tinter(); r != nil {
			for i := g.outH; i < len(side); i++ {
				side[i] = r.Replace(side[i])
			}
		}
	}
	u.hit = h

	// The screen's rows, then only the ones that changed go out.
	screen := make([]string, sz.h)
	pad := strings.Repeat(" ", g.x)
	for y := range screen {
		if r := y - g.y; r >= 0 && r < len(main) {
			screen[y] = pad + main[r]
			if g.sideW > 0 && r < len(side) {
				screen[y] += " " + side[r]
			}
		}
	}
	// The cursor, in the input box.
	cy := g.y + bottomY + cursorLine
	u.present(sz, screen, cursor{y: cy, x: g.x + 2 + col, show: true})
}

// browseRows draws the browser in n rows of w columns: a header, then the
// rows around the selection. It returns the lines and the index of the
// first list row among them.
func (u *ui) browseRows(b *browser, w, n int) ([]string, int) {
	var lines []string
	k := max(0, n-2) // the header and a blank row
	if n >= 1 {
		count := Muted.Sprintf("  %d", len(b.rows))
		lines = append(lines, Truncate(AccentB.Sprint(b.cfg.Title)+count, w))
	}
	if n >= 2 {
		lines = append(lines, "")
	}
	if len(b.rows) == 0 {
		if k > 0 {
			msg := "nothing matches"
			if b.cfg.Empty != "" && len(u.buf) == 0 {
				msg = b.cfg.Empty
			}
			for _, l := range Wrap(msg, max(1, w-2)) {
				lines = append(lines, Muted.Sprint("  "+l))
			}
		}
		b.limit = 0
	} else {
		k = min(k, len(b.rows))
		if b.sel < b.top {
			b.top = b.sel
		}
		if b.sel >= b.top+k {
			b.top = b.sel - k + 1
		}
		b.top = max(0, min(b.top, len(b.rows)-k))
		b.limit = k
		lines = append(lines, drawRows(b.rows[b.top:b.top+k], b.sel-b.top, w)...)
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	return lines[:n], min(2, n)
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
	if full {
		u.picDirty = true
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
