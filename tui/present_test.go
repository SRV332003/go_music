package tui

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// rowWrites matches the move to the start of a row that present writes
// before each row it repaints.
var rowWrites = regexp.MustCompile(`\x1b\[(\d+);1H`)

// capture sends what present writes to a buffer for the test's duration.
func capture(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	old := screenOut
	screenOut = &buf
	t.Cleanup(func() { screenOut = old })
	return &buf
}

func screenRows(h int, tag string) []string {
	rows := make([]string, h)
	for i := range rows {
		rows[i] = fmt.Sprintf("row %d %s", i, tag)
	}
	return rows
}

// written lists the rows (1-based) a frame repainted.
func written(out string) []string {
	var ys []string
	for _, m := range rowWrites.FindAllStringSubmatch(out, -1) {
		ys = append(ys, m[1])
	}
	return ys
}

func TestPresentWritesOnlyChangedRows(t *testing.T) {
	buf := capture(t)
	x := &ui{}
	sz := size{80, 10}
	c := cursor{y: 5, x: 3, show: true}

	x.present(sz, screenRows(10, "a"), c)
	if got := written(buf.String()); len(got) != 10 {
		t.Fatalf("first frame: repainted %d rows, want all 10", len(got))
	}

	buf.Reset()
	x.present(sz, screenRows(10, "a"), c)
	if buf.Len() != 0 {
		t.Fatalf("identical frame: wrote %q, want nothing", buf.String())
	}

	buf.Reset()
	rows := screenRows(10, "a")
	rows[7] = "the status changed"
	x.present(sz, rows, c)
	out := buf.String()
	if got := written(out); len(got) != 1 || got[0] != "8" {
		t.Fatalf("one row changed: repainted rows %v, want [8]", got)
	}
	if !strings.Contains(out, "the status changed") || strings.Contains(out, "row 0") {
		t.Fatalf("one row changed: wrote %q", out)
	}
	// The update is synchronized, the cursor hidden while drawing and put
	// back in the input box at the end.
	if !strings.HasPrefix(out, "\x1b[?2026h\x1b[?25l") || !strings.HasSuffix(out, "\x1b[6;4H\x1b[?25h\x1b[?2026l") {
		t.Fatalf("one row changed: want a synchronized update ending at the cursor, got %q", out)
	}
}

func TestPresentCursorOnlyMove(t *testing.T) {
	buf := capture(t)
	x := &ui{}
	sz := size{80, 10}
	x.present(sz, screenRows(10, "a"), cursor{y: 5, x: 3, show: true})
	buf.Reset()
	x.present(sz, screenRows(10, "a"), cursor{y: 5, x: 4, show: true})
	if got := buf.String(); got != "\x1b[6;5H\x1b[?25h" {
		t.Fatalf("cursor moved: wrote %q, want only the cursor move", got)
	}
	buf.Reset()
	x.present(sz, screenRows(10, "a"), cursor{})
	if got := buf.String(); got != "\x1b[?25l" {
		t.Fatalf("cursor hidden: wrote %q, want only the hide", got)
	}
}

func TestPresentRepaintsEverythingWhenNeeded(t *testing.T) {
	buf := capture(t)
	x := &ui{}
	c := cursor{y: 1, x: 1, show: true}
	x.present(size{80, 10}, screenRows(10, "a"), c)

	buf.Reset()
	x.invalidate() // Ctrl+L
	x.present(size{80, 10}, screenRows(10, "a"), c)
	if got := written(buf.String()); len(got) != 10 {
		t.Fatalf("after invalidate: repainted %d rows, want 10", len(got))
	}

	buf.Reset()
	x.present(size{100, 10}, screenRows(10, "a"), c) // wider, same rows
	if got := written(buf.String()); len(got) != 10 {
		t.Fatalf("after a resize: repainted %d rows, want 10", len(got))
	}

	buf.Reset()
	x.present(size{100, 12}, screenRows(12, "a"), c) // taller
	if got := written(buf.String()); len(got) != 12 {
		t.Fatalf("after a resize: repainted %d rows, want 12", len(got))
	}
}

func TestPresentRowsStandAlone(t *testing.T) {
	// A repainted row must not inherit colors from the rows before it, and
	// must clear what was left of the old row.
	buf := capture(t)
	x := &ui{}
	x.present(size{80, 3}, []string{"a", "\x1b[31mred, not closed", "c"}, cursor{})
	if !strings.Contains(buf.String(), "red, not closed\x1b[0m\x1b[K") {
		t.Fatalf("want each row to end with a reset and an erase: %q", buf.String())
	}
}

func TestRedrawWritesOneRowForAStatusChange(t *testing.T) {
	buf := capture(t)
	x := newTestUI(0, 0, 0)
	x.active = true
	for i := 0; i < 100; i++ {
		x.out = append(x.out, fmt.Sprintf("output line %d", i))
	}
	x.status = "▶ song  0:01 / 4:00"
	x.redrawLocked()
	first := buf.Len()

	buf.Reset()
	x.status = "▶ song  0:02 / 4:00"
	x.redrawLocked()
	if got := written(buf.String()); len(got) != 1 {
		t.Fatalf("status tick: repainted %d rows (%v), want 1", len(got), got)
	}
	if buf.Len()*5 > first {
		t.Fatalf("status tick wrote %d bytes, a full frame %d: want far less", buf.Len(), first)
	}
}
