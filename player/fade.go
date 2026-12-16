package player

import (
	"math"
	"time"

	"github.com/gopxl/beep"
	"github.com/gopxl/beep/speaker"
)

// Crossfade: as a song that plays on by itself nears its end, the next one
// starts under it, the old one fading out while the new one fades in (as
// Apple Music's Crossfade does). Songs the user picks, /next and loop
// change songs at once, as before.
//
// How: each song reaches beep.Iterate through a cutter. When the fade
// should start, mixer (between ctrl and Iterate) takes the song's counter
// as fadeOut and cuts the cutter, so Iterate asks iterator for the next
// song at once; mixer then adds what is left of the old song, fading out,
// to the new one, fading in. All of this runs on the speaker goroutine
// under its lock, like iterator.

// MaxFade is the longest crossfade /fade accepts (Apple Music's too).
const MaxFade = 12 * time.Second

// DefaultFade is the crossfade when none was set (Apple Music's default).
const DefaultFade = 4 * time.Second

// fadeLen is how long songs overlap; 0 turns crossfading off. Read on the
// speaker goroutine: change it with SetFade.
var fadeLen = DefaultFade

// fadeOut is the song fading out during a crossfade, nil otherwise.
var fadeOut *outgoing

// fadeIn ramps the song that started with a crossfade up: pos of n samples
// (speaker rate) done; n is 0 when no fade-in is going on.
var fadeIn struct{ pos, n int }

// crossfading tells iterator that the song ends because a crossfade began.
var crossfading bool

// noFade is set when a crossfade could not start (no next song): the song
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

// outgoing is a song fading out: the rest of its stream, its decoder (to
// close when it is done) and how far the fade is.
type outgoing struct {
	s      beep.Streamer
	seeker beep.StreamSeekCloser
	pos, n int
}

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
// with the one fading out during a crossfade. It also feeds the
// visualizer what is heard.
type mixer struct {
	main beep.Streamer
	buf  [][2]float64
}

func (m *mixer) Stream(samples [][2]float64) (int, bool) {
	startFade()
	n, ok := m.main.Stream(samples)
	if fadeIn.n > 0 {
		for i := range samples[:n] {
			g := fadeGain(fadeIn.pos, fadeIn.n, true)
			samples[i][0] *= g
			samples[i][1] *= g
			fadeIn.pos++
			if fadeIn.pos >= fadeIn.n {
				fadeIn.n = 0
				break
			}
		}
	}
	if o := fadeOut; o != nil {
		if cap(m.buf) < n {
			m.buf = make([][2]float64, n)
		}
		buf := m.buf[:n]
		on, ook := o.s.Stream(buf)
		for i := range buf[:on] {
			g := fadeGain(o.pos+i, o.n, false)
			samples[i][0] += buf[i][0] * g
			samples[i][1] += buf[i][1] * g
		}
		o.pos += on
		if !ook || on < n || o.pos >= o.n {
			endFadeOut()
		}
	}
	tap.write(samples[:n])
	return n, ok
}

func (m *mixer) Err() error { return nil }

// fadeGain is the gain at sample pos of an n-sample fade: equal power, so
// the loudness holds while the songs overlap.
func fadeGain(pos, n int, in bool) float64 {
	t := min(1, float64(pos)/float64(n))
	if in {
		return math.Sin(t * math.Pi / 2)
	}
	return math.Cos(t * math.Pi / 2)
}

// startFade begins a crossfade when the current song is within fadeLen of
// its end and plays on by itself.
func startFade() {
	if fadeLen <= 0 || loop || fresh || nextPressed || noFade || fadeOut != nil || seeker == nil || cut == nil {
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
	fadeOut = &outgoing{s: heard, seeker: seeker, n: n}
	fadeIn.pos, fadeIn.n = 0, n
	cut.done, crossfading = true, true
}

// cancelFade undoes startFade when there is no next song: the current one
// plays on to its end.
func cancelFade() {
	fadeOut, fadeIn.n = nil, 0
	cut.done, noFade = false, true
}

// endFadeOut closes the song that faded out.
func endFadeOut() {
	if fadeOut == nil {
		return
	}
	if fadeOut.seeker != seeker {
		fadeOut.seeker.Close()
	}
	fadeOut = nil
}

// stopFade ends a crossfade at once (a song the user picked). Call it
// after speaker.Clear.
func stopFade() {
	endFadeOut()
	fadeIn.n, crossfading = 0, false
}
