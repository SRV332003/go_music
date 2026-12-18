package mix

import (
	"math"
	"math/rand"
	"testing"
)

const rate = 44100

// track is a synthetic song: silence, then a kick on every beat and a
// softer hat between them, from start (seconds) for length seconds, then
// silence until total.
func track(bpm, start, length, total float64, seed int64) []float64 {
	r := rand.New(rand.NewSource(seed))
	x := make([]float64, int(total*rate))
	for i := range x {
		x[i] = r.NormFloat64() * 1e-5 // a hiss far under the music
	}
	period := 60 / bpm
	for t := start; t < start+length; t += period {
		add(x, t, 0.9, 60, 0.08)             // kick
		add(x, t+period/2, 0.25, 4000, 0.02) // hat
		add(x, t+period/4, 0.05, 900, 0.04)  // a little more going on
	}
	return x
}

// add adds a decaying sine burst at t seconds.
func add(x []float64, t, amp, hz, decay float64) {
	at := int(t * rate)
	for i := 0; i < int(decay*4*rate) && at+i < len(x); i++ {
		s := float64(i) / rate
		x[at+i] += amp * math.Exp(-s/decay) * math.Sin(2*math.Pi*hz*s)
	}
}

func TestAnalyzeFindsTempoAndMusic(t *testing.T) {
	for _, bpm := range []float64{84, 100, 123, 150} {
		x := track(bpm, 2.5, 24, 30, 1)
		b := Analyze(x, rate, 1000)
		if math.Abs(b.BPM()-bpm) > 0.5 {
			t.Errorf("%v BPM: found %.2f", bpm, b.BPM())
			continue
		}
		if !b.Steady() {
			t.Errorf("%v BPM: not steady (confidence %.2f)", bpm, b.Confidence)
		}
		start := float64(b.MusicStart-1000) / rate
		end := float64(b.MusicEnd-1000) / rate
		if math.Abs(start-2.5) > 0.06 || end < 26 || end > 27 {
			t.Errorf("%v BPM: music from %.2fs to %.2fs, want 2.5s to ~26.5s (the last kick)", bpm, start, end)
		}
		// The first beat is the first kick (give or take the detector's
		// constant lag, which cancels out between songs).
		first := float64(b.FirstBeat-1000) / rate
		if math.Abs(first-2.5) > 0.02 {
			t.Errorf("%v BPM: first beat at %.3fs, want 2.5s", bpm, first)
		}
	}
}

func TestNoBeatInNoise(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	x := make([]float64, 20*rate)
	for i := range x {
		x[i] = r.NormFloat64() * 0.1
	}
	if b := Analyze(x, rate, 0); b.Steady() {
		t.Errorf("found a steady beat in noise: %.1f BPM, confidence %.2f", b.BPM(), b.Confidence)
	}
}

// The plan lines the beats up: played from InStart at Speed, the next
// song's kicks fall on the first song's.
func TestBeatPlanLinesUpBeats(t *testing.T) {
	const outBPM, inBPM = 123.0, 120.0
	// The first song: 200s long, beats from 0.31s to its last 30s; its tail
	// is the last 30s, whose music stops 4s before the end.
	outTail := track(outBPM, 0.31+math.Ceil((170-0.31)*outBPM/60)*60/outBPM-170, 26, 30, 3)
	tail := Analyze(outTail, rate, 170*rate)
	head := Analyze(track(inBPM, 1.7, 28, 30, 4), rate, 0)
	out := Song{Head: tail, Tail: tail} // steady at both ends
	in := Song{Head: head, Tail: head}
	p := Make(out, in, 4)
	if !p.Beat {
		t.Fatalf("no beat plan: %+v (tail %.1f BPM c%.2f, head %.1f BPM c%.2f)", p, tail.BPM(), tail.Confidence, head.BPM(), head.Confidence)
	}
	if want := outBPM / inBPM; math.Abs(p.Speed-want) > 0.002 {
		t.Errorf("speed %.4f, want %.4f", p.Speed, want)
	}
	if p.Beats != 16 {
		t.Errorf("%d beats, want 16", p.Beats)
	}
	// Where the first song's kicks really are (seconds from its start).
	outPeriod := 60 / outBPM
	outStart := float64(p.OutStart) / rate
	nearOut := func(s float64) float64 { // distance to the nearest kick
		k := math.Round((s - 0.31) / outPeriod)
		return math.Abs(s - (0.31 + k*outPeriod))
	}
	if d := nearOut(outStart); d > 0.005 {
		t.Errorf("the mix starts %.1fms off the first song's beat", d*1000)
	}
	// The next song's kicks, played from InStart at Speed, in the first
	// song's time.
	inStart := float64(p.InStart) / rate
	for k := 0; k < p.Beats; k++ {
		kick := 1.7 + float64(k)*60/inBPM
		if kick < inStart-0.001 {
			continue
		}
		at := outStart + (kick-inStart)/p.Speed
		if d := nearOut(at); d > 0.005 {
			t.Errorf("kick %d of the next song lands %.1fms off the beat", k, d*1000)
		}
	}
	if math.Abs(inStart-1.7) > 0.02 {
		t.Errorf("the next song comes in at %.3fs, want its first kick at 1.7s", inStart)
	}
}

func TestNoBeatPlanForFarTempos(t *testing.T) {
	a := Analyze(track(100, 0.5, 28, 30, 5), rate, 0)
	b := Analyze(track(128, 0.5, 28, 30, 6), rate, 0)
	p := Make(Song{a, a}, Song{b, b}, 4)
	if p.Beat {
		t.Fatalf("beat-matched 100 and 128 BPM: speed %.3f", p.Speed)
	}
	// The crossfade ends where the music ends, and the next song comes in
	// just before its first sound.
	end := float64(p.OutStart)/rate + p.Seconds
	if math.Abs(end-28.5) > 0.1 || math.Abs(p.Seconds-4) > 0.01 {
		t.Errorf("crossfade %.2fs ending at %.2fs, want 4s ending at ~28.5s", p.Seconds, end)
	}
	if in := float64(p.InStart) / rate; in < 0.4 || in > 0.5 {
		t.Errorf("the next song comes in at %.2fs, want just before 0.5s", in)
	}
}

func TestUnsteadySongIsNotBeatMatched(t *testing.T) {
	a := Analyze(track(120, 0.5, 28, 30, 7), rate, 0)
	b := Analyze(track(80, 0.5, 28, 30, 8), rate, 0) // the same song's other end, at another tempo
	c := Analyze(track(121, 0.5, 28, 30, 9), rate, 0)
	if p := Make(Song{Head: b, Tail: a}, Song{c, c}, 4); p.Beat {
		t.Error("beat-matched a song whose two ends disagree on the tempo")
	}
}
