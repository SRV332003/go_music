package tui

import (
	"os"
	"strconv"
	"strings"
)

// SGR mouse reporting: clicks and the wheel, as ESC [ < b ; x ; y M/m.
const (
	mouseOn  = "\x1b[?1000h\x1b[?1003h\x1b[?1006h"
	mouseOff = "\x1b[?1003l\x1b[?1000l\x1b[?1006l"
)

// hitMap is where the last frame drew what a click can act on, in screen
// cells (0-based). A count of 0 means it was not drawn.
type hitMap struct {
	mainX0, mainX1         int // the main box's content columns, [x0, x1)
	logsX0, logsX1         int // the right side column, borders included
	sideLogsY0             int // first row of the songs box in the right column; 0 = no split
	songY0, songN, songTop int // content rows of the song list; songTop is the scroll offset
	panelY0, panelN        int
	statusY                int // -1 when not shown
	listY0, listN, listTop int // suggestion rows, and the index of the first
	browseY0, browseN      int // browser rows, and the index of the first
	browseTop              int
}

// SetMouse turns mouse support on or off: clicks on the progress bar seek,
// a click on a row runs it, the wheel scrolls. While it is on, most
// terminals select text with Shift (or Option on macOS) held.
func SetMouse(on bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.active && on != u.mouse {
		if on {
			os.Stdout.WriteString(mouseOn)
		} else {
			os.Stdout.WriteString(mouseOff)
		}
	}
	u.mouse = on
}

// MouseOn reports whether mouse support is on.
func MouseOn() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.mouse
}

// parseMouse reads an SGR mouse sequence ("[<b;x;yM", without ESC):
// button, 0-based cell, and whether it is a press.
func parseMouse(seq string) (b, x, y int, press, ok bool) {
	if !strings.HasPrefix(seq, "[<") || len(seq) < 4 {
		return
	}
	final := seq[len(seq)-1]
	if final != 'M' && final != 'm' {
		return
	}
	parts := strings.Split(seq[2:len(seq)-1], ";")
	if len(parts) != 3 {
		return
	}
	var err error
	if b, err = strconv.Atoi(parts[0]); err != nil {
		return
	}
	if x, err = strconv.Atoi(parts[1]); err != nil {
		return
	}
	if y, err = strconv.Atoi(parts[2]); err != nil {
		return
	}
	return b, x - 1, y - 1, final == 'M', true
}

// mouse acts on a mouse event (UI goroutine).
func (u *ui) mouseEvent(seq string) {
	b, x, y, press, ok := parseMouse(seq)
	if !ok || !press {
		return
	}
	u.mu.Lock()
	h := u.hit
	u.mu.Unlock()
	inLogs := h.logsX1 > h.logsX0 && x >= h.logsX0 && x < h.logsX1

	if b&32 != 0 { // motion event: update song hover
		newHover := -1
		if inLogs && h.songN > 0 && y >= h.songY0 && y < h.songY0+h.songN {
			i := h.songTop + (y - h.songY0)
			u.mu.Lock()
			if i >= 0 && i < len(u.songList) {
				newHover = i
			}
			u.mu.Unlock()
		}
		u.mu.Lock()
		if newHover != u.hoverSong {
			u.hoverSong = newHover
			u.redrawLocked()
		}
		u.mu.Unlock()
		return
	}
	in := func(y0, n int) bool { return n > 0 && y >= y0 && y < y0+n }
	col := x - h.mainX0
	switch b &^ (4 | 8 | 16) { // without Shift/Alt/Ctrl
	case 64, 65: // the wheel
		d := 3
		if b&1 == 1 {
			d = -3
		}
		switch {
		case inLogs:
			if h.sideLogsY0 > 0 && y >= h.sideLogsY0 {
				u.scrollSong(-d) // the song list starts at the top: wheel up goes back up
			} else {
				u.scrollRows(d, true) // wheel on the logs box (top) scrolls logs
			}
		case u.browse != nil:
			u.browseMove(-d)
		case in(h.listY0, h.listN):
			u.moveSel(-d / 3)
		default:
			u.scrollRows(d, false)
		}
	case 0: // left button
		if inLogs {
			// Click on a song row plays it.
			if h.songN > 0 && y >= h.songY0 && y < h.songY0+h.songN {
				i := h.songTop + (y - h.songY0)
				u.mu.Lock()
				rows := u.songList
				u.mu.Unlock()
				if i >= 0 && i < len(rows) && rows[i].Run != "" {
					u.cfg.Submit(rows[i].Run)
				}
			}
			return
		}
		if x < h.mainX0 || x >= h.mainX1 {
			return
		}
		switch {
		case u.browse != nil && in(h.browseY0, h.browseN):
			u.mu.Lock()
			u.browse.sel = h.browseTop + y - h.browseY0
			u.mu.Unlock()
			u.browseRun(false)
		case in(h.listY0, h.listN):
			i := h.listTop + y - h.listY0
			u.mu.Lock()
			if i < len(u.visibleRows()) {
				u.sel = i
			}
			u.mu.Unlock()
			u.enter()
		case in(h.panelY0, h.panelN) && u.cfg.Click != nil:
			u.cfg.Click(Click{Area: AreaPanel, Row: y - h.panelY0, Col: col, W: h.mainX1 - h.mainX0})
			u.refreshStatus()
		case h.statusY >= 0 && y == h.statusY && u.cfg.Click != nil:
			u.cfg.Click(Click{Area: AreaStatus, Col: col, W: h.mainX1 - h.mainX0})
			u.refreshStatus()
		}
	case 2: // right button: a row's other action (queue the song)
		switch {
		case inLogs && in(h.songY0, h.songN):
			i := h.songTop + (y - h.songY0)
			u.mu.Lock()
			rows := u.songList
			u.mu.Unlock()
			if i >= 0 && i < len(rows) && rows[i].Alt != "" {
				r := rows[i]
				echo := r.AltEcho
				if echo == "" {
					echo = r.Alt
				}
				u.runLine(r.Alt, echo)
			}
		case inLogs || x < h.mainX0 || x >= h.mainX1:
		case u.browse != nil && in(h.browseY0, h.browseN):
			u.mu.Lock()
			u.browse.sel = h.browseTop + y - h.browseY0
			u.mu.Unlock()
			u.browseRun(true)
		case in(h.listY0, h.listN):
			i := h.listTop + y - h.listY0
			u.mu.Lock()
			ok := i < len(u.visibleRows())
			if ok {
				u.sel = i
			}
			u.mu.Unlock()
			if ok {
				u.enterAlt()
			}
		case in(h.panelY0, h.panelN) && u.cfg.Click != nil:
			u.cfg.Click(Click{Area: AreaPanel, Row: y - h.panelY0, Col: col, W: h.mainX1 - h.mainX0, Right: true})
			u.refreshStatus()
		}
	}
}
