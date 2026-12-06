package tui

import (
	"fmt"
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

func (u *ui) geometry() geometry {
	sz := termSize()
	if sz.w < 40 || sz.h < 12 { // too small for margins: use it all
		return geometry{x: 0, y: 0, mainW: sz.w, h: sz.h}
	}
	var g geometry
	if u.phone && sz.w >= PhoneWidth+2 {
		g.mainW = PhoneWidth
		g.h = min(PhoneHeight, sz.h-2)
		if u.showLogs && sz.w >= PhoneWidth+1+30+2 {
			g.logsW = min(LogsWidth, sz.w-PhoneWidth-3)
		}
	} else {
		total := sz.w * FullPercent / 100
		g.h = sz.h - 2
		g.mainW = total
		if u.showLogs && total >= 90 {
			g.logsW = total * LogsPercent / 100
			g.mainW = total - g.logsW - 1
		}
	}
	group := g.mainW
	if g.logsW > 0 {
		group += 1 + g.logsW
	}
	g.x = (sz.w - group) / 2
	g.y = (sz.h - g.h) / 2
	return g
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
	g := u.geometry()
	cw := g.mainW - 4
	inner := g.h - 2

	// The main box: output, a blank line, then the status, input and list.
	bottom, cursorLine, col := u.frame(cw)
	if cut := len(bottom) - inner; cut > 0 {
		bottom = bottom[cut:]
		cursorLine = max(0, cursorLine-cut)
	}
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
	main = append(main, border("", "", g.mainW, true, AccentB.Sprint(u.cfg.Title), ""))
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

	// The screen, one positioned line at a time.
	var b strings.Builder
	b.WriteString("\x1b[?2026h\x1b[?25l") // synchronized update; hide the cursor
	pad := strings.Repeat(" ", g.x)
	for y := 0; y < sz.h; y++ {
		fmt.Fprintf(&b, "\x1b[%d;1H", y+1)
		if r := y - g.y; r >= 0 && r < len(main) {
			b.WriteString(pad + main[r])
			if g.logsW > 0 && r < len(logs) {
				b.WriteString(" " + logs[r])
			}
		}
		b.WriteString("\x1b[K")
	}
	// The cursor, in the input box.
	cy := g.y + 1 + hist + blank + cursorLine
	fmt.Fprintf(&b, "\x1b[%d;%dH\x1b[?25h\x1b[?2026l", cy+1, g.x+2+col+1)
	frame := b.String()
	if frame == u.lastFrame && sz.w == u.lastW && sz.h == u.lastH {
		return
	}
	u.lastFrame, u.lastW, u.lastH = frame, sz.w, sz.h
	os.Stdout.WriteString(frame)
}

func stripANSI(s string) string { return ansi.ReplaceAllString(s, "") }
