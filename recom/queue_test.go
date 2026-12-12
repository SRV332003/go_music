package recom

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/recom/gsp"
)

// library imports n empty mp3 files into a fresh library.
func library(t *testing.T, n int) []filemanager.Song {
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Cleanups run last-first: save while HOME is still the temp folder, so
	// the background saver has nothing left to write into the real library.
	t.Cleanup(filemanager.Flush)
	dir := filepath.Join(home, "songs")
	os.MkdirAll(dir, 0o777)
	var paths []string
	for i := 0; i < n; i++ {
		p := filepath.Join(dir, fmt.Sprintf("Artist %d - Song %d.mp3", i, i))
		if err := os.WriteFile(p, nil, 0o666); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, p)
	}
	if _, err := filemanager.Import(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	var songs []filemanager.Song
	for _, p := range paths {
		s, ok := filemanager.SongByPath(p)
		if !ok {
			t.Fatalf("%s not imported", p)
		}
		songs = append(songs, s)
	}
	return songs
}

// What UpNext shows is what Next plays: queued songs first, then the songs
// chosen ahead, in order.
func TestUpNextIsWhatPlays(t *testing.T) {
	mode = Random
	defer func() { mode = DefaultMode; queue, ahead, aheadAfter = nil, nil, "" }()
	songs := library(t, 12)
	cur := songs[0]
	q := songs[5]
	Enqueue(q)
	up := UpNext(cur, 4)
	if len(up) != 4 || up[0].Song.Path != q.Path || up[0].Label != "queued" {
		t.Fatalf("UpNext = %+v", up)
	}
	for i, want := range up {
		got := Next(cur)
		if got.Song.Path != want.Song.Path {
			t.Fatalf("Next #%d = %s, UpNext said %s", i, got.Song.Path, want.Song.Path)
		}
		cur = got.Song
	}
}

// A song queued while it was chosen ahead plays once, from the queue.
func TestQueuedSongLeavesAhead(t *testing.T) {
	mode = Random
	defer func() { mode = DefaultMode; queue, ahead, aheadAfter = nil, nil, "" }()
	songs := library(t, 8)
	up := UpNext(songs[0], 3)
	Enqueue(up[1].Song)
	seen := map[string]int{}
	for _, p := range UpNext(songs[0], 4) {
		seen[p.Song.Path]++
	}
	if seen[up[1].Song.Path] != 1 {
		t.Errorf("queued song shows %d times in up next", seen[up[1].Song.Path])
	}
}

// In a small library the songs chosen ahead are still not the one playing
// (while others are left).
func TestAheadAvoidsCurrent(t *testing.T) {
	mode = Random
	defer func() { mode = DefaultMode; queue, ahead, aheadAfter = nil, nil, "" }()
	songs := library(t, 4)
	for i := 0; i < 50; i++ {
		ahead, aheadAfter = nil, ""
		for _, p := range UpNext(songs[0], 3) {
			if p.Song.Path == songs[0].Path {
				t.Fatal("the song playing is up next")
			}
		}
	}
}

// When every song was played lately (a small library), up next still never
// lists a song twice or the one playing.
func TestUpNextNoRepeatsWhenAllRecent(t *testing.T) {
	mode = Random
	defer func() { mode = DefaultMode; queue, ahead, aheadAfter, recent = nil, nil, "", nil }()
	songs := library(t, 5)
	for i := 0; i < 50; i++ {
		recent = nil
		for _, s := range songs {
			recent = append(recent, s.Path)
		}
		ahead, aheadAfter = nil, ""
		seen := map[string]bool{songs[0].Path: true}
		for _, p := range UpNext(songs[0], 3) {
			if seen[p.Song.Path] {
				t.Fatalf("%s shows twice (or is playing)", p.Song.Path)
			}
			seen[p.Song.Path] = true
		}
	}
}

// Recommendations come from the history only (never random), skip the
// song playing and the queued ones, and do not change what Next plays.
func TestRecommend(t *testing.T) {
	songs := library(t, 8)
	t0 := time.Now().Add(-24 * time.Hour)
	var evs []gsp.Event
	// Several sessions of the same order: 0 1 2 3.
	for s := 0; s < 8; s++ {
		for i := 0; i < 4; i++ {
			start := t0.Add(time.Duration(s)*2*time.Hour + time.Duration(i)*4*time.Minute)
			evs = append(evs, gsp.Event{Path: songs[i].Path, Start: start, End: start.Add(3 * time.Minute),
				Source: gsp.User, Via: gsp.ViaHabit, Length: 180, Listened: 180, EndedBy: gsp.Finished})
		}
	}
	mu.Lock()
	model, session, recent, queue, ahead, aheadAfter = gsp.Build(evs), nil, nil, nil, nil, ""
	mu.Unlock()
	t.Cleanup(func() { mu.Lock(); model, queue, ahead, aheadAfter = gsp.Build(nil), nil, nil, ""; mu.Unlock() })

	Enqueue(songs[2])
	before := UpNext(songs[0], 3)
	recs := Recommend(songs[0], 3)
	if len(recs) == 0 {
		t.Fatal("no recommendations from a history with a clear habit")
	}
	if recs[0].Song.Path != songs[1].Path {
		t.Errorf("first recommendation %s, want the habit %s", recs[0].Song.Path, songs[1].Path)
	}
	for _, r := range recs {
		if r.Via == gsp.ViaRandom {
			t.Errorf("random recommendation %+v", r)
		}
		if r.Song.Path == songs[0].Path || r.Song.Path == songs[2].Path {
			t.Errorf("recommended the song playing or a queued one: %s", r.Song.Path)
		}
	}
	after := UpNext(songs[0], 3)
	for i := range before {
		if before[i].Song.Path != after[i].Song.Path {
			t.Fatal("recommending changed what plays next")
		}
	}
}
