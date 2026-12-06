package tui

import (
	"strings"
	"time"
)

// frame returns the frame's lines (each at most w columns), the line with
// the cursor and the cursor's column.
func (u *ui) frame(w int) (lines []string, cursorLine, col int) {
	for _, j := range u.jobs {
		lines = append(lines, Truncate(j.label+"  "+j.progress+Dim.Sprint("   ctrl+c cancels"), w))
	}
	lines = append(lines, Truncate(u.status, w))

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
		content += Dim.Sprint(Truncate(" "+u.cfg.Prompt, textW))
	} else {
		shown := u.buf[start:end]
		content += string(shown)
		if g := u.ghost(); g != "" && start == 0 && end == len(u.buf) {
			content += Dim.Sprint(Truncate(g, textW-runesWidth(shown)-1))
		}
	}
	lines = append(lines, border.Sprint("╭"+strings.Repeat("─", w-2)+"╮"))
	cursorLine = len(lines)
	lines = append(lines, border.Sprint("│")+" "+Pad(content, inner)+" "+border.Sprint("│"))
	lines = append(lines, border.Sprint("╰"+strings.Repeat("─", w-2)+"╯"))
	col = 4 + runesWidth(u.buf[start:u.pos])

	// Under the box: a spinner, the suggestions or a hint.
	rows := u.visibleRows()
	switch {
	case u.busy != nil:
		el := time.Since(u.busy.start).Seconds()
		lines = append(lines, Truncate(Accent.Sprint(spinner[u.spin%len(spinner)])+" "+Muted.Sprint(u.busy.label)+Dim.Sprintf(" %.1fs", el), w))
	case len(rows) > 0:
		top := min(u.top, max(0, len(rows)-maxRows))
		shown := rows[top:min(len(rows), top+maxRows)]
		nameW := 10
		for _, r := range shown {
			nameW = max(nameW, Width(r.Name)+3)
		}
		if w >= 80 {
			nameW = min(nameW, w/3)
		} else { // narrow (phone): names matter more than descriptions
			nameW = min(nameW, w*3/5)
		}
		for i, r := range shown {
			sel := top+i == u.sel
			// Names are cut one column short, so a space always follows.
			nm := Truncate(r.Name, nameW-1)
			marker, name, desc := "  ", nm, Muted.Sprint(r.Desc)
			switch {
			case sel && r.Red:
				marker, name, desc = AccentB.Sprint("❯ "), RedB.Sprint(nm), r.Desc
			case sel:
				marker, name, desc = AccentB.Sprint("❯ "), AccentB.Sprint(nm), r.Desc
			case r.Red:
				name = Red.Sprint(nm)
			}
			meta := Dim.Sprint(r.Meta)
			descW := w - 2 - nameW - Width(r.Meta) - 1
			line := marker + Pad(name, nameW) + Pad(desc, max(0, descW)) + " " + meta
			lines = append(lines, Truncate(line, w))
		}
		if hiddenN := len(rows) - len(shown); hiddenN > 0 {
			lines = append(lines, Dim.Sprintf("  … %d more  ↑/↓", hiddenN))
		}
	case len(u.buf) > 0 && u.hint != "":
		lines = append(lines, Truncate(Dim.Sprint(u.hint), w))
	case len(u.buf) == 0:
		lines = append(lines, Truncate(u.cfg.Hint, w))
	default:
		lines = append(lines, "")
	}
	return lines, cursorLine, col
}
