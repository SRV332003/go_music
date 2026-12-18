package player

import (
	"math"
	"testing"
	"time"

	"github.com/gopxl/beep"

	"github.com/SRV332003/go_music/mix"
)

// tone is a song of n samples, all v.
type tone struct {
	v      float64
	pos, n int
	closed bool
}

func (t *tone) Stream(s [][2]float64) (int, bool) {
	if t.pos >= t.n {
		return 0, false
	}
	k := min(len(s), t.n-t.pos)
	for i := range s[:k] {
		s[i] = [2]float64{t.v, t.v}
	}
	t.pos += k
	return k, true
}
func (t *tone) Err() error       { return nil }
func (t *tone) Len() int         { return t.n }
func (t *tone) Position() int    { return t.pos }
func (t *tone) Seek(p int) error { t.pos = p; return nil }
func (t *tone) Close() error     { t.closed = true; return nil }

func TestCrossfade(t *testing.T) {
	const rate = 1000
	defer func(f time.Duration) { fadeLen, seeker, cut, loop = f, nil, nil, false }(fadeLen)
	speakerRate, format = rate, beep.Format{SampleRate: rate, NumChannels: 2, Precision: 2}
	fadeLen, loop, fresh, nextPressed, noFade = time.Second, false, false, false, false
	stopFade()

	a, b := &tone{v: 1, n: 5000}, &tone{v: 0.5, n: 20000}
	setStream(a, format, nil)
	calls := 0
	m := &mixer{main: beep.Iterate(func() beep.Streamer {
		// Stands in for iterator: the first call gives a, the next b.
		calls++
		if calls == 2 {
			if !crossfading {
				t.Fatal("a ended without a crossfade")
			}
			crossfading = false
			setStream(b, format, nil)
		}
		return streamer
	})}

	buf := make([][2]float64, 100)
	var out []float64
	for len(out) < 8000 {
		n, _ := m.Stream(buf)
		for _, s := range buf[:n] {
			out = append(out, s[0])
		}
	}
	if a.closed != true || a.pos != a.n {
		t.Errorf("a: closed %v, played %d of %d samples", a.closed, a.pos, a.n)
	}
	if b.closed {
		t.Error("b was closed")
	}
	// Before the fade, only a; in it, both with equal-power gains; after
	// it, only b.
	for i, want := range map[int]float64{
		0:    1,
		3999: 1,
		4500: math.Cos(0.5*math.Pi/2) + 0.5*math.Sin(0.5*math.Pi/2),
		5000: 0.5,
		7999: 0.5,
	} {
		if math.Abs(out[i]-want) > 0.01 {
			t.Errorf("sample %d = %.3f, want %.3f", i, out[i], want)
		}
	}
	if b.pos != 4000 {
		t.Errorf("b played %d samples, want 4000 (it started 1000 before a ended)", b.pos)
	}
}

func TestNoCrossfadeWhenOffOrLooping(t *testing.T) {
	defer func(f time.Duration) { fadeLen, seeker, cut, loop = f, nil, nil, false }(fadeLen)
	speakerRate, format = 1000, beep.Format{SampleRate: 1000, NumChannels: 2, Precision: 2}
	for _, c := range []struct {
		name string
		fade time.Duration
		loop bool
	}{{"off", 0, false}, {"loop", time.Second, true}} {
		fadeLen, loop, fresh, nextPressed, noFade = c.fade, c.loop, false, false, false
		stopFade()
		setStream(&tone{v: 1, n: 5000}, format, nil)
		seeker.Seek(4500)
		startFade()
		if fadeOut != nil || cut.done {
			t.Errorf("%s: a crossfade started", c.name)
		}
	}
}

// A planned, beat-matched move starts on its exact sample (inside a
// buffer), brings the next song in at InStart and at its speed, and
// eases that back to 1 after.
func TestPlannedMove(t *testing.T) {
	const rate = 1000
	defer func(f time.Duration) { fadeLen, seeker, cut, loop, pending, spd = f, nil, nil, false, nil, nil }(fadeLen)
	speakerRate, format = rate, beep.Format{SampleRate: rate, NumChannels: 2, Precision: 2}
	fadeLen, loop, fresh, nextPressed, noFade, autoMix = time.Second, false, false, false, false, true
	stopFade()

	a, b := &tone{v: 1, n: 10000}, &tone{v: 0.5, n: 40000}
	setStream(a, format, nil)
	playID++
	pending = &planned{play: playID, next: "b", plan: mix.Plan{
		Beat: true, OutStart: 7003, Seconds: 2, InStart: 500, Speed: 1.04, Beats: 8, InBPM: 120,
	}}
	calls, startedAt := 0, -1
	m := &mixer{main: beep.Iterate(func() beep.Streamer {
		calls++
		if calls == 2 { // stands in for iterator
			if !crossfading || mixing == nil {
				t.Fatal("the move did not start with its plan")
			}
			startedAt = a.pos
			p := mixing
			crossfading, mixing = false, nil
			setStream(b, format, startPlanned(b, format, p))
			playID++
		}
		return streamer
	})}
	buf := make([][2]float64, 100)
	var out []float64
	for len(out) < 20000 {
		n, _ := m.Stream(buf)
		for _, s := range buf[:n] {
			out = append(out, s[0])
		}
		if len(out) == 9000 && spd == nil {
			t.Error("the next song is not playing at its speed during the move")
		}
	}
	if startedAt != 7003 {
		t.Errorf("the move started at sample %d of the first song, want 7003", startedAt)
	}
	if !a.closed {
		t.Error("the first song was not closed")
	}
	if spd != nil {
		t.Errorf("the speed did not ease back (now %.3f)", spd.now())
	}
	// 2000 samples at 1.04, then 8 beats (4s at 120 BPM, about 3846
	// samples as heard) easing to 1, then at 1.
	played := b.pos - 500
	if lo, hi := 12997*1.0+80, 12997*1.04; float64(played) < lo || float64(played) > hi+60 {
		t.Errorf("the next song played %d samples, want between %.0f and %.0f", played, lo, hi)
	}
	for _, i := range []int{0, 7002, 7003, 7500} {
		if math.Abs(out[i]-1) > 0.01 {
			t.Errorf("sample %d = %.3f, want 1 (the first song, whole)", i, out[i])
		}
	}
	for _, i := range []int{9500, 19999} {
		if math.Abs(out[i]-0.5) > 0.01 {
			t.Errorf("sample %d = %.3f, want 0.5 (the next song)", i, out[i])
		}
	}
}
