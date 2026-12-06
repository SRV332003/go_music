package tui

import (
	"strings"
	"time"
)

// frame returns the frame's lines (each at most w columns, at most avail of
// them), the line with the cursor and the cursor's column. When avail is
// short, lines are kept in this order: the input box (its text line first),
// the status line, one line under the box (the selected row), the job lines
// (newest first), then more rows under the box. So the input box is never
// cut off, and the list shrinks to the room left.
func (u *ui) frame(w, avail int) (lines []string, cursorLine, col int) {
	avail = max(1, avail)
	budget := avail

	// The input box.
	border := Dim
	if len(u.buf) > 0 {
		border = Accent
	}
	inner := w - 4 // between "│ " and " │"
	textW := inner - 2
	start := 0
	for start < u.pos && runesWidth(u.buf[start:u.pos]) > textW-1 {
		start++
	}
	end := start
	for end < len(u.buf) && runesWidth(u.buf[start:end+1]) <= textW-1 {
		end++
	}
	content := AccentB.Sprint("›") + " "
	if len(u.buf) == 0 {
		prompt := u.cfg.Prompt
		if u.browse != nil {
			prompt = "Type to filter"
		}
		content += Dim.Sprint(Truncate(" "+prompt, textW))
	} else {
		shown := u.buf[start:end]
		content += string(shown)
		if g := u.ghost(); g != "" && start == 0 && end == len(u.buf) {
			content += Dim.Sprint(Truncate(g, textW-runesWidth(shown)-1))
		}
	}
	boxTop := border.Sprint("╭" + strings.Repeat("─", w-2) + "╮")
	boxMid := border.Sprint("│") + " " + Pad(content, inner) + " " + border.Sprint("│")
	boxBot := border.Sprint("╰" + strings.Repeat("─", w-2) + "╯")
	box := []string{boxTop, boxMid, boxBot}
	boxCursor := 1
	switch { // a screen too short for the whole box keeps its text line
	case budget == 1:
		box, boxCursor = []string{boxMid}, 0
	case budget == 2:
		box, boxCursor = []string{boxTop, boxMid}, 1
	}
	budget -= len(box)
	col = 4 + runesWidth(u.buf[start:u.pos])

	statusN := min(1, budget)
	if len(u.panel) > 0 && u.browse == nil { // the panel says what is playing
		statusN = 0
	}
	budget -= statusN
	underMin := min(1, budget)
	budget -= underMin
	jobsN := min(len(u.jobs), budget)
	budget -= jobsN
	underN := underMin + budget // lines under the box

	for _, j := range u.jobs[len(u.jobs)-jobsN:] {
		lines = append(lines, Truncate(j.label+"  "+j.progress+Dim.Sprint("   ctrl+c cancels"), w))
	}
	u.statusAt, u.listAt, u.listN = -1, 0, 0
	if statusN == 1 {
		u.statusAt = len(lines)
		lines = append(lines, Truncate(u.status, w))
	}
	cursorLine = len(lines) + boxCursor
	lines = append(lines, box...)
	if underN == 0 {
		return lines, cursorLine, col
	}

	// Under the box: a spinner, the suggestions or a hint.
	rows := u.visibleRows()
	switch {
	case u.busy != nil:
		el := time.Since(u.busy.start).Seconds()
		lines = append(lines, Truncate(Accent.Sprint(spinner[u.spin%len(spinner)])+" "+Muted.Sprint(u.busy.label)+Dim.Sprintf(" %.1fs", el), w))
	case len(rows) > 0:
		// As many rows as fit (at most maxRows), and a "… more" line when
		// some are left out and there is room for it.
		k := min(maxRows, underN, len(rows))
		if len(rows) > k && k >= 2 && k+1 > underN {
			k--
		}
		u.rowLimit = k
		if u.sel < u.top {
			u.top = u.sel
		}
		if u.sel >= u.top+k {
			u.top = u.sel - k + 1
		}
		u.top = max(0, min(u.top, len(rows)-k))
		top := u.top
		shown := rows[top : top+k]
		u.listAt, u.listN, u.listTop = len(lines), len(shown), top
		lines = append(lines, drawRows(shown, u.sel-top, w)...)
		if hiddenN := len(rows) - len(shown); hiddenN > 0 && len(shown) < underN {
			lines = append(lines, Dim.Sprintf("  … %d more  ↑/↓", hiddenN))
		}
	case u.browse != nil:
		lines = append(lines, Truncate(u.browse.cfg.Keys, w))
	case len(u.buf) > 0 && u.hint != "":
		lines = append(lines, Truncate(Dim.Sprint(u.hint), w))
	case len(u.buf) == 0:
		lines = append(lines, Truncate(u.cfg.Hint, w))
	default:
		lines = append(lines, "")
	}
	return lines, cursorLine, col
}

// drawRows draws suggestion rows in w columns: a marker, the name, the
// description and, at the right, the meta. sel is the index (in rows) of
// the selected one, -1 for none.
func drawRows(rows []Row, sel, w int) []string {
	nameW := 10
	for _, r := range rows {
		nameW = max(nameW, Width(r.Name)+3)
	}
	if w >= 80 {
		nameW = min(nameW, w*2/5)
	} else { // narrow: names matter more than descriptions
		nameW = min(nameW, w*3/5)
	}
	lines := make([]string, 0, len(rows))
	for i, r := range rows {
		isSel := i == sel
		// Names are cut one column short, so a space always follows.
		nm := Truncate(r.Name, nameW-1)
		marker, name, desc := "  ", nm, Muted.Sprint(r.Desc)
		switch {
		case isSel && r.Red:
			marker, name, desc = AccentB.Sprint("❯ "), RedB.Sprint(nm), r.Desc
		case isSel:
			marker, name, desc = AccentB.Sprint("❯ "), AccentB.Sprint(nm), r.Desc
		case r.Red:
			name = Red.Sprint(nm)
		}
		meta := Dim.Sprint(r.Meta)
		descW := w - 2 - nameW - Width(r.Meta) - 1
		line := marker + Pad(name, nameW) + Pad(desc, max(0, descW)) + " " + meta
		lines = append(lines, Truncate(line, w))
	}
	return lines
}
