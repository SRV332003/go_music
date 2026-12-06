package player

import (
	"fmt"
	"log"
	"os"
	"time"

	"github.com/fatih/color"
	"github.com/gopxl/beep"
	"github.com/gopxl/beep/effects"
	"github.com/gopxl/beep/mp3"
	"github.com/gopxl/beep/speaker"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/recom"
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
var volume = &effects.Volume{Streamer: ctrl, Base: 2}

// fresh makes the first iterator call after Play start the song instead of
// treating it as the end of one.
var fresh bool

// While a pipeline is playing, all the variables above are read on the
// speaker goroutine (by iterator), so change them only under speaker.Lock
// or after speaker.Clear. seeker is nil until the first song is played.

func Play(song filemanager.Song) error {

	if song.Path == "" {
		fmt.Println("Song not found")
		return fmt.Errorf("song not found")
	}

	s, fmtt, err := openSong(song.Path)
	if err != nil {
		fmt.Println("Could not open", song.Path, ":", err)
		return err
	}

	// Stop the old pipeline first, so its iterator can no longer run while
	// the globals change.
	speaker.Clear()

	// The speaker can only be initialised once (later Init calls fail), so
	// it keeps the first song's rate and other songs are resampled to it.
	if speakerRate == 0 {
		if err := speaker.Init(fmtt.SampleRate, fmtt.SampleRate.N(time.Second/10)); err != nil {
			s.Close()
			fmt.Println("Could not open audio output:", err)
			return err
		}
		speakerRate = fmtt.SampleRate
	}

	setStream(s, fmtt)
	fresh = true
	ctrl.Streamer, ctrl.Paused = beep.Iterate(iterator), false
	speaker.Play(volume)

	fmt.Println("Playing", song.ID, "\b..", song.Name)
	// filemanager.UpdateUsage(song)

	return nil
}

func PausePlay() {
	if seeker == nil {
		fmt.Println("\rNothing is playing")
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
		log.Println(err)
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
	streamer = s
	if fmtt.SampleRate != speakerRate {
		streamer = beep.Resample(4, fmtt.SampleRate, speakerRate, s)
	}
}

// iterator runs on the speaker goroutine, under the speaker lock, each time
// the current stream ends.
func iterator() beep.Streamer {

	if fresh || loop {
		fresh = false
		seeker.Seek(0)
		return streamer
	}

	song := recom.PlayRandom()
	if song.Path == "" { // empty library: keep playing the current song
		seeker.Seek(0)
		return streamer
	}
	s, fmtt, err := openSong(song.Path)
	if err != nil {
		fmt.Println("\rCould not open", song.Path, ":", err)
		seeker.Seek(0) // keep playing the current song
		return streamer
	}
	// Keep ctrl and volume: they are what the speaker is playing, so pause
	// and volume keep working across the change.
	setStream(s, fmtt)
	fmt.Println("\rPlaying", song)
	fmt.Print(color.CyanString("dhvani > "))

	return streamer
}

func init() {
	loop = true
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
