package handler

import (
	"strings"
	"testing"
	"time"

	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/tui"
)

func TestStatusLineKeepsTimeAndBar(t *testing.T) {
	titles := []string{
		"Short",
		"A Very Long Track Name That Goes On Forever (Live at Somewhere, Remastered 2026)",
		"夜に駆ける YOASOBI 夜に駆ける YOASOBI 夜に駆ける YOASOBI",
		"🔥 Fire Song ❤️ love 🔥 Fire Song ❤️ love 🔥 Fire Song ❤️ love",
	}
	for _, title := range titles {
		for _, paused := range []bool{false, true} {
			st := player.State{Title: title, Pos: 125 * time.Second, Len: 245 * time.Second, Volume: 100, Paused: paused}
			for w := 16; w <= 140; w++ {
				got := statusLine(st, "mix", w)
				if tui.Width(got) > w {
					t.Fatalf("%q w=%d: %d columns wide: %q", title, w, tui.Width(got), got)
				}
				if !strings.Contains(got, "2:05 / 4:05") {
					t.Fatalf("%q w=%d: the time is missing: %q", title, w, got)
				}
				// 36 columns is the content width of the narrowest box (40).
				if w >= 36 && !strings.Contains(got, "━") {
					t.Fatalf("%q w=%d: the progress bar is missing: %q", title, w, got)
				}
				if w >= 36 && !strings.Contains(got, string([]rune(title)[:1])) {
					t.Fatalf("%q w=%d: the title is missing: %q", title, w, got)
				}
			}
		}
	}
}

func TestStatusLineShowsShortTitlesWhole(t *testing.T) {
	st := player.State{Title: "Short", Pos: time.Second, Len: time.Minute, Volume: 100}
	if got := statusLine(st, "mix", 100); !strings.Contains(got, "Short") || !strings.Contains(got, "vol 100%") {
		t.Fatalf("want the whole title and the tags at 100 columns: %q", got)
	}
}

func TestStatusLineTimeWidthIsSteady(t *testing.T) {
	// The title must not lose a column when the position gains a digit.
	long := strings.Repeat("x", 200)
	a := statusLine(player.State{Title: long, Pos: 5 * time.Second, Len: 12 * time.Minute}, "mix", 60)
	b := statusLine(player.State{Title: long, Pos: 11 * time.Minute, Len: 12 * time.Minute}, "mix", 60)
	if strings.Count(a, "x") != strings.Count(b, "x") {
		t.Fatalf("title width changed with the position: %d vs %d columns", strings.Count(a, "x"), strings.Count(b, "x"))
	}
}
