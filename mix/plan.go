package mix

import "math"

// Plan is how one song goes into the next.
type Plan struct {
	// Beat is true when the beats are matched; otherwise it is a
	// crossfade from where the music of the first song ends into where
	// the music of the next one starts (silences skipped).
	Beat     bool
	OutStart int     // sample of the first song where the next one comes in
	Seconds  float64 // how long both play
	InStart  int     // sample of the next song it starts at
	Speed    float64 // the next song's speed while they play together (1: as is)
	Beats    int     // the overlap in beats (Beat plans)
	OutBPM   float64 // the tempos found (0: no steady beat)
	InBPM    float64
}

// beatLens are the overlaps tried, in beats, longest first: whole bars,
// and no longer than maxMix.
var beatLens = []int{16, 8, 4}

const maxMix = 12.0 // seconds

// Song is what Analyze found at the start and at the end of a song.
type Song struct{ Head, Tail Beats }

// Steady says the song's beat can be trusted: steady at both ends, with
// the same tempo. A tempo misread (a triplet feel read as the beat, say)
// rarely reads the same at both ends, and lining up a misread beat
// sounds worse than a crossfade.
func (s Song) Steady() bool {
	if !s.Head.Steady() || !s.Tail.Steady() {
		return false
	}
	r := s.Head.BPM() / s.Tail.BPM()
	return r > 0.98 && r < 1.02
}

// Make plans the move from song out into song in. fade is the crossfade
// to use when the beats cannot be matched (seconds).
func Make(out, in Song, fade float64) Plan {
	tail, head := out.Tail, in.Head
	p := Plan{OutBPM: tail.BPM(), InBPM: head.BPM(), Speed: 1}
	if !out.Steady() || !in.Steady() {
		p.OutBPM, p.InBPM = 0, 0
	} else if bp, ok := beatPlan(tail, head); ok {
		bp.OutBPM, bp.InBPM = p.OutBPM, p.InBPM
		return bp
	}
	// A crossfade that ends where the music ends, into the next song's
	// first sound (a hair before it, not to clip its attack).
	end := tail.MusicEnd
	p.OutStart = max(tail.From, end-int(fade*float64(tail.Rate)))
	p.Seconds = float64(end-p.OutStart) / float64(tail.Rate)
	p.InStart = max(0, head.MusicStart-head.Rate/20)
	return p
}

func beatPlan(tail, head Beats) (Plan, bool) {
	if !tail.Steady() || !head.Steady() || tail.LastBeat == 0 || head.FirstBeat == 0 {
		return Plan{}, false
	}
	pout := tail.Period / float64(tail.Rate) // seconds per beat
	pin := head.Period / float64(head.Rate)
	// The next song's beat may be found at half or twice the tempo of the
	// first's: compare it at each, and take the smallest change of speed.
	speed := 0.0
	for _, k := range []float64{0.5, 1, 2} {
		s := pin * k / pout
		if speed == 0 || math.Abs(math.Log(s)) < math.Abs(math.Log(speed)) {
			speed = s
		}
	}
	if math.Abs(speed-1) > MaxStretch {
		return Plan{}, false
	}
	for _, n := range beatLens {
		secs := float64(n) * pout
		start := float64(tail.LastBeat) - float64(n)*tail.Period
		// The next song's part that plays during the overlap, in its
		// samples: it plays at speed.
		inEnd := float64(head.FirstBeat) + secs*speed*float64(head.Rate)
		if secs > maxMix || start < float64(tail.From) || inEnd > float64(head.To) {
			continue
		}
		return Plan{
			Beat:     true,
			OutStart: int(math.Round(start)),
			Seconds:  secs,
			InStart:  head.FirstBeat,
			Speed:    speed,
			Beats:    n,
		}, true
	}
	return Plan{}, false
}
