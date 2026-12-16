package player

import (
	"math"
	"testing"
	"time"

	"github.com/gopxl/beep"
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
	setStream(a, format)
	calls := 0
	m := &mixer{main: beep.Iterate(func() beep.Streamer {
		// Stands in for iterator: the first call gives a, the next b.
		calls++
		if calls == 2 {
			if !crossfading {
				t.Fatal("a ended without a crossfade")
			}
			crossfading = false
			setStream(b, format)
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
		setStream(&tone{v: 1, n: 5000}, format)
		seeker.Seek(4500)
		startFade()
		if fadeOut != nil || cut.done {
			t.Errorf("%s: a crossfade started", c.name)
		}
	}
}
