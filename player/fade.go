package player

import (
	"math"
	"time"

	"github.com/gopxl/beep"
	"github.com/gopxl/beep/speaker"
)

// Song transitions: as a song that plays on by itself nears its end, the
// next one starts under it. With AutoMix (automix.go) the move is planned
// from the two songs: beat-matched when it can be, else a crossfade from
// where the first song's music ends into where the next one's starts.
// Without a plan, it is a crossfade of fadeLen before the end (as Apple
// Music's Crossfade). Songs the user picks, /next and loop change songs
// at once.
//
// How: each song reaches beep.Iterate through a cutter. When the move
// starts, mixer (between ctrl and Iterate) takes the song's counter as
// fadeOut and cuts the cutter, so Iterate asks iterator for the next song
// at once; mixer then mixes what is left of the old song into the new one
// as tr says. All of this runs on the speaker goroutine under its lock,
// like iterator.

// MaxFade is the longest crossfade /fade accepts (Apple Music's too).
const MaxFade = 12 * time.Second

// DefaultFade is the crossfade when none was set (Apple Music's default).
const DefaultFade = 4 * time.Second

// fadeLen is how long songs overlap without a plan; 0 turns crossfading
// off. Read on the speaker goroutine: change it with SetFade.
var fadeLen = DefaultFade

// fadeOut is the song going out during a move, nil otherwise.
var fadeOut *outgoing

// tr is the move under way, nil when none is.
var tr *transition

// crossfading tells iterator that the song ends because a move began.
var crossfading bool

// noFade is set when a move could not start (no next song): the song
// then plays to its end, as without crossfade.
var noFade bool

// cut is the cutter of the current song, the one Iterate is playing.
var cut *cutter

// SetFade sets how long songs overlap when one plays on to the next: 0
// turns crossfade off. It is kept within 0 and MaxFade.
func SetFade(d time.Duration) {
	d = max(0, min(MaxFade, d))
	speaker.Lock()
	fadeLen = d
	speaker.Unlock()
}

// Fade is how long songs overlap, 0 when crossfade is off.
func Fade() time.Duration {
	speaker.Lock()
	defer speaker.Unlock()
	return fadeLen
}

// outgoing is a song going out: the rest of its stream and its decoder
// (to close when the move is done).
type outgoing struct {
	s      beep.Streamer
	seeker beep.StreamSeekCloser
}

// transition is how the two songs are mixed: n samples (speaker rate),
// pos of them done. A plain one is an equal-power crossfade. A beat one
// (beat-matched) brings the new song's highs in over the first half,
// takes the old one's out over the second, and swaps the bass lines
// (under bassHz) on the middle beat, as DJs do, so two kicks never pile
// up.
type transition struct {
	pos, n  int
	beat    bool
	swapLen int // samples the bass swap takes
	in, out lowpass
}

// bassHz is where the bass swap splits the songs.
const bassHz = 180

// cutter passes a song through until it is cut, then ends it.
type cutter struct {
	s    beep.Streamer
	done bool
}

func (c *cutter) Stream(samples [][2]float64) (int, bool) {
	if c.done {
		return 0, false
	}
	return c.s.Stream(samples)
}

func (c *cutter) Err() error { return c.s.Err() }

// mixer is the pipeline's stage under ctrl: the songs from Iterate, mixed
// with the one going out during a move. It also feeds the visualizer what
// is heard.
type mixer struct {
	main beep.Streamer
	buf  [][2]float64
}

func (m *mixer) Stream(samples [][2]float64) (int, bool) {
	// A planned move starts on its sample: split the buffer there.
	if k := untilMix(); k > 0 && k < len(samples) {
		n, ok := m.Stream(samples[:k])
		if !ok || n < k {
			return n, ok
		}
		n2, ok := m.Stream(samples[k:])
		return n + n2, ok
	}
	startFade()
	applySpeed(len(samples))
	n, ok := m.main.Stream(samples)
	if t := tr; t != nil {
		if cap(m.buf) < n {
			m.buf = make([][2]float64, n)
		}
		buf := m.buf[:n]
		on := 0
		if fadeOut != nil {
			var ook bool
			on, ook = fadeOut.s.Stream(buf)
			if !ook || on < n {
				endFadeOut()
			}
		}
		clear(buf[on:])
		t.mix(samples[:n], buf)
		if t.pos >= t.n {
			tr = nil
			endFadeOut()
		}
	}
	tap.write(samples[:n])
	return n, ok
}

func (m *mixer) Err() error { return nil }

// mix mixes out (the old song) into in (the new one, also the result).
func (t *transition) mix(in, out [][2]float64) {
	for i := range in {
		x := min(1, float64(t.pos)/float64(t.n))
		if !t.beat {
			gi, gout := math.Sin(x*math.Pi/2), math.Cos(x*math.Pi/2)
			for c := range 2 {
				in[i][c] = in[i][c]*gi + out[i][c]*gout
			}
		} else {
			hiIn := math.Sin(min(1, x*2) * math.Pi / 2)
			hiOut := math.Cos(max(0, x*2-1) * math.Pi / 2)
			lo := min(1, max(0, float64(t.pos-t.n/2)/float64(max(1, t.swapLen))))
			inLo, outLo := t.in.step(in[i]), t.out.step(out[i])
			for c := range 2 {
				in[i][c] = (in[i][c]-inLo[c])*hiIn + inLo[c]*lo +
					(out[i][c]-outLo[c])*hiOut + outLo[c]*(1-lo)
			}
		}
		t.pos++
	}
}

// lowpass is a 2nd-order low-pass filter (RBJ cookbook), per channel.
type lowpass struct {
	b0, b1, b2, a1, a2 float64
	x1, x2, y1, y2     [2]float64
}

func newLowpass(hz, rate float64) lowpass {
	w := 2 * math.Pi * hz / rate
	alpha := math.Sin(w) / math.Sqrt2 // sin(w)/(2Q), Q = 1/sqrt(2)
	cos := math.Cos(w)
	a0 := 1 + alpha
	return lowpass{
		b0: (1 - cos) / 2 / a0, b1: (1 - cos) / a0, b2: (1 - cos) / 2 / a0,
		a1: -2 * cos / a0, a2: (1 - alpha) / a0,
	}
}

func (f *lowpass) step(x [2]float64) [2]float64 {
	var y [2]float64
	for c := range 2 {
		y[c] = f.b0*x[c] + f.b1*f.x1[c] + f.b2*f.x2[c] - f.a1*f.y1[c] - f.a2*f.y2[c]
		f.x2[c], f.x1[c] = f.x1[c], x[c]
		f.y2[c], f.y1[c] = f.y1[c], y[c]
	}
	return y
}

// startFade begins a move when it is time: at the plan's sample, or
// without a plan when the song is within fadeLen of its end. Only a song
// that plays on by itself moves on so.
func startFade() {
	if loop || fresh || nextPressed || noFade || fadeOut != nil || seeker == nil || cut == nil {
		return
	}
	if p := usablePlan(); p != nil {
		if seeker.Position() < p.plan.OutStart {
			return
		}
		n := max(1, speakerRate.N(time.Duration(p.plan.Seconds*float64(time.Second))))
		t := &transition{n: n, beat: p.plan.Beat}
		if t.beat {
			t.in = newLowpass(bassHz, float64(speakerRate))
			t.out = t.in
			t.swapLen = n / p.plan.Beats / 4 // a quarter beat
		}
		startMove(t, p)
		return
	}
	if fadeLen <= 0 {
		return
	}
	total := seeker.Len()
	// A short song overlaps for at most a quarter of its length.
	want := min(format.SampleRate.N(fadeLen), total/4)
	left := total - seeker.Position()
	if want <= 0 || left > want {
		return
	}
	n := max(1, int(float64(left)*float64(speakerRate)/float64(format.SampleRate)))
	startMove(&transition{n: n}, nil)
}

// startMove takes the current song out as fadeOut and cuts it, so
// Iterate asks for the next one.
func startMove(t *transition, p *planned) {
	fadeOut = &outgoing{s: heard, seeker: seeker}
	tr, mixing = t, p
	cut.done, crossfading = true, true
}

// cancelFade undoes startFade when there is no next song: the current one
// plays on to its end.
func cancelFade() {
	fadeOut, tr, mixing = nil, nil, nil
	cut.done, noFade = false, true
}

// endFadeOut closes the song that went out.
func endFadeOut() {
	if fadeOut == nil {
		return
	}
	if fadeOut.seeker != seeker {
		fadeOut.seeker.Close()
	}
	fadeOut = nil
}

// stopFade ends a move at once (a song the user picked). Call it after
// speaker.Clear.
func stopFade() {
	endFadeOut()
	tr, mixing, spd, crossfading = nil, nil, nil, false
}
