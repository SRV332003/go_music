package tui

// BrowseConfig describes a full list shown in place of the output, filtered
// by what is typed (the library, say).
type BrowseConfig struct {
	Title string
	// Items returns the rows for the filter typed. It runs after every
	// key, outside the UI's lock.
	Items func(filter string) []Row
	Keys  string // key hints under the input box
	Empty string // shown when there are no rows and nothing is typed; "" for "nothing matches"
	Sel   int    // the row selected when the list opens
	// Remove, when set, is what Delete (or Ctrl+X) does to the selected row.
	Remove func(r Row)
	// Move, when set, is what Shift+↑/↓ do to the selected row (d is -1 or
	// 1). It reports whether the row moved; the selection follows it.
	Move func(r Row, d int) bool
}

type browser struct {
	cfg      BrowseConfig
	rows     []Row
	sel, top int
	limit    int // rows the list showed last
}

// Browse opens a list in place of the output: typing filters it, ↑/↓ and
// PgUp/PgDn move, Enter runs the row's Run (and closes the list),
// Ctrl+Q (or Alt+Enter, or a right click) runs its Alt (the list stays),
// Delete/Ctrl+X and Shift+↑/↓ call Remove and Move when set, Esc closes
// it. Call it on the UI goroutine (from Submit).
func Browse(cfg BrowseConfig) {
	if u.plain {
		for _, r := range cfg.Items("") {
			line := r.Name
			if r.Meta != "" {
				line += "  " + r.Meta
			}
			write(line + "\n")
		}
		return
	}
	u.mu.Lock()
	// The list replaces the "› /ls" line: drop it while it is the last.
	if u.echo != nil && u.echo.abs == u.outBase+len(u.out)-1 && u.partial == "" {
		u.out = u.out[:len(u.out)-1]
		u.echo = nil
	}
	u.browse = &browser{cfg: cfg}
	u.buf, u.pos, u.pinned = nil, 0, nil
	u.mu.Unlock()
	u.refresh()
	if cfg.Sel > 0 {
		u.browseMove(cfg.Sel)
	}
}

// Browsing reports whether a list opened with Browse is showing.
func Browsing() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.browse != nil
}

func (u *ui) browseClose() {
	u.mu.Lock()
	u.browse = nil
	u.buf, u.pos = nil, 0
	u.mu.Unlock()
	u.refresh()
}

func (u *ui) browseMove(d int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	b := u.browse
	if b == nil || len(b.rows) == 0 {
		return
	}
	b.sel = max(0, min(len(b.rows)-1, b.sel+d))
	u.redrawLocked()
}

// browseRun runs the selected row: its Alt (alt) or its Run.
func (u *ui) browseRun(alt bool) {
	u.mu.Lock()
	b := u.browse
	if b == nil || b.sel >= len(b.rows) {
		u.mu.Unlock()
		return
	}
	r := b.rows[b.sel]
	u.mu.Unlock()
	run, echo := r.Run, r.Echo
	if alt {
		if r.Alt == "" {
			return
		}
		run, echo = r.Alt, r.AltEcho
		if echo == "" {
			echo = run
		}
		u.runLine(run, echo)
		u.refreshBrowse() // the rows may show what changed (queued)
		return
	}
	if run == "" {
		run = r.Line
	}
	if echo == "" {
		echo = run
	}
	u.browseClose()
	u.runLine(run, echo)
}

// browseEdit removes (d 0) or moves (d ±1) the selected row, with the
// browser's Remove or Move, then shows the rows again.
func (u *ui) browseEdit(d int) {
	u.mu.Lock()
	b := u.browse
	if b == nil || b.sel >= len(b.rows) {
		u.mu.Unlock()
		return
	}
	r := b.rows[b.sel]
	u.mu.Unlock()
	switch {
	case d == 0 && b.cfg.Remove != nil:
		b.cfg.Remove(r)
	case d != 0 && b.cfg.Move != nil:
		if b.cfg.Move(r, d) {
			u.mu.Lock()
			b.sel += d
			u.mu.Unlock()
		}
	default:
		return
	}
	u.refreshBrowse()
}

// refreshBrowse asks for the rows again, keeping the selection.
func (u *ui) refreshBrowse() {
	u.mu.Lock()
	b := u.browse
	input := string(u.buf)
	u.mu.Unlock()
	if b == nil {
		return
	}
	rows := b.cfg.Items(input)
	u.mu.Lock()
	b.rows = rows
	b.sel = max(0, min(b.sel, len(rows)-1))
	u.redrawLocked()
	u.mu.Unlock()
}

// handleBrowse handles the keys the list takes; false lets the key through
// to the input (typing, editing, space to pause...).
func (u *ui) handleBrowse(k key) bool {
	page := 10
	u.mu.Lock()
	if u.browse.limit > 2 {
		page = u.browse.limit - 1
	}
	u.mu.Unlock()
	switch {
	case k.esc && k.seq == "":
		u.browseClose()
	case k.esc && k.seq == "\r", k.ctrl == 0x11: // Alt+Enter or Ctrl+Q
		u.browseRun(true)
	case k.esc && (k.seq == "[A" || k.seq == "OA"):
		u.browseMove(-1)
	case k.esc && (k.seq == "[B" || k.seq == "OB"):
		u.browseMove(1)
	case k.esc && k.seq == "[5~":
		u.browseMove(-page)
	case k.esc && k.seq == "[6~":
		u.browseMove(page)
	case k.esc && k.seq == "[3~" && u.browse.cfg.Remove != nil: // Delete
		u.browseEdit(0)
	case k.ctrl == 0x18 && u.browse.cfg.Remove != nil: // Ctrl+X
		u.browseEdit(0)
	case k.esc && (k.seq == "[1;2A" || k.seq == "[a") && u.browse.cfg.Move != nil: // Shift+Up (xterm / rxvt)
		u.browseEdit(-1)
	case k.esc && (k.seq == "[1;2B" || k.seq == "[b") && u.browse.cfg.Move != nil:
		u.browseEdit(1)
	case k.esc && k.seq == "[Z":
		u.browseMove(-1)
	case k.ctrl == '\t':
		u.browseMove(1)
	case k.ctrl == '\r' || k.ctrl == '\n':
		u.browseRun(false)
	case k.ctrl == 0x03: // Ctrl+C closes the list (a second one quits)
		u.browseClose()
	default:
		return false
	}
	return true
}
