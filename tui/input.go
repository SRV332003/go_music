package tui

import (
	"os"
	"strings"
	"unicode"
)

// ---- input handling (UI goroutine) ----

func (u *ui) handle(k key) {
	if k.apc != "" {
		gotAPC(k.apc)
		return
	}
	if k.esc && len(k.seq) > 2 && k.seq[:2] == "[<" {
		u.mouseEvent(k.seq)
		return
	}
	if u.browse != nil && u.handleBrowse(k) {
		return
	}
	empty := len(u.buf) == 0
	edited := false
	switch {
	case k.esc:
		switch k.seq {
		case "": // Esc: close the list, then clear the input
			u.mu.Lock()
			switch {
			case u.pinned != nil:
				u.pinned = nil
				edited = true
			case len(u.buf) > 0 && len(u.rows) > 0 && !u.hidden:
				u.hidden = true
			default:
				u.buf, u.pos = nil, 0
				edited = true
			}
			u.mu.Unlock()
		case "[A", "OA":
			if empty {
				u.cfg.Key(KeyUp)
				u.refreshStatus()
				return
			}
			u.moveSel(-1)
		case "[B", "OB":
			if empty {
				u.cfg.Key(KeyDown)
				u.refreshStatus()
				return
			}
			u.moveSel(1)
		case "[D", "OD":
			if empty {
				u.cfg.Key(KeyLeft)
				u.refreshStatus()
				return
			}
			u.setPos(u.pos - 1)
		case "[C", "OC", "[F", "OF", "[4~", "[8~":
			if empty && (k.seq == "[C" || k.seq == "OC") {
				u.cfg.Key(KeyRight)
				u.refreshStatus()
				return
			}
			if u.pos == len(u.buf) {
				edited = u.acceptGhost()
			} else if k.seq == "[C" || k.seq == "OC" {
				u.setPos(u.pos + 1)
			} else {
				u.setPos(len(u.buf))
			}
		case "[1;2D", "[d": // Shift+Left / Shift+Right (xterm / rxvt)
			u.cfg.Key(KeyShiftLeft)
			return
		case "[1;2C", "[c":
			u.cfg.Key(KeyShiftRight)
			return
		case "[H", "OH", "[1~", "[7~":
			u.setPos(0)
		case "[5~": // PgUp / PgDn scroll the output, with Alt the logs
			u.scrollBy(1, false)
			return
		case "[6~":
			u.scrollBy(-1, false)
			return
		case "[5;3~", "[5;5~":
			u.scrollBy(1, true)
			return
		case "[6;3~", "[6;5~":
			u.scrollBy(-1, true)
			return
		case "[3~":
			edited = u.edit(func() { u.deleteAt() })
		case "[Z": // Shift+Tab
			u.moveSel(-1)
		case "\r", "\n": // Alt+Enter (Option+Enter on a Mac set to use Option as Meta): as Ctrl+Q
			u.enterAlt()
			return
		case "b":
			u.setPos(u.wordStart())
		case "f":
			u.setPos(u.wordEnd())
		}
	case k.ctrl != 0:
		switch k.ctrl {
		case '\r', '\n':
			u.enter()
			return
		case 0x03: // Ctrl+C: clear the input, cancel a task, or quit
			if !empty {
				edited = u.edit(func() { u.buf, u.pos, u.pinned = nil, 0, nil })
				break
			}
			if u.cancelTask() {
				return
			}
			u.cfg.Quit()
			return
		case 0x04: // Ctrl+D
			if empty {
				u.cfg.Quit()
				return
			}
			edited = u.edit(func() { u.deleteAt() })
		case '\t':
			edited = u.complete()
		case 0x7f, 0x08:
			edited = u.edit(func() {
				if u.pos > 0 {
					u.buf = append(u.buf[:u.pos-1], u.buf[u.pos:]...)
					u.pos--
				}
			})
		case 0x17: // Ctrl+W
			edited = u.edit(func() {
				s := u.wordStart()
				u.buf = append(u.buf[:s], u.buf[u.pos:]...)
				u.pos = s
			})
		case 0x15: // Ctrl+U
			edited = u.edit(func() { u.buf, u.pos = append([]rune{}, u.buf[u.pos:]...), 0 })
		case 0x0b: // Ctrl+K
			edited = u.edit(func() { u.buf = u.buf[:u.pos] })
		case 0x01:
			u.setPos(0)
		case 0x05:
			if u.pos == len(u.buf) {
				edited = u.acceptGhost()
			} else {
				u.setPos(len(u.buf))
			}
		case 0x02:
			u.setPos(u.pos - 1)
		case 0x06:
			u.setPos(u.pos + 1)
		case 0x11: // Ctrl+Q: the selected row's other action (queue a song)
			u.enterAlt()
			return
		case 0x10: // Ctrl+P
			edited = u.historyMove(-1)
		case 0x0e: // Ctrl+N
			edited = u.historyMove(1)
		case 0x0c: // Ctrl+L: paint the screen again
			u.mu.Lock()
			u.invalidate()
			if u.active {
				os.Stdout.WriteString("\x1b[2J")
			}
			u.redrawLocked()
			u.mu.Unlock()
			return
		}
	default:
		if k.r == ' ' && empty {
			u.cfg.Key(KeySpace)
			u.refreshStatus()
			return
		}
		if !unicode.IsPrint(k.r) {
			return
		}
		edited = u.edit(func() {
			u.buf = append(u.buf[:u.pos], append([]rune{k.r}, u.buf[u.pos:]...)...)
			u.pos++
		})
	}
	if edited {
		u.refresh()
		return
	}
	u.redraw()
}

// edit applies fn to the input under the lock; it reports true.
func (u *ui) edit(fn func()) bool {
	u.mu.Lock()
	fn()
	u.mu.Unlock()
	return true
}

func (u *ui) setPos(p int) {
	u.mu.Lock()
	u.pos = max(0, min(len(u.buf), p))
	u.mu.Unlock()
}

func (u *ui) deleteAt() {
	if u.pos < len(u.buf) {
		u.buf = append(u.buf[:u.pos], u.buf[u.pos+1:]...)
	}
}

func (u *ui) wordStart() int {
	i := u.pos
	for i > 0 && u.buf[i-1] == ' ' {
		i--
	}
	for i > 0 && u.buf[i-1] != ' ' {
		i--
	}
	return i
}

func (u *ui) wordEnd() int {
	i := u.pos
	for i < len(u.buf) && u.buf[i] == ' ' {
		i++
	}
	for i < len(u.buf) && u.buf[i] != ' ' {
		i++
	}
	return i
}

func (u *ui) visibleRows() []Row {
	if u.hidden || u.busy != nil || u.browse != nil {
		return nil
	}
	return u.rows
}

func (u *ui) moveSel(d int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	rows := u.visibleRows()
	if len(rows) == 0 {
		return
	}
	u.sel = (u.sel + d + len(rows)) % len(rows)
	if u.sel < u.top {
		u.top = u.sel
	}
	limit := maxRows // the rows the list showed last (fewer on a short screen)
	if u.rowLimit > 0 {
		limit = u.rowLimit
	}
	if u.sel >= u.top+limit {
		u.top = u.sel - limit + 1
	}
}

// ghost is what the selected row adds after the input, or "".
func (u *ui) ghost() string {
	rows := u.visibleRows()
	if len(rows) == 0 || u.pos != len(u.buf) {
		return ""
	}
	line := []rune(rows[u.sel].Line)
	if len(line) <= len(u.buf) || !strings.EqualFold(string(line[:len(u.buf)]), string(u.buf)) {
		return ""
	}
	return string(line[len(u.buf):])
}

func (u *ui) acceptGhost() bool {
	if u.ghost() == "" {
		return false
	}
	return u.edit(func() {
		u.buf = []rune(u.rows[u.sel].Line)
		u.pos = len(u.buf)
	})
}

// complete puts the selected row's Line in the input (Tab).
func (u *ui) complete() bool {
	rows := u.visibleRows()
	if len(rows) == 0 || rows[u.sel].Line == "" {
		return false
	}
	line := rows[u.sel].Line
	return u.edit(func() { u.buf, u.pos = []rune(line), len([]rune(line)) })
}

func (u *ui) historyMove(d int) bool {
	i := u.histIdx + d
	if i < 0 || i > len(u.history) {
		return false
	}
	if u.histIdx == len(u.history) {
		u.draft = string(u.buf)
	}
	u.histIdx = i
	line := u.draft
	if i < len(u.history) {
		line = u.history[i]
	}
	return u.edit(func() { u.buf, u.pos = []rune(line), len([]rune(line)) })
}

func (u *ui) cancelTask() bool {
	u.mu.Lock()
	var cancel func()
	if n := len(u.jobs); n > 0 {
		cancel = u.jobs[n-1].cancel
	} else if u.busy != nil {
		cancel = u.busy.cancel
	}
	u.mu.Unlock()
	if cancel == nil {
		return false
	}
	cancel()
	return true
}

// enter runs the selected row, or the input as typed when there is none.
func (u *ui) enter() {
	typed := strings.TrimSpace(string(u.buf))
	run, echo := typed, typed
	if rows := u.visibleRows(); len(rows) > 0 {
		r := rows[u.sel]
		if r.NeedsMore {
			u.edit(func() { u.buf, u.pos = []rune(r.Line), len([]rune(r.Line)) })
			u.refresh()
			return
		}
		run = r.Run
		if run == "" {
			run = r.Line
		}
		echo = r.Echo
		if echo == "" {
			echo = run
		}
	}
	if run == "" {
		return
	}
	if typed != "" && (len(u.history) == 0 || u.history[len(u.history)-1] != typed) {
		u.history = append(u.history, typed)
		if len(u.history) > maxHistory {
			u.history = u.history[1:]
		}
	}
	u.histIdx = len(u.history)
	u.edit(func() { u.buf, u.pos, u.pinned = nil, 0, nil })
	u.refresh()
	u.runLine(run, echo)
}

// enterAlt runs the selected row's Alt action (Ctrl+Q or Alt+Enter), keeping the
// input and the list, so several songs can be queued in a row.
func (u *ui) enterAlt() {
	rows := u.visibleRows()
	if len(rows) == 0 || rows[u.sel].Alt == "" {
		return
	}
	r := rows[u.sel]
	echo := r.AltEcho
	if echo == "" {
		echo = r.Alt
	}
	u.runLine(r.Alt, echo)
	u.refresh()
}

// runLine prints "› echo" (a line the command may take over with TakeEcho)
// and submits run.
func (u *ui) runLine(run, echo string) {
	flushPartial()
	u.echo = AddLine(Accent.Sprint("› ") + Muted.Sprint(echo))
	u.cfg.Submit(run)
	u.echo = nil
	flushPartial()
	u.refreshStatus()
}

// refresh asks the app for the suggestions of the current input (or the
// browser's rows) and redraws.
func (u *ui) refresh() { u.refreshRows(false) }

// refreshRows is refresh; with keep (rows that changed without a key, see
// Refresh) the selected row stays selected and a list hidden with Esc stays
// hidden.
func (u *ui) refreshRows(keep bool) {
	input := string(u.buf)
	if b := u.browse; b != nil {
		rows := b.cfg.Items(input)
		u.mu.Lock()
		b.rows, b.sel, b.top = rows, 0, 0
		u.rows, u.hint, u.sel, u.top = nil, "", 0, 0
		u.redrawLocked()
		u.mu.Unlock()
		return
	}
	var rows []Row
	var hint string
	if u.pinned != nil && input == u.pinnedInput {
		rows = u.pinned
	} else {
		rows, hint = u.cfg.Complete(input)
	}
	u.mu.Lock()
	if u.pinned != nil && input != u.pinnedInput {
		u.pinned = nil
	}
	if keep {
		sel := 0
		if u.sel < len(u.rows) {
			cur := u.rows[u.sel]
			for i, r := range rows {
				if r.Run == cur.Run && r.Line == cur.Line {
					sel = i
					break
				}
			}
		}
		limit := maxRows
		if u.rowLimit > 0 {
			limit = u.rowLimit
		}
		top := min(u.top, sel)
		if sel >= top+limit {
			top = sel - limit + 1
		}
		u.rows, u.hint, u.sel, u.top = rows, hint, sel, top
	} else {
		u.rows, u.hint, u.sel, u.top, u.hidden = rows, hint, 0, 0, false
	}
	u.redrawLocked()
	u.mu.Unlock()
}

// Refresh asks Config.Complete again for the current input, keeping the
// selected row, for suggestions that arrive after the key that asked for
// them (YouTube's, from the network). Safe from any goroutine.
func Refresh() {
	Post(func() {
		if u.plain || u.browse != nil {
			return
		}
		u.refreshRows(true)
	})
}
