package tui

import (
	"fmt"
	"strings"
	"testing"
)

// newTestUI is a ui with n suggestion rows (row sel selected) and jobs job
// lines, as the input "so" would show them.
func newTestUI(n, sel, jobs int) *ui {
	t := &ui{cfg: Config{Prompt: "Search songs"}, status: "▶ playing"}
	t.buf, t.pos = []rune("so"), 2
	for i := 0; i < n; i++ {
		t.rows = append(t.rows, Row{Name: fmt.Sprintf("song %d", i), Desc: "desc", Meta: "#1", Line: fmt.Sprintf("song %d", i)})
	}
	t.sel = sel
	for i := 0; i < jobs; i++ {
		t.jobs = append(t.jobs, &Job{label: fmt.Sprintf("job %d", i)})
	}
	return t
}

func TestFrameAlwaysKeepsInputBox(t *testing.T) {
	for _, w := range []int{minScreenW - 4, 30, 44, 76} {
		for avail := 1; avail <= 20; avail++ {
			for _, sel := range []int{0, 9, 19} {
				x := newTestUI(20, sel, 2)
				lines, cur, _ := x.frame(w, avail)
				name := fmt.Sprintf("w=%d avail=%d sel=%d", w, avail, sel)
				if len(lines) > avail {
					t.Fatalf("%s: %d lines, want at most %d", name, len(lines), avail)
				}
				for i, l := range lines {
					if Width(l) > w {
						t.Fatalf("%s: line %d is %d columns wide, want at most %d: %q", name, i, Width(l), w, l)
					}
				}
				if cur < 0 || cur >= len(lines) || !strings.Contains(lines[cur], "› so") {
					t.Fatalf("%s: cursor line %d is not the input line: %q", name, cur, lines)
				}
				if avail >= 3 && (!strings.Contains(lines[cur-1], "╭") || !strings.Contains(lines[cur+1], "╰")) {
					t.Fatalf("%s: the input box is not whole: %q", name, lines)
				}
			}
		}
	}
}

func TestFrameKeepsTheMostImportantLines(t *testing.T) {
	// 5 rows: the box (3), the status, one row; the job line has to wait.
	lines, _, _ := newTestUI(20, 0, 1).frame(44, 5)
	got := strings.Join(lines, "\n")
	if !strings.Contains(got, "playing") || !strings.Contains(got, "song 0") || strings.Contains(got, "job 0") {
		t.Fatalf("avail=5: want the status and the selected row, no job line:\n%s", got)
	}
	// One more row: the job line.
	lines, _, _ = newTestUI(20, 0, 1).frame(44, 6)
	if got := strings.Join(lines, "\n"); !strings.Contains(got, "job 0") {
		t.Fatalf("avail=6: want the job line:\n%s", got)
	}
}

func TestFrameShowsTheSelectedRowWhenTheListShrinks(t *testing.T) {
	for avail := 5; avail <= 14; avail++ {
		x := newTestUI(20, 12, 0)
		lines, _, _ := x.frame(44, avail)
		if got := strings.Join(lines, "\n"); !strings.Contains(got, "song 12") {
			t.Fatalf("avail=%d: the selected row is not shown:\n%s", avail, got)
		}
	}
}

func TestFrameFullListWhenThereIsRoom(t *testing.T) {
	lines, _, _ := newTestUI(20, 0, 0).frame(44, 30)
	// status + box (3) + maxRows rows + "… more"
	if want := 1 + 3 + maxRows + 1; len(lines) != want {
		t.Fatalf("got %d lines, want %d:\n%s", len(lines), want, strings.Join(lines, "\n"))
	}
	if !strings.Contains(lines[len(lines)-1], "13 more") {
		t.Fatalf("want a \"… 13 more\" line, got %q", lines[len(lines)-1])
	}
}

func TestBoxColsHonorsTheFloor(t *testing.T) {
	cases := []struct{ w, pct, want int }{
		{200, 20, MinCols}, // 20% of 200 is 40
		{200, 50, 100},
		{100, 20, MinCols}, // 20 columns would be too narrow
		{60, 50, MinCols},
		{30, 80, 30}, // a terminal narrower than MinCols: all of it
		{100, 100, 100},
	}
	for _, c := range cases {
		if got := boxCols(c.w, c.pct); got != c.want {
			t.Errorf("boxCols(%d, %d) = %d, want %d", c.w, c.pct, got, c.want)
		}
	}
}

func TestWidthFloorIsTheSmallestUsefulPercent(t *testing.T) {
	for w := MinCols; w <= 400; w++ {
		lo := widthFloor(w)
		if lo < MinWidth || lo > MaxWidth {
			t.Fatalf("widthFloor(%d) = %d, out of %d-%d", w, lo, MinWidth, MaxWidth)
		}
		if got := boxCols(w, lo); got < MinCols {
			t.Fatalf("w=%d: at the floor %d%% the boxes are %d columns, want at least %d", w, lo, got, MinCols)
		}
		if lo > MinWidth && boxCols(w, lo-1) != MinCols {
			t.Fatalf("w=%d: one below the floor (%d%%) should stay at %d columns, got %d", w, lo-1, MinCols, boxCols(w, lo-1))
		}
	}
}

func TestGeometryFitsTheScreen(t *testing.T) {
	for _, sz := range []size{{40, 12}, {60, 30}, {100, 30}, {250, 60}} {
		for pct := MinWidth; pct <= MaxWidth; pct += 5 {
			for _, logs := range []bool{false, true} {
				g := geometryFor(sz, pct, logs)
				total := g.mainW
				if g.logsW > 0 {
					total += 1 + g.logsW
				}
				if g.x < 0 || g.x+total > sz.w || g.y < 0 || g.y+g.h > sz.h {
					t.Fatalf("%v at %d%% logs=%v: %+v does not fit", sz, pct, logs, g)
				}
				if g.mainW < min(MinCols, sz.w)*(100-LogsPercent)/100-1 {
					t.Fatalf("%v at %d%% logs=%v: main box only %d columns", sz, pct, logs, g.mainW)
				}
			}
		}
	}
}
