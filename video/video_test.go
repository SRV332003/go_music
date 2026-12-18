package video

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/SRV332003/go_music/tui"
)

func TestID(t *testing.T) {
	for link, want := range map[string]string{
		"https://www.youtube.com/watch?v=2Ly4pU-nqFY":           "2Ly4pU-nqFY",
		"https://youtube.com/watch?v=2Ly4pU-nqFY&t=10s":         "2Ly4pU-nqFY",
		"https://youtu.be/2Ly4pU-nqFY?si=x":                     "2Ly4pU-nqFY",
		"https://m.youtube.com/shorts/2Ly4pU-nqFY":              "2Ly4pU-nqFY",
		"https://music.youtube.com/watch?v=2Ly4pU-nqFY&list=RD": "2Ly4pU-nqFY",
		"https://example.com/watch?v=2Ly4pU-nqFY":               "",
		"https://www.youtube.com/watch?v=short":                 "",
		"":                                                      "",
	} {
		if got := ID(link); got != want {
			t.Errorf("ID(%q) = %q, want %q", link, got, want)
		}
	}
}

func TestRender(t *testing.T) {
	// 2×2 pixels: red over blue, then twice green.
	px := []byte{255, 0, 0, 0, 255, 0, 0, 0, 255, 0, 255, 0}
	rows := Render(px, 2, 2)
	if len(rows) != 1 {
		t.Fatalf("%d rows, want 1", len(rows))
	}
	if w := tui.Width(rows[0]); w != 2 {
		t.Errorf("row is %d cells wide, want 2", w)
	}
	if n := strings.Count(rows[0], "▀"); n != 2 {
		t.Errorf("%d half blocks, want 2", n)
	}
}

// fakeSource sends a frame per 1/FPS from at, as fast as they are taken,
// and counts its starts.
type fakeSource struct{ starts atomic.Int32 }

func (f *fakeSource) src(s Stream, at float64, w, h int, fps float64) (<-chan Frame, func()) {
	f.starts.Add(1)
	ch := make(chan Frame, 2)
	done := make(chan struct{})
	go func() {
		defer close(ch)
		for k := 0; k < 1000; k++ {
			px := make([]byte, w*h*3)
			px[0] = byte(k) // which frame it is
			select {
			case ch <- Frame{T: at + float64(k)/fps, Px: px}:
			case <-done:
				return
			}
		}
	}()
	return ch, func() { close(done) }
}

// frameAt asks the player for pos, as the UI does on each tick, until it
// has caught up with it (the decoder hands frames over a few at a time),
// and returns the time of the frame shown.
func frameAt(t *testing.T, p *Player, s Stream, pos time.Duration) float64 {
	t.Helper()
	want := (pos - latency).Seconds() - 1/FPS
	for i := 0; i < 200; i++ {
		if p.Rows(s, pos, 4, 2) != nil && p.cur != nil && p.cur.T >= want {
			return p.cur.T
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("no frame for %v", pos)
	return 0
}

func TestPlayerFollowsTheSong(t *testing.T) {
	f := &fakeSource{}
	p := &Player{Source: f.src}
	defer p.Stop()
	s := Stream{Info: "v.json"}
	lag := latency.Seconds()
	check := func(what string, pos time.Duration, starts int32) float64 {
		t.Helper()
		got := frameAt(t, p, s, pos)
		if want := pos.Seconds() - lag; got > want+1e-9 || got < want-1/FPS {
			t.Errorf("%s: frame at %.3fs, want just before %.3fs", what, got, want)
		}
		if n := f.starts.Load(); n != starts {
			t.Errorf("%s: the stream started %d times, want %d", what, n, starts)
		}
		return got
	}

	// The stream starts a little ahead of the song (it is slow to start),
	// and the frame shown is the newest not after what is heard.
	if p.Rows(s, 10*time.Second, 4, 2) != nil {
		t.Error("a frame before the stream started")
	}
	check("starting", 12500*time.Millisecond, 1)
	// Playing on reads on, without starting again.
	got := check("playing on", 13500*time.Millisecond, 1)
	// Paused: the same frame stays.
	if again := frameAt(t, p, s, 13500*time.Millisecond); again != got {
		t.Errorf("paused: frame moved from %.3f to %.3f", got, again)
	}
	// Going back starts the stream again, there.
	p.Rows(s, 3*time.Second, 4, 2)
	check("after going back", 5500*time.Millisecond, 2)
	// A new size starts it again too.
	p.Rows(s, 5500*time.Millisecond, 6, 2)
	if n := f.starts.Load(); n != 3 {
		t.Errorf("started %d times after a resize, want 3", n)
	}
}

func TestResolveCachesAndRetries(t *testing.T) {
	defer func(f func(string) (Stream, error)) { resolveFunc = f }(resolveFunc)
	calls := atomic.Int32{}
	fail := atomic.Bool{}
	resolveFunc = func(page string) (Stream, error) {
		calls.Add(1)
		if fail.Load() {
			return Stream{}, errors.New("no")
		}
		return Stream{Info: "info-" + page, Expires: time.Now().Add(time.Hour)}, nil
	}
	wait := func(page string) (Stream, bool) {
		for i := 0; i < 200; i++ {
			if s, ok := Resolve(page, nil); ok {
				return s, true
			}
			time.Sleep(2 * time.Millisecond)
		}
		return Stream{}, false
	}
	if _, ok := Resolve("a", nil); ok {
		t.Fatal("resolved at once, before yt-dlp could answer")
	}
	s, ok := wait("a")
	if !ok || s.Info != "info-a" {
		t.Fatalf("got %+v %v", s, ok)
	}
	wait("a")
	if n := calls.Load(); n != 1 {
		t.Errorf("asked yt-dlp %d times for one page, want 1", n)
	}
	// A page that fails is not asked again at once.
	fail.Store(true)
	Resolve("b", nil)
	time.Sleep(20 * time.Millisecond)
	before := calls.Load()
	for i := 0; i < 5; i++ {
		Resolve("b", nil)
	}
	time.Sleep(20 * time.Millisecond)
	if calls.Load() != before {
		t.Error("asked again for a page that just failed")
	}
}
