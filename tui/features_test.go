package tui

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestCleanRemovesInvisibles(t *testing.T) {
	in := "​ @Talwiinder‍ ­Khayaal⁦x⁩"
	got := Clean(in)
	if got != " @Talwiinder Khayaalx" {
		t.Errorf("Clean = %q", got)
	}
	if s := "plain ｜ text"; Clean(s) != s {
		t.Errorf("Clean changed %q", s)
	}
}

func TestSplitRow(t *testing.T) {
	got := splitRow("left side"+Sep+"right", 30)
	if Width(got) != 30 || !strings.HasPrefix(got, "left side") || !strings.HasSuffix(got, "right") {
		t.Errorf("splitRow = %q (width %d)", got, Width(got))
	}
	// Too narrow for both: the right part goes, the left is cut.
	if got := splitRow(strings.Repeat("x", 40)+Sep+"right", 14); Width(got) > 14 || strings.Contains(got, "right") {
		t.Errorf("narrow splitRow = %q", got)
	}
}

// A Line keeps pointing at its line when older lines are dropped, and
// stops changing anything once it is dropped itself.
func TestLineSurvivesTrimming(t *testing.T) {
	u.mu.Lock()
	out, base, partial, active, plain := u.out, u.outBase, u.partial, u.active, u.plain
	u.out, u.outBase, u.partial, u.active, u.plain = nil, 0, "", true, false
	u.mu.Unlock()
	defer func() {
		u.mu.Lock()
		u.out, u.outBase, u.partial, u.active, u.plain = out, base, partial, active, plain
		u.mu.Unlock()
	}()
	capture(t)
	first := AddLine("first")
	for i := 0; i < maxOut-1; i++ {
		write("filler\n")
	}
	l := AddLine("mine") // pushes "first" out
	l.Set("changed")
	first.Set("ghost")
	u.mu.Lock()
	defer u.mu.Unlock()
	if last := u.out[len(u.out)-1]; last != "changed" {
		t.Errorf("last line = %q", last)
	}
	for _, s := range u.out {
		if s == "ghost" {
			t.Error("a dropped line was changed")
		}
	}
}

func TestParseMouse(t *testing.T) {
	b, x, y, press, ok := parseMouse("[<0;12;5M")
	if !ok || b != 0 || x != 11 || y != 4 || !press {
		t.Errorf("click = %d %d %d %v %v", b, x, y, press, ok)
	}
	if _, _, _, press, ok := parseMouse("[<64;1;1m"); !ok || press {
		t.Errorf("release: press=%v ok=%v", press, ok)
	}
	if _, _, _, _, ok := parseMouse("[A"); ok {
		t.Error("an arrow key read as a mouse event")
	}
	if k, n, ok := parse([]byte("\x1b[<0;3;4M")); !ok || n != 9 || k.seq != "[<0;3;4M" {
		t.Errorf("parse mouse = %+v %d %v", k, n, ok)
	}
	if k, _, ok := parse([]byte("\x1b\r")); !ok || !k.esc || k.seq != "\r" {
		t.Errorf("parse alt+enter = %+v %v", k, ok)
	}
}

func TestLogProblemsRaiseTheAlert(t *testing.T) {
	for line, want := range map[string]bool{
		"00:17:10 Skipping ~/Music/Music: open ~/Music/Music: operation not permitted": true,
		"00:20:25 yt-dlp: search \"haseen\"":                                           false,
		"00:20:25 yt-dlp failed: exit status 1":                                        true,
		"00:20:37 player: HASEEN (48000 Hz, 2 ch) user":                                false,
	} {
		if isProblem(line) != want {
			t.Errorf("isProblem(%q) = %v", line, !want)
		}
	}
	if got := tidyLog(home + "/Music/x.mp3"); home != "" && got != "~/Music/x.mp3" {
		t.Errorf("tidyLog = %q", got)
	}
}

func TestTo256(t *testing.T) {
	for c, want := range map[RGB]int{{0, 0, 0}: 16, {255, 255, 255}: 231, {255, 0, 0}: 196, {128, 128, 128}: 244} {
		if got := c.To256(); got != want {
			t.Errorf("%v.To256() = %d, want %d", c, got, want)
		}
	}
}

// The terminal's answers to the picture query are taken apart from keys.
func TestParseAPC(t *testing.T) {
	in := []byte("\x1b_Gi=7301;OK\x1b\\a")
	k, n, ok := parse(in)
	if !ok || k.apc != "Gi=7301;OK" || n != len(in)-1 {
		t.Fatalf("parse = %+v, %d, %v", k, n, ok)
	}
	if _, _, ok := parse([]byte("\x1b_Gi=7301;O")); ok {
		t.Error("an unfinished answer was taken as a key")
	}
	if k, n, ok := parse([]byte("\x1b_x")); !ok || k.seq != "_" || n != 2 {
		t.Errorf("Alt+_ = %+v, %d, %v", k, n, ok)
	}
	defer gfx.Store(gfxNone)
	gfx.Store(gfxNone)
	gotAPC("Gi=7302;OK")
	if gfx.Load() != gfxDirect {
		t.Error("a direct OK did not turn pictures on")
	}
	gotAPC("Gi=7301;OK")
	if !GraphicsLocal() {
		t.Error("a file OK did not make pictures go by file")
	}
	gotAPC("Gi=7302;OK")
	if !GraphicsLocal() {
		t.Error("a later direct OK took the file way back")
	}
	gfx.Store(gfxNone)
	gotAPC("Gi=7301;ENOENT:no such file")
	if Graphics() {
		t.Error("an error turned pictures on")
	}
}

// drawPicture places the picture over the panel's cells, puts the new one
// up before deleting the old, and deletes it when it goes.
func TestDrawPicture(t *testing.T) {
	defer gfx.Store(gfxNone)
	gfx.Store(gfxDirect)
	var out strings.Builder
	defer func(w io.Writer) { screenOut = w }(screenOut)
	screenOut = &out
	u := &ui{active: true}
	u.hit = hitMap{mainX0: 3, mainX1: 50, panelY0: 2, panelN: 20}
	p := &Picture{Row: 9, Col: 4, Cols: 16, Rows: 5, W: 4, H: 2, Px: make([]byte, 24), ID: 1}
	u.drawPicture(p)
	s := out.String()
	if !strings.Contains(s, "\x1b[12;8H") || !strings.Contains(s, "a=T,f=24,s=4,v=2,i=7311,p=1,c=16,r=5") {
		t.Fatalf("first picture: %q", s)
	}
	out.Reset()
	u.drawPicture(p) // the same: nothing to write
	if out.Len() != 0 {
		t.Errorf("redrew an unchanged picture: %q", out.String())
	}
	p2 := *p
	p2.ID = 2
	u.drawPicture(&p2)
	s = out.String()
	if i, j := strings.Index(s, "i=7312,p=1"), strings.Index(s, "a=d,d=I,i=7311"); i < 0 || j < i {
		t.Errorf("the new picture must go up before the old one is deleted: %q", s)
	}
	out.Reset()
	u.drawPicture(nil)
	if !strings.Contains(out.String(), "a=d,d=I,i=7312") {
		t.Errorf("the picture was not deleted: %q", out.String())
	}
	// A picture that does not fit in the panel drawn is not shown.
	out.Reset()
	p3 := *p
	p3.Row = 18
	u.drawPicture(&p3)
	if out.Len() != 0 {
		t.Errorf("drew a picture past the panel: %q", out.String())
	}
}

// The song list starts at the top, so the wheel scrolls it like a page:
// down shows songs further down, up goes back up (unlike the logs box,
// which starts at the newest line, at the bottom).
func TestWheelScrollsSongList(t *testing.T) {
	u := &ui{}
	u.hit.logsX0, u.hit.logsX1, u.hit.sideLogsY0 = 50, 80, 20
	u.songScroll = 6
	wheel := func(b int) { u.mouseEvent(fmt.Sprintf("[<%d;60;25M", b)) }
	wheel(65) // down
	if u.songScroll != 9 {
		t.Errorf("wheel down: songScroll = %d, want 9", u.songScroll)
	}
	wheel(64) // up
	wheel(64)
	if u.songScroll != 3 {
		t.Errorf("wheel up twice: songScroll = %d, want 3", u.songScroll)
	}
	u.logScroll = 0
	u.mouseEvent("[<64;60;5M") // up on the logs box: back into older logs
	if u.logScroll != 3 {
		t.Errorf("wheel up on logs: logScroll = %d, want 3", u.logScroll)
	}
}
