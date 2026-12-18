package player

import (
	"fmt"
	"log"
	"math"
	"path/filepath"
	"sync"
	"time"

	"github.com/gopxl/beep"
	"github.com/gopxl/beep/speaker"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/mix"
	"github.com/SRV332003/go_music/recom"
)

// AutoMix, as Apple Music's: a planner goroutine analyzes the end of the
// song playing and the start of the one that plays next (recom.UpNext,
// which is what recom.Next will give) and plans the move (mix.Make):
// beat-matched, with the next song sped up or slowed down a little and
// eased back to its own tempo after, when both have a steady beat at close
// tempos; else a crossfade from where the music ends into where the next
// song's starts, so silences and long fades are skipped. startFade plays
// the plan; a plan made for another song, or a song the user seeked past,
// falls back to the plain crossfade.

// autoMix turns AutoMix on. Speaker lock.
var autoMix = true

// SetAutoMix turns AutoMix on or off.
func SetAutoMix(on bool) {
	speaker.Lock()
	autoMix = on
	speaker.Unlock()
}

// planned is a move planned from the play playID into the song at next.
type planned struct {
	play int
	next string
	fade time.Duration // the crossfade it was planned with
	plan mix.Plan
}

// pending is the plan for the song playing (nil: none yet); mixing is
// the plan of the move under way, for iterator. Speaker lock.
var pending, mixing *planned

// playID counts plays, so a plan made for one is never used for another.
// Speaker lock.
var playID int

// planSlack is how far past the plan's start the song may be (a seek)
// for the plan to still be used: beyond it the beats would not line up.
const planSlack = 50 * time.Millisecond

// usablePlan is the plan for the song playing, if there is one and it can
// still be played. Speaker goroutine.
func usablePlan() *planned {
	p := pending
	if !autoMix || p == nil || p.play != playID {
		return nil
	}
	if seeker.Position()-p.plan.OutStart > format.SampleRate.N(planSlack) {
		return nil
	}
	return p
}

// untilMix is how many samples (speaker rate) are left before a planned
// move starts, 0 when none is coming. Speaker goroutine.
func untilMix() int {
	if loop || fresh || nextPressed || noFade || fadeOut != nil || seeker == nil {
		return 0
	}
	p := usablePlan()
	if p == nil {
		return 0
	}
	left := p.plan.OutStart - seeker.Position()
	if left <= 0 {
		return 0
	}
	speed := 1.0
	if spd != nil {
		speed = spd.now()
	}
	return int(math.Ceil(float64(left) * float64(speakerRate) / float64(format.SampleRate) / speed))
}

// speedRamp plays a song that came in beat-matched at speed r for hold
// samples (the overlap), then eases it back to its own tempo over ramp
// samples.
type speedRamp struct {
	res             *beep.Resampler
	base, r         float64 // base: the file's rate over the speaker's
	pos, hold, ramp int
}

// spd is the speed ramp of the song playing, nil at its own speed.
var spd *speedRamp

func (s *speedRamp) now() float64 {
	if s.pos <= s.hold {
		return s.r
	}
	f := min(1, float64(s.pos-s.hold)/float64(s.ramp))
	f = f * f * (3 - 2*f) // smoothstep
	return s.r + (1-s.r)*f
}

// applySpeed sets the speed for the next n samples.
func applySpeed(n int) {
	if spd == nil {
		return
	}
	spd.res.SetRatio(spd.base * spd.now())
	if spd.pos > spd.hold+spd.ramp {
		spd = nil
		return
	}
	spd.pos += n
}

// startPlanned opens the next song where the plan says, at its speed.
// Called by iterator during a planned move into song.
func startPlanned(s beep.StreamSeekCloser, fmtt beep.Format, p *planned) beep.Streamer {
	s.Seek(min(p.plan.InStart, s.Len()))
	if p.plan.Speed == 1 {
		return nil
	}
	base := float64(fmtt.SampleRate) / float64(speakerRate)
	res := beep.ResampleRatio(4, base*p.plan.Speed, s)
	hold := tr.n
	beat := 60 / p.plan.InBPM / p.plan.Speed // seconds per beat as heard
	ramp := speakerRate.N(time.Duration(8 * beat * float64(time.Second)))
	spd = &speedRamp{res: res, base: base, r: p.plan.Speed, hold: hold, ramp: max(1, ramp)}
	return res
}

// planLine says what a move did, for the history line.
func planLine(p *planned) string {
	if p == nil || !p.plan.Beat {
		return ""
	}
	return fmt.Sprintf("automix %.0f BPM", p.plan.OutBPM)
}

// planner keeps pending up to date: each second it looks at what plays
// next and plans the move into it when that changed.
func planner() {
	for {
		time.Sleep(time.Second)
		speaker.Lock()
		song, id, p, fade := cur.song, playID, pending, fadeLen
		on := autoMix && seeker != nil && !loop
		speaker.Unlock()
		if !on || song.Path == "" {
			continue
		}
		up := recom.UpNext(song, 1)
		if len(up) == 0 {
			continue
		}
		next := up[0].Song
		if p != nil && p.play == id && p.next == next.Path && p.fade == fade {
			continue
		}
		plan, err := makePlan(song, next, fade)
		if err != nil {
			log.Printf("automix: %v", err)
		}
		speaker.Lock()
		if playID == id {
			pending = &planned{play: id, next: next.Path, fade: fade, plan: plan}
		}
		speaker.Unlock()
	}
}

var startPlanner sync.Once

// makePlan analyzes both songs (or takes them from the cache) and plans
// the move. Without an analysis the plan is a plain crossfade at the end.
func makePlan(from, to filemanager.Song, fade time.Duration) (mix.Plan, error) {
	if fade <= 0 {
		fade = DefaultFade
	}
	a, err := analysis(from.Path)
	if err != nil {
		return mix.Plan{}, err
	}
	b, err := analysis(to.Path)
	if err != nil {
		return mix.Plan{}, err
	}
	p := mix.Make(a, b, fade.Seconds())
	rate := float64(a.Tail.Rate)
	if p.Beat {
		log.Printf("automix: %s → %s: beat-matched, %d beats at %.1f BPM (next at %.1f BPM, speed %.3f), in at %.1fs",
			filepath.Base(from.Path), filepath.Base(to.Path), p.Beats, p.OutBPM, p.InBPM, p.Speed, float64(p.InStart)/float64(b.Head.Rate))
	} else {
		log.Printf("automix: %s → %s: crossfade %.1fs ending %.1fs before the end, in at %.1fs",
			filepath.Base(from.Path), filepath.Base(to.Path), p.Seconds, float64(a.Tail.To-a.Tail.MusicEnd)/rate, float64(p.InStart)/float64(b.Head.Rate))
	}
	return p, nil
}

// analyzeSpan is how much of each end of a song is analyzed.
const analyzeSpan = 30 * time.Second

// cache keeps the analyses of the last songs (by path).
var cache struct {
	sync.Mutex
	songs map[string]mix.Song
	order []string
}

func analysis(path string) (mix.Song, error) {
	cache.Lock()
	s, ok := cache.songs[path]
	cache.Unlock()
	if ok {
		return s, nil
	}
	s, err := analyzeFile(path)
	if err != nil {
		return s, err
	}
	cache.Lock()
	if cache.songs == nil {
		cache.songs = map[string]mix.Song{}
	}
	cache.songs[path] = s
	cache.order = append(cache.order, path)
	if len(cache.order) > 16 {
		delete(cache.songs, cache.order[0])
		cache.order = cache.order[1:]
	}
	cache.Unlock()
	return s, nil
}

// analyzeFile decodes the start and the end of a song and analyzes them.
func analyzeFile(path string) (mix.Song, error) {
	s, fmtt, err := openSong(path)
	if err != nil {
		return mix.Song{}, err
	}
	defer s.Close()
	rate := int(fmtt.SampleRate)
	n := fmtt.SampleRate.N(analyzeSpan)
	head := readMono(s, n)
	// The first frame after a seek decodes wrong: skip it.
	warm := rate / 20
	from := max(0, s.Len()-n-warm)
	if err := s.Seek(from); err != nil {
		return mix.Song{}, err
	}
	tail := readMono(s, n+warm)
	if len(tail) <= warm {
		return mix.Song{}, fmt.Errorf("%s: could not read its end", filepath.Base(path))
	}
	return mix.Song{
		Head: mix.Analyze(head, rate, 0),
		Tail: mix.Analyze(tail[warm:], rate, from+warm),
	}, nil
}

func readMono(s beep.Streamer, n int) []float64 {
	buf := make([][2]float64, 4096)
	out := make([]float64, 0, n)
	for len(out) < n {
		k, ok := s.Stream(buf[:min(len(buf), n-len(out))])
		for _, v := range buf[:k] {
			out = append(out, (v[0]+v[1])/2)
		}
		if !ok {
			break
		}
	}
	return out
}
