package player

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/gopxl/beep"

	"github.com/SRV332003/go_music/filemanager"
)

// A song's last-played time is set only once markAfter of it was heard
// (half the song when it is short), and to when the play started.
func TestLastPlayedAfterThirtySeconds(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	const rate = 1000
	defer func() { seeker, cut, cur.song, cur.markAt = nil, nil, filemanager.Song{}, 0 }()
	speakerRate, format = rate, beep.Format{SampleRate: rate, NumChannels: 2, Precision: 2}

	for _, c := range []struct {
		name string
		len  int // samples
		need int // samples heard before it counts
	}{{"long", 200 * rate, 30 * rate}, {"short", 40 * rate, 20 * rate}} {
		song := filemanager.AddSong(filepath.Join(t.TempDir(), c.name+".mp3"))
		setStream(&tone{v: 1, n: c.len}, format, nil)
		begin(song, "user", "", "")
		start := cur.start
		played := func() time.Time { s, _ := filemanager.SongByPath(song.Path); return s.LastPlayed }

		buf := make([][2]float64, 500)
		for heard.n+len(buf) < c.need {
			streamer.Stream(buf)
		}
		if !played().IsZero() {
			t.Fatalf("%s: marked played after %d of %d samples", c.name, heard.n, c.need)
		}
		streamer.Stream(buf)
		if got := played(); !got.Equal(start) {
			t.Errorf("%s: last played %v after %d samples, want %v", c.name, got, heard.n, start)
		}
	}
}
