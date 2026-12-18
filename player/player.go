package player

import (
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gopxl/beep"
	"github.com/gopxl/beep/effects"
	"github.com/gopxl/beep/mp3"
	"github.com/gopxl/beep/speaker"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/recom/gsp"
	"github.com/SRV332003/go_music/tui"
)

// streamer is what the pipeline plays: the decoder, resampled to
// speakerRate when the file's rate differs. seeker and format are the
// decoder and its format.
var streamer beep.Streamer
var format beep.Format
var seeker beep.StreamSeekCloser
var speakerRate beep.SampleRate
var loop bool

// The pipeline's pause and volume stages live for the whole run; Play only
// gives ctrl a new stream, so volume carries over between songs.
var ctrl = &beep.Ctrl{}

// heard counts the samples of the current song that played. setStream wraps
// each song in its own counter, under ctrl, so pauses are not counted and a
// song change inside one speaker buffer splits it correctly.
var heard = &counter{}
var volume = &effects.Volume{Streamer: ctrl, Base: 2}

// cur is the play in progress, for the listening history.
var cur struct {
	song  filemanager.Song
	src   string // gsp.User or gsp.Auto
	via   string // for gsp.Auto: how it was chosen
	why   string // how it was chosen, for the user
	start time.Time
	loops int
	// markAt is the heard.n at which the play counts as a listen and the
	// song's last-played time is set to markTime; 0 once done.
	markAt   int
	markTime time.Time
}

// markAfter is how long a song must be heard before it counts as played
// (its last-played time is set); a song shorter than twice this needs half
// its length.
const markAfter = 30 * time.Second

// nextPressed is set by Next, so iterator knows the user ended the song,
// and nextAt is where in the song (decoder samples) that happened.
var nextPressed bool
var nextAt int

// fresh makes the first iterator call after Play start the song instead of
// treating it as the end of one.
var fresh bool

// While a pipeline is playing, all the variables above are read on the
// speaker goroutine (by iterator), so change them only under speaker.Lock
// or after speaker.Clear. seeker is nil until the first song is played.

// Play plays a song the user picked.
func Play(song filemanager.Song) error { return play(song, gsp.User, "", "you picked") }

// PlayWhy plays a song the user picked, saying why in the history line
// ("downloaded").
func PlayWhy(song filemanager.Song, why string) error { return play(song, gsp.User, "", why) }

// PlayRandom plays a song the player picked at random (the r key).
func PlayRandom(song filemanager.Song) error { return play(song, gsp.Auto, gsp.ViaRandom, "random") }

func play(song filemanager.Song, src, via, why string) error {

	if song.Path == "" {
		tui.Println("Song not found")
		return fmt.Errorf("song not found")
	}

	s, fmtt, err := openSong(song.Path)
	if err != nil {
		tui.Println("Could not open", song.Path, ":", err)
		return err
	}

	// Stop the old pipeline first, so its iterator can no longer run while
	// the globals change.
	speaker.Clear()
	stopFade()
	if seeker != nil {
		finish(endedBy(gsp.Picked))
	}

	// The speaker can only be initialised once (later Init calls fail), so
	// it keeps the first song's rate and other songs are resampled to it.
	if speakerRate == 0 {
		if err := speaker.Init(fmtt.SampleRate, fmtt.SampleRate.N(time.Second/10)); err != nil {
			s.Close()
			tui.Println("Could not open audio output:", err)
			return err
		}
		speakerRate = fmtt.SampleRate
	}

	log.Printf("player: %s (%d Hz, %d ch) %s", filepath.Base(song.Path), fmtt.SampleRate, fmtt.NumChannels, src)
	setStream(s, fmtt, nil)
	fresh, nextPressed = true, false
	ctrl.Streamer, ctrl.Paused = &mixer{main: beep.Iterate(iterator)}, false
	begin(song, src, via, why)
	speaker.Play(volume)
	startPlanner.Do(func() { go planner() })

	line := PlayLine(song, why)
	if l := tui.TakeEcho(); l != nil {
		l.Set(line) // "› play …" becomes the play itself
	} else {
		tui.AddLine(line)
	}

	return nil
}

// PlayLine is the history line for a play of song: the song, and on the
// right why it plays and when it started.
func PlayLine(song filemanager.Song, why string) string {
	s := tui.Accent.Sprint("▶ ") + tui.Bold.Sprint(filemanager.Title(song.Name))
	return s + tui.Sep + tui.Dim.Sprint(why+"  "+time.Now().Format("15:04"))
}

func PausePlay() {
	if seeker == nil {
		tui.Println("Nothing is playing. Type a song name to play one.")
		return
	}
	speaker.Lock()
	ctrl.Paused = !ctrl.Paused
	speaker.Unlock()
}

// SeekFraction moves to a fraction (0-1) of the song (a click on the bar).
func SeekFraction(f float64) {
	if seeker == nil {
		return
	}
	speaker.Lock()
	to := int(max(0, min(1, f)) * float64(seeker.Len()-1))
	err := seeker.Seek(max(0, to))
	speaker.Unlock()
	if err != nil {
		tui.Println(err)
	}
}

func Skip(t int) {
	if seeker == nil {
		return
	}
	speaker.Lock()
	targetSeek := min(seeker.Len()-1, seeker.Position()+(t*format.SampleRate.N(time.Second)))
	targetSeek = max(0, targetSeek)
	err := seeker.Seek(targetSeek)
	speaker.Unlock()
	if err != nil {
		tui.Println(err)
	}
}

// SeekTo moves to position d of the current song.
func SeekTo(d time.Duration) {
	if seeker == nil {
		return
	}
	speaker.Lock()
	to := min(seeker.Len()-1, max(0, format.SampleRate.N(d)))
	err := seeker.Seek(to)
	speaker.Unlock()
	if err != nil {
		tui.Println(err)
	}
}

// Rename renames the song file old to new, also while it plays, and then
// calls moved, which makes the library and the history follow and returns
// the song as it is now. Both happen under the speaker lock, so no song
// change can look for the file at its old path in between.
func Rename(old, new string, moved func() filemanager.Song) error {
	speaker.Lock()
	defer speaker.Unlock()
	playing := seeker != nil && cur.song.Path == old
	err := os.Rename(old, new)
	if err != nil && playing {
		// Windows does not rename a file that is open: close it, rename
		// it, and open it again where it was.
		err = renameOpen(old, new)
	}
	if err != nil {
		return err
	}
	song := moved()
	if playing {
		if song.Path == "" {
			song = cur.song
			song.Path, song.Name = new, filepath.Base(new)
		}
		cur.song = song
	}
	return nil
}

// renameOpen renames the file playing, closing it first and opening it
// again at the same place. Call it under the speaker lock.
func renameOpen(old, new string) error {
	pos := seeker.Position()
	seeker.Close()
	err := os.Rename(old, new)
	path := new
	if err != nil {
		path = old
	}
	s, fmtt, oerr := openSong(path)
	if oerr != nil {
		// The song cannot go on: end the stream as Next does, so the next
		// one plays even with loop on.
		log.Printf("player: could not open %s again: %v", path, oerr)
		heard.s = beep.Silence(0)
		nextPressed, nextAt = true, pos
		return errors.Join(err, oerr)
	}
	s.Seek(min(pos, s.Len()))
	seeker, format = s, fmtt
	var out beep.Streamer = s
	if fmtt.SampleRate != speakerRate {
		out = beep.Resample(4, fmtt.SampleRate, speakerRate, s)
	}
	heard.s = out // the same counter: what was heard so far still counts
	spd = nil
	return err
}

// openSong opens and decodes file without touching the current stream.
func openSong(file string) (beep.StreamSeekCloser, beep.Format, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, beep.Format{}, err
	}
	s, fmtt, err := mp3.Decode(f)
	if err != nil {
		f.Close()
		return nil, beep.Format{}, err
	}
	return s, fmtt, nil
}

// setStream makes s the current stream, closing the previous decoder, and
// resamples it if the speaker's rate differs from the file's. out, when
// not nil, is s already resampled (a beat-matched song's speed ramp).
func setStream(s beep.StreamSeekCloser, fmtt beep.Format, out beep.Streamer) {
	if seeker != nil && (fadeOut == nil || fadeOut.seeker != seeker) {
		seeker.Close() // a song fading out is closed when its fade ends
	}
	seeker, format = s, fmtt
	if out == nil {
		spd = nil
		out = s
		if fmtt.SampleRate != speakerRate {
			log.Printf("player: resampling %d Hz to %d Hz", fmtt.SampleRate, speakerRate)
			out = beep.Resample(4, fmtt.SampleRate, speakerRate, s)
		}
	}
	heard = &counter{s: out}
	cut = &cutter{s: heard}
	streamer = cut
}

// iterator runs on the speaker goroutine, under the speaker lock, each time
// the current stream ends.
func iterator() beep.Streamer {

	if fresh {
		fresh = false
		seeker.Seek(0)
		return streamer
	}
	// n moves on even with loop on; loop repeats songs that end.
	byUser := nextPressed
	nextPressed = false
	byFade, planned := crossfading, mixing
	crossfading, mixing = false, nil
	if loop && !byUser && !byFade {
		cur.loops++
		armMark(time.Now())
		seeker.Seek(0)
		return streamer
	}

	at, by := seeker.Len(), gsp.Finished
	if byUser {
		at, by = nextAt, gsp.Next
	}
	prev, prevSrc, prevVia, prevWhy := cur.song, cur.src, cur.via, cur.why
	finish(by, at)

	pick := recom.Next(prev)
	song, via, why := pick.Song, pick.Via, pick.Label
	// With no song to go on to, the current one plays again; during a
	// crossfade it first plays on to its end.
	again := func() beep.Streamer {
		begin(prev, prevSrc, prevVia, prevWhy)
		if byFade {
			cancelFade() // after begin, which clears noFade
		} else {
			seeker.Seek(0)
		}
		return streamer
	}
	if song.Path == "" { // empty library
		return again()
	}
	s, fmtt, err := openSong(song.Path)
	if err != nil {
		tui.Println("Could not open", song.Path, ":", err)
		recom.Unplayable(song.Path)
		return again()
	}
	// Keep ctrl and volume: they are what the speaker is playing, so pause
	// and volume keep working across the change.
	log.Printf("player: next %s (%d Hz) via %s", filepath.Base(song.Path), fmtt.SampleRate, via)
	var out beep.Streamer
	shown := why
	if byFade && planned != nil && planned.next == song.Path {
		out = startPlanned(s, fmtt, planned)
		if note := planLine(planned); note != "" {
			shown += " · " + note
		}
	} else if tr != nil {
		tr.beat = false // not the song planned for: a plain crossfade
	}
	setStream(s, fmtt, out)
	begin(song, pick.Src, via, why)
	tui.AddLine(PlayLine(song, shown))

	return streamer
}

// counter passes audio through, counting the samples.
type counter struct {
	s beep.Streamer
	n int
}

func (c *counter) Stream(samples [][2]float64) (int, bool) {
	n, ok := c.s.Stream(samples)
	c.n += n
	// Runs under the speaker lock, like begin and iterator.
	if c == heard && cur.markAt > 0 && c.n >= cur.markAt {
		cur.markAt = 0
		filemanager.MarkPlayed(cur.song.Path, cur.markTime)
	}
	return n, ok
}

// tap keeps the latest samples played (mono), for the visualizer. The
// speaker goroutine writes it on every buffer; the UI reads it. Its lock is
// only held to copy, so the speaker never waits long.
var tap tapRing

type tapRing struct {
	mu    sync.Mutex
	buf   [1 << 14]float64
	head  int // samples written since the start
	at    time.Time
	chunk int // samples in the last write
}

func (t *tapRing) write(s [][2]float64) {
	t.mu.Lock()
	for _, v := range s {
		t.buf[t.head%len(t.buf)] = (v[0] + v[1]) / 2
		t.head++
	}
	t.at, t.chunk = time.Now(), len(s)
	t.mu.Unlock()
}

// Samples fills dst with the samples being heard now, ending at about
// what comes out of the speakers (the speaker reads a buffer ahead of
// what plays). It returns the sample rate, and live is false when nothing
// has played lately (paused, stopped).
func Samples(dst []float64) (rate int, live bool) {
	tap.mu.Lock()
	defer tap.mu.Unlock()
	if speakerRate == 0 || tap.head == 0 {
		return int(speakerRate), false
	}
	rate = int(speakerRate)
	since := time.Since(tap.at)
	// The speaker took the last chunk ahead of time and plays it from then
	// on: what is heard is behind the head by the buffer, less the time
	// since that chunk was taken.
	lag := rate/10 - int(since.Seconds()*float64(rate))
	end := tap.head - max(0, lag)
	end = max(min(end, tap.head), tap.head-len(tap.buf)+len(dst))
	for i := range dst {
		j := end - len(dst) + i
		if j < 0 {
			dst[i] = 0
			continue
		}
		dst[i] = tap.buf[j%len(tap.buf)]
	}
	return rate, since < 250*time.Millisecond
}

func (c *counter) Err() error { return c.s.Err() }

// begin starts recording a play of song.
func begin(song filemanager.Song, src, via, why string) {
	cur.song, cur.src, cur.via, cur.why, cur.start, cur.loops = song, src, via, why, time.Now(), 0
	heard.n = 0
	noFade = false
	playID++
	pending = nil
	armMark(cur.start)
}

// armMark sets the song's last-played time to t once markAfter more of it
// (counted from now, in speaker samples) has been heard.
func armMark(t time.Time) {
	need := int(speakerRate.N(markAfter))
	if seeker != nil && format.SampleRate > 0 {
		// half the song, in speaker samples
		half := int(float64(seeker.Len()) / float64(format.SampleRate) * float64(speakerRate) / 2)
		need = min(need, max(half, 1))
	}
	cur.markAt, cur.markTime = heard.n+need, t
}

// finish records the play in progress: it ended for reason by, at
// decoder sample at. Call it under the speaker lock or after speaker.Clear.
func finish(by string, at int) {
	if cur.song.Path == "" || seeker == nil {
		return
	}
	rate := float64(format.SampleRate)
	tenths := func(x float64) float64 { return math.Round(x*10) / 10 }
	recom.Record(gsp.Event{
		Start:    cur.start,
		End:      time.Now(),
		Path:     cur.song.Path,
		Source:   cur.src,
		Via:      cur.via,
		Length:   tenths(float64(seeker.Len()) / rate),
		At:       tenths(float64(at) / rate),
		Listened: tenths(float64(heard.n) / float64(speakerRate)),
		EndedBy:  by,
		Loops:    cur.loops,
	})
	cur.song = filemanager.Song{}
}

// Shutdown records the play in progress and saves the listening history.
// Call it before the program exits.
func Shutdown() {
	if seeker != nil {
		speaker.Lock()
		finish(endedBy(gsp.Quit))
		speaker.Unlock()
		// Stop the pipeline, so no later song change records a play
		// while the history is being closed.
		speaker.Clear()
	}
	recom.Close()
}

// endedBy is how and where the play in progress ends when it is stopped
// from outside the speaker (by): n may have been pressed while paused, in
// which case iterator has not run yet and the song ended at nextAt. Call it
// under the speaker lock or after speaker.Clear.
func endedBy(by string) (string, int) {
	if nextPressed {
		nextPressed = false
		return gsp.Next, nextAt
	}
	return by, seeker.Position()
}

func SetLoop(l bool) {
	loop = l
}

func GetLoop() bool {
	return loop
}

func Next() {
	if seeker == nil {
		return
	}
	speaker.Lock()
	nextPressed, nextAt = true, seeker.Position()
	seeker.Seek(seeker.Len())
	speaker.Unlock()
}

func ChangeVolume(n float64) {
	if seeker == nil {
		return
	}
	speaker.Lock()
	if v := volume.Volume + n; v < 1 && v >= -6 {
		volume.Volume = v
	}
	speaker.Unlock()
}

// State is what the status line shows.
type State struct {
	Song     filemanager.Song // the song playing; no Path when nothing is
	Why      string           // why it plays: "you picked", "random", "habit, phase 2"...
	Title    string           // "" when nothing is playing
	Pos, Len time.Duration
	Paused   bool
	Loop     bool
	Volume   int // percent of the file's own loudness
}

// Now describes what is playing.
func Now() State {
	st := State{Loop: loop, Volume: int(math.Round(math.Pow(2, volume.Volume) * 100))}
	if seeker == nil {
		return st
	}
	speaker.Lock()
	defer speaker.Unlock()
	rate := format.SampleRate
	st.Song, st.Why = cur.song, cur.why
	st.Title = filemanager.Title(cur.song.Name)
	st.Pos = rate.D(seeker.Position())
	st.Len = rate.D(seeker.Len())
	st.Paused = ctrl.Paused
	st.Volume = int(math.Round(math.Pow(2, volume.Volume) * 100))
	return st
}
