// Package mix plans AutoMix transitions, as Apple Music's AutoMix does:
// it finds the beat of the end of one song and of the start of the next,
// where their music starts and ends, and from that when the next song
// should come in, on which of its beats, for how many beats the two play
// together, and how much faster or slower the next one must play for the
// beats to line up. It is pure: the player decodes the audio and plays
// the plan.
package mix

import (
	"math"
	"math/cmplx"
	"sort"
)

// Analysis tunables.
const (
	win    = 1024 // FFT window of the onset envelope (samples)
	hop    = 256  // samples between onset frames
	minBPM = 70
	maxBPM = 180
	// MinConfidence is how much more onset energy the beat grid must catch
	// than an average grid of the same tempo, for the beat to count as
	// steady (see Beats.Confidence).
	MinConfidence = 1.6
	// MaxStretch is the most the next song's speed changes (5%, under a
	// semitone): beyond it the songs are crossfaded, not beat-matched.
	MaxStretch = 0.05
	// silenceDB is how far under the loud part sound may be and still be
	// silence, for where the music starts and ends.
	silenceDB = 30
)

// Beats is what Analyze finds in a stretch of a song. Positions are
// decoder samples from the start of the song.
type Beats struct {
	Rate       int     // samples per second
	From, To   int     // the stretch analyzed
	Period     float64 // samples per beat; 0 when there is no steady beat
	Phase      float64 // a beat (the grid is Phase + k*Period)
	Confidence float64
	MusicStart int // first sound in the stretch
	MusicEnd   int // end of the last sound in the stretch
	FirstBeat  int // first strong beat at or after MusicStart (0 if no beat)
	LastBeat   int // last strong beat before MusicEnd (0 if no beat)
}

// BPM is the tempo, 0 without a steady beat.
func (b Beats) BPM() float64 {
	if b.Period == 0 {
		return 0
	}
	return 60 * float64(b.Rate) / b.Period
}

// Steady says the beat is clear enough to match.
func (b Beats) Steady() bool { return b.Period > 0 && b.Confidence >= MinConfidence }

// Analyze finds the beat and the music in mono, the samples of a song
// from position from on, at rate samples per second.
func Analyze(mono []float64, rate, from int) Beats {
	b := Beats{Rate: rate, From: from, To: from + len(mono), MusicStart: from, MusicEnd: from + len(mono)}
	b.MusicStart, b.MusicEnd = music(mono, rate, from)
	env, low := onsets(mono, rate)
	if len(env) < 8 {
		return b
	}
	period, phase, conf, strength := grid(env, low, rate)
	if period == 0 {
		return b
	}
	// Frame k is centred on sample k*hop + win/2.
	b.Period = period * hop
	b.Phase = float64(from) + phase*hop + win/2
	b.Confidence = conf
	b.FirstBeat, b.LastBeat = strongBeats(b, strength)
	return b
}

// music finds where the sound starts and ends: the first and last 50ms
// frames less than silenceDB under the loud part (the 90th percentile).
func music(mono []float64, rate, from int) (start, end int) {
	frame := max(1, rate/20)
	var rms []float64
	for i := 0; i+frame <= len(mono); i += frame {
		s := 0.0
		for _, v := range mono[i : i+frame] {
			s += v * v
		}
		rms = append(rms, math.Sqrt(s/float64(frame)))
	}
	if len(rms) == 0 {
		return from, from + len(mono)
	}
	sorted := append([]float64(nil), rms...)
	sort.Float64s(sorted)
	loud := sorted[len(sorted)*9/10]
	if loud == 0 {
		return from, from + len(mono) // all silence: leave it alone
	}
	th := loud * math.Pow(10, -silenceDB/20.0)
	first, last := 0, len(rms)-1
	for first < len(rms) && rms[first] < th {
		first++
	}
	for last > first && rms[last] < th {
		last--
	}
	return from + first*frame, from + (last+1)*frame
}

// bassHz is the top of the band where kicks are looked for.
const bassHz = 150

// onsets is the onset envelope, the spectral flux of log magnitudes, one
// value per hop, with its slow trend taken out: env over the whole
// spectrum, low over the bass (kicks).
func onsets(mono []float64, rate int) (env, low []float64) {
	n := (len(mono) - win) / hop
	if n <= 0 {
		return nil, nil
	}
	lowBins := max(2, int(math.Ceil(bassHz*win/float64(rate))))
	window := make([]float64, win)
	for i := range window {
		window[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(win))
	}
	buf := make([]complex128, win)
	prev := make([]float64, win/2)
	cur := make([]float64, win/2)
	env, low = make([]float64, n), make([]float64, n)
	for k := 0; k < n; k++ {
		for i := range buf {
			buf[i] = complex(mono[k*hop+i]*window[i], 0)
		}
		fft(buf)
		flux, lowFlux := 0.0, 0.0
		for i := range cur {
			cur[i] = math.Log1p(100 * cmplx.Abs(buf[i]))
			if d := cur[i] - prev[i]; d > 0 && k > 0 {
				flux += d
				if i > 0 && i <= lowBins {
					lowFlux += d
				}
			}
		}
		prev, cur = cur, prev
		env[k], low[k] = flux, lowFlux
	}
	return detrend(env), detrend(low)
}

// detrend takes out the trend of env (a moving average over ~0.25s) and
// keeps what rises above it.
func detrend(env []float64) []float64 {
	span := 40
	out := make([]float64, len(env))
	sum := 0.0
	for i := range env {
		sum += env[i]
		if i >= span {
			sum -= env[i-span]
		}
		avg := sum / float64(min(i+1, span))
		out[i] = max(0, env[i]-avg)
	}
	return out
}

// grid finds the beat grid: the period and phase in frames whose beats
// catch the most onset energy. The tempo comes from env (everything); the
// grid is fitted to env and low (the kicks) together, so that it falls on
// the kicks, not on the hats between them. conf compares the energy the
// grid catches with the average over all phases of the same period.
// strength(t) is the onset strength around frame t.
func grid(env, low []float64, rate int) (period, phase, conf float64, strength func(float64) float64) {
	smooth := blur(env, 2)
	if m := mean(smooth); m > 0 {
		lows := blur(low, 2)
		ml := mean(lows)
		for i := range smooth {
			smooth[i] /= m
			if ml > 0 {
				smooth[i] += 2 * lows[i] / ml
			}
		}
	}
	strength = func(t float64) float64 {
		i := int(t)
		if i < 0 || i+1 >= len(smooth) {
			return 0
		}
		f := t - float64(i)
		return smooth[i]*(1-f) + smooth[i+1]*f
	}
	// Coarse tempo: autocorrelation, weighted towards 120 BPM so that the
	// beat, not the bar or the eighth note, wins.
	fps := float64(rate) / hop
	lo, hi := int(fps*60/maxBPM), int(math.Ceil(fps*60/minBPM))
	if hi >= len(env)/2 {
		return 0, 0, 0, strength
	}
	best, bestLag := 0.0, 0
	for lag := lo; lag <= hi; lag++ {
		s := 0.0
		for i := lag; i < len(env); i++ {
			s += env[i] * env[i-lag]
		}
		bpm := 60 * fps / float64(lag)
		w := math.Exp(-0.5 * math.Pow(math.Log2(bpm/120)/1.0, 2))
		if s *= w; s > best {
			best, bestLag = s, lag
		}
	}
	if bestLag == 0 {
		return 0, 0, 0, strength
	}
	// Fine: the period (within 3%) and phase whose grid catches the most.
	score := func(p, ph float64) float64 {
		s := 0.0
		for t := ph; t < float64(len(env)); t += p {
			s += strength(t)
		}
		return s
	}
	bestScore := -1.0
	for p := float64(bestLag) * 0.97; p <= float64(bestLag)*1.03; p += 0.02 {
		for ph := 0.0; ph < p; ph += 0.25 {
			if s := score(p, ph); s > bestScore {
				bestScore, period, phase = s, p, ph
			}
		}
	}
	avg, k := 0.0, 0
	for ph := 0.0; ph < period; ph += 0.5 {
		avg += score(period, ph)
		k++
	}
	if avg <= 0 {
		return 0, 0, 0, strength
	}
	return period, phase, bestScore / (avg / float64(k)), strength
}

// strongBeats finds the first beat of the grid at or after the music
// starts, and the last one before it ends that still has a clear onset
// (a quarter of the median beat's).
func strongBeats(b Beats, strength func(float64) float64) (first, last int) {
	frame := func(pos float64) float64 { return (pos - float64(b.From) - win/2) / hop }
	var beats []float64
	for t := b.Phase; t < float64(b.To); t += b.Period {
		if t >= float64(b.From) {
			beats = append(beats, t)
		}
	}
	if len(beats) == 0 {
		return 0, 0
	}
	var s []float64
	for _, t := range beats {
		s = append(s, strength(frame(t)))
	}
	sorted := append([]float64(nil), s...)
	sort.Float64s(sorted)
	th := sorted[len(sorted)/2] / 4
	for _, t := range beats {
		// The beat nearest the start of the music (a pickup a little
		// before it is fine).
		if t >= float64(b.MusicStart)-b.Period/4 {
			first = int(math.Round(t))
			break
		}
	}
	for i := len(beats) - 1; i >= 0; i-- {
		if beats[i] <= float64(b.MusicEnd) && s[i] >= th {
			last = int(math.Round(beats[i]))
			break
		}
	}
	return first, last
}

func mean(x []float64) float64 {
	s := 0.0
	for _, v := range x {
		s += v
	}
	return s / float64(max(1, len(x)))
}

// blur smooths x with a Gaussian of sigma samples.
func blur(x []float64, sigma float64) []float64 {
	r := int(3 * sigma)
	k := make([]float64, 2*r+1)
	for i := range k {
		d := float64(i - r)
		k[i] = math.Exp(-d * d / (2 * sigma * sigma))
	}
	out := make([]float64, len(x))
	for i := range x {
		s, w := 0.0, 0.0
		for j, kv := range k {
			if p := i + j - r; p >= 0 && p < len(x) {
				s += x[p] * kv
				w += kv
			}
		}
		out[i] = s / w
	}
	return out
}

// fft is an in-place radix-2 FFT; len(x) must be a power of two.
func fft(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		w := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			wk := complex(1, 0)
			for k := 0; k < size/2; k++ {
				a, b := x[start+k], x[start+k+size/2]*wk
				x[start+k], x[start+k+size/2] = a+b, a-b
				wk *= w
			}
		}
	}
}
