package recom

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/recom/gsp"
)

// A renamed song keeps its plays, its place in the queue and its place
// among the songs chosen ahead.
func TestMovedFollowsSong(t *testing.T) {
	mode = Random
	defer func() {
		mode = DefaultMode
		queue, qpos, ahead, aheadAfter, events, session, recent = nil, -1, nil, "", nil, nil, nil
	}()
	songs := library(t, 6)
	s := songs[2]
	now := time.Now()
	events = []gsp.Event{{Start: now, End: now, Path: s.Path}, {Start: now, End: now, Path: songs[1].Path}}
	session, recent = []string{s.Path}, []string{s.Path}
	Enqueue(s)
	ahead, aheadAfter = []Pick{{Song: s}}, s.Path

	to := filepath.Join(filepath.Dir(s.Path), "Renamed.mp3")
	if err := os.Rename(s.Path, to); err != nil {
		t.Fatal(err)
	}
	filemanager.Moved(s.Path, to)
	Moved(s.Path, to)

	if events[0].Path != to || events[1].Path != songs[1].Path {
		t.Errorf("events = %+v", events)
	}
	if session[0] != to || recent[0] != to || aheadAfter != to {
		t.Errorf("session %v, recent %v, aheadAfter %s", session, recent, aheadAfter)
	}
	if queue[0].Path != to || queue[0].Name != "Renamed.mp3" || ahead[0].Song.Path != to {
		t.Errorf("queue %+v, ahead %+v", queue, ahead)
	}
	if n := QueuedAt(to); n != 1 {
		t.Errorf("QueuedAt = %d", n)
	}
}

func TestMovePathsRewritesHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.jsonl")
	lines := `{"t":"2026-12-01T10:00:00Z","path":"/m/a.mp3","src":"user","len":3,"heard":3}
not json
{"t":"2026-12-01T10:05:00Z","path":"/m/b.mp3","src":"auto"}
`
	if err := os.WriteFile(path, []byte(lines), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := movePaths(path, "/m/a.mp3", "/m/c.mp3"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	got := strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
	if len(got) != 3 || !strings.Contains(got[0], `"path":"/m/c.mp3"`) || got[1] != "not json" ||
		got[2] != `{"t":"2026-12-01T10:05:00Z","path":"/m/b.mp3","src":"auto"}` {
		t.Errorf("history now:\n%s", b)
	}
	evs, bad, err := readHistory(path)
	if err != nil || bad != 1 || len(evs) != 2 || evs[0].Path != "/m/c.mp3" || evs[0].Listened != 3 {
		t.Errorf("readHistory = %+v, %d, %v", evs, bad, err)
	}
	if err := movePaths(filepath.Join(t.TempDir(), "none"), "a", "b"); err != nil {
		t.Errorf("missing file: %v", err)
	}
}
