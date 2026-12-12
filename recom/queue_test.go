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
	defer func() { mode = DefaultMode; queue, qpos, ahead, aheadAfter = nil, -1, nil, "" }()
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
	defer func() { mode = DefaultMode; queue, qpos, ahead, aheadAfter = nil, -1, nil, "" }()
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
	defer func() { mode = DefaultMode; queue, qpos, ahead, aheadAfter = nil, -1, nil, "" }()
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

// The queue is a list: playing moves a place through it and keeps the
// songs; a song still to play is queued once; edits keep the place.
func TestQueueList(t *testing.T) {
	defer func() { queue, qpos, ahead, aheadAfter = nil, -1, nil, "" }()
	songs := library(t, 6)
	for i, s := range songs[:4] {
		if n, added := Enqueue(s); n != i+1 || !added {
			t.Fatalf("Enqueue(%d) = %d, %v", i, n, added)
		}
	}
	if n, added := Enqueue(songs[2]); n != 3 || added {
		t.Fatalf("Enqueue again = %d, %v; want 3, false", n, added)
	}
	want := func(place int, idx ...int) {
		t.Helper()
		q, at := Queue()
		ok := at == place && len(q) == len(idx)
		for i := 0; ok && i < len(idx); i++ {
			ok = q[i].Path == songs[idx[i]].Path
		}
		if !ok {
			var got []string
			for _, s := range q {
				got = append(got, filepath.Base(s.Path))
			}
			t.Fatalf("queue = %v at %d, want songs %v at %d", got, at, idx, place)
		}
	}
	next := func(j int) {
		t.Helper()
		if p := Next(songs[5]); p.Song.Path != songs[j].Path || p.Via != ViaQueue {
			t.Fatalf("Next = %s (%s), want song %d", filepath.Base(p.Song.Path), p.Via, j)
		}
	}
	want(0, 0, 1, 2, 3)
	next(0)
	next(1)
	want(2, 0, 1, 2, 3) // played songs stay

	// A played song queued again moves to the end, to play again.
	if n, added := Enqueue(songs[0]); n != 4 || !added {
		t.Fatalf("Enqueue played = %d, %v; want 4, true", n, added)
	}
	want(1, 1, 2, 3, 0)

	// Moving keeps the place on the song played last.
	if to := MoveQueued(4, 1); to != 1 {
		t.Fatalf("MoveQueued(4, 1) = %d", to)
	}
	want(2, 0, 1, 2, 3)
	MoveQueued(2, 4) // the song played last goes to the end: nothing left after it
	want(4, 0, 2, 3, 1)
	MoveQueued(4, 2)
	want(2, 0, 1, 2, 3)

	// Removing the song played last: the one after it still plays next.
	if s, ok := Unqueue(2); !ok || s.Path != songs[1].Path {
		t.Fatalf("Unqueue(2) = %v, %v", s.Path, ok)
	}
	want(1, 0, 2, 3)
	next(2)

	// Playing a queued song jumps there; the rest follows.
	if s, ok := PlayQueued(1); !ok || s.Path != songs[0].Path {
		t.Fatalf("PlayQueued(1) = %v, %v", s.Path, ok)
	}
	next(2)
	next(3)
	if p := Next(songs[5]); p.Via == ViaQueue {
		t.Fatalf("after the queue's end Next = %+v, want a pick", p)
	}
	want(3, 0, 2, 3)
	if UpNext(songs[5], 1)[0].Via == ViaQueue {
		t.Fatal("UpNext should not list played queue songs")
	}
	if n := ClearPlayed(); n != 2 {
		t.Fatalf("ClearPlayed = %d, want 2", n)
	}
	want(1, 3)
	if MoveQueued(5, 1) != 0 || MoveQueued(0, 1) != 0 {
		t.Fatal("MoveQueued of no song should be 0")
	}
}
