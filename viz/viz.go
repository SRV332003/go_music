// Package viz turns the audio being played into spectrum bars: an FFT of
// the latest samples, grouped into bands spaced like hearing is (log
// frequency), smoothed so the bars rise fast and fall slowly, and drawn
// with the block characters ▁▂▃▄▅▆▇█.
package viz

import (
	"math"
	"math/cmplx"
	"strings"

	"github.com/SRV332003/go_music/tui"
)

// Size is how many samples each analysis looks at (a power of 2).
const Size = 2048

// Analyzer keeps the bars between frames. It is not safe for concurrent
// use; the UI goroutine owns it.
type Analyzer struct {
	levels  []float64 // the bars, 0-1, smoothed
	peaks   []float64 // a falling marker over each bar
	ceiling float64   // the loudest band lately, in dB (automatic gain)
	window  []float64
	buf     []complex128
}

// New returns an analyzer.
func New() *Analyzer {
	w := make([]float64, Size)
	for i := range w { // a Hann window, so bands don't smear into each other
		w[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(Size-1))
	}
	return &Analyzer{window: w, buf: make([]complex128, Size), ceiling: -30}
}

// Update analyzes samples (mono, -1..1, the latest Size of them; fewer
// count as silence) played at rate, and returns n bar levels (0-1). With
// live false (paused, nothing playing) the bars fall to rest.
func (a *Analyzer) Update(samples []float64, rate, n int, live bool) []float64 {
	if len(a.levels) != n {
		a.levels, a.peaks = make([]float64, n), make([]float64, n)
	}
	target := make([]float64, n)
	if live && len(samples) > 0 && rate > 0 {
		target = a.bands(samples, rate, n)
	}
	for i := range a.levels {
		if target[i] > a.levels[i] {
			a.levels[i] += (target[i] - a.levels[i]) * 0.7 // rise fast
		} else {
			a.levels[i] = math.Max(target[i], a.levels[i]*0.82-0.008) // fall slowly
		}
		if a.levels[i] >= a.peaks[i] {
			a.peaks[i] = a.levels[i]
		} else {
			a.peaks[i] = math.Max(0, a.peaks[i]-0.02)
		}
	}
	return a.levels
}

// Peaks are the markers that fall slowly from each bar's highest point.
func (a *Analyzer) Peaks() []float64 { return a.peaks }

// bands is the loudness of n log-spaced bands, 0-1, from 40 Hz up to 16 kHz
// (or what the rate holds).
func (a *Analyzer) bands(samples []float64, rate, n int) []float64 {
	off := Size - len(samples)
	for i := range a.buf {
		v := 0.0
		if j := i - off; j >= 0 {
			v = samples[j] * a.window[i]
		}
		a.buf[i] = complex(v, 0)
	}
	fft(a.buf)
	lo, hi := 40.0, math.Min(16000, float64(rate)/2)
	binHz := float64(rate) / Size
	out := make([]float64, n)
	loud := -120.0
	for b := 0; b < n; b++ {
		f0 := lo * math.Pow(hi/lo, float64(b)/float64(n))
		f1 := lo * math.Pow(hi/lo, float64(b+1)/float64(n))
		i0 := int(f0 / binHz)
		i1 := max(i0+1, int(math.Ceil(f1/binHz)))
		var p float64
		for i := i0; i < i1 && i < Size/2; i++ {
			p = math.Max(p, cmplx.Abs(a.buf[i]))
		}
		// Higher bands hold less energy; tilt them up a little.
		db := 20*math.Log10(p/Size*4+1e-9) + 3*math.Log2(f0/lo)/2
		out[b] = db
		loud = math.Max(loud, db)
	}
	// Automatic gain: the ceiling follows the loudest band, quickly up and
	// slowly down, so quiet songs move the bars as much as loud ones.
	if loud > a.ceiling {
		a.ceiling = loud
	} else {
		a.ceiling = math.Max(-60, a.ceiling-0.15)
	}
	const span = 45.0 // dB from the bottom of the bars to the top
	for b := range out {
		out[b] = math.Max(0, math.Min(1, (out[b]-(a.ceiling-span))/span))
		out[b] = out[b] * out[b] * 1.05 // keep the quiet bands low
	}
	return out
}

// fft is an in-place radix-2 FFT; len(x) must be a power of 2.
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

var blocks = []string{" ", "▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}

// Render draws levels as bars rows high, one column each. The bottom row
// has color low and the top row color high, blending between; peaks (if
// not nil) draw a thin marker above each bar.
func Render(levels, peaks []float64, rows int, low, high tui.RGB) []string {
	out := make([]string, rows)
	for r := 0; r < rows; r++ { // r = 0 is the top row
		fromBottom := rows - 1 - r
		c := low
		if rows > 1 {
			c = low.Mix(high, float64(fromBottom)/float64(rows-1))
		}
		var b strings.Builder
		for i, l := range levels {
			eighths := int(math.Round(l*float64(rows*8))) - fromBottom*8
			ch := blocks[max(0, min(8, eighths))]
			if peaks != nil && ch == " " {
				p := int(math.Round(peaks[i]*float64(rows*8))) - fromBottom*8
				if p >= 1 && p <= 8 && peaks[i] > l+0.04 {
					ch = "▔"
				}
			}
			b.WriteString(ch)
		}
		out[r] = c.Paint(b.String())
	}
	return out
}
