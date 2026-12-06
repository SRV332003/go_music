package player

import (
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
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
	start time.Time
	loops int
}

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
func Play(song filemanager.Song) error { return play(song, gsp.User, "") }

// PlayRandom plays a song the player picked at random (the r key).
func PlayRandom(song filemanager.Song) error { return play(song, gsp.Auto, gsp.ViaRandom) }

func play(song filemanager.Song, src, via string) error {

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
	setStream(s, fmtt)
	fresh, nextPressed = true, false
	ctrl.Streamer, ctrl.Paused = beep.Iterate(iterator), false
	begin(song, src, via)
	speaker.Play(volume)

	why := "you picked"
	if src == gsp.Auto {
		why = "random"
	}
	tui.Println(tui.Accent.Sprint("▶ ") + filemanager.Title(song.Name) + "  " + tui.Dim.Sprint(why))

	return nil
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
// resamples it if the speaker's rate differs from the file's.
func setStream(s beep.StreamSeekCloser, fmtt beep.Format) {
	if seeker != nil {
		seeker.Close()
	}
	seeker, format = s, fmtt
	var out beep.Streamer = s
	if fmtt.SampleRate != speakerRate {
		log.Printf("player: resampling %d Hz to %d Hz", fmtt.SampleRate, speakerRate)
		out = beep.Resample(4, fmtt.SampleRate, speakerRate, s)
	}
	heard = &counter{s: out}
	streamer = heard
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
	if loop && !byUser {
		cur.loops++
		filemanager.MarkPlayed(cur.song.Path, time.Now())
		seeker.Seek(0)
		return streamer
	}

	at, by := seeker.Len(), gsp.Finished
	if byUser {
		at, by = nextAt, gsp.Next
	}
	prev, prevSrc, prevVia := cur.song, cur.src, cur.via
	finish(by, at)

	song, via, why := recom.Next(prev)
	if song.Path == "" { // empty library: keep playing the current song
		seeker.Seek(0)
		begin(prev, prevSrc, prevVia)
		return streamer
	}
	s, fmtt, err := openSong(song.Path)
	if err != nil {
		tui.Println("Could not open", song.Path, ":", err)
		recom.Unplayable(song.Path)
		seeker.Seek(0) // keep playing the current song
		begin(prev, prevSrc, prevVia)
		return streamer
	}
	// Keep ctrl and volume: they are what the speaker is playing, so pause
	// and volume keep working across the change.
	log.Printf("player: next %s (%d Hz) via %s", filepath.Base(song.Path), fmtt.SampleRate, via)
	setStream(s, fmtt)
	begin(song, gsp.Auto, via)
	tui.Println(tui.Accent.Sprint("▶ ") + filemanager.Title(song.Name) + "  " + tui.Dim.Sprint(why))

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
	return n, ok
}

func (c *counter) Err() error { return c.s.Err() }

// begin starts recording a play of song.
func begin(song filemanager.Song, src, via string) {
	cur.song, cur.src, cur.via, cur.start, cur.loops = song, src, via, time.Now(), 0
	heard.n = 0
	filemanager.MarkPlayed(song.Path, cur.start)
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
	Title    string // "" when nothing is playing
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
	st.Title = filemanager.Title(cur.song.Name)
	st.Pos = rate.D(seeker.Position())
	st.Len = rate.D(seeker.Len())
	st.Paused = ctrl.Paused
	st.Volume = int(math.Round(math.Pow(2, volume.Volume) * 100))
	return st
}
