package filemanager

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestNewPath(t *testing.T) {
	setup(t)
	Load()
	a, _ := SongByPath(filepath.Join(MusicDir, "a.mp3"))
	touch(t, filepath.Join(MusicDir, "b.mp3"))

	for _, c := range []struct{ name, want string }{
		{"New name", "New name.mp3"},
		{"  spaced.mp3 ", "spaced.mp3"},
		{"Upper.MP3", "Upper.MP3"},
		{"A", "A.mp3"}, // a case-only rename is a rename, even on a case-insensitive disk
	} {
		got, err := NewPath(a, c.name)
		if err != nil || got != filepath.Join(MusicDir, c.want) {
			t.Errorf("NewPath(%q) = %q, %v; want %s", c.name, got, err, c.want)
		}
	}
	if _, err := NewPath(a, "a"); !errors.Is(err, ErrSameName) {
		t.Errorf("same name: %v", err)
	}
	for _, bad := range []string{"", "  ", ".mp3", "b", "x/y", `x\y`, "x\ty"} {
		if p, err := NewPath(a, bad); err == nil {
			t.Errorf("NewPath(%q) = %q, want an error", bad, p)
		}
	}
}

func TestMovedKeepsSong(t *testing.T) {
	setup(t)
	Load()
	old := filepath.Join(MusicDir, "a.mp3")
	played := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	MarkPlayed(old, played)
	before, _ := SongByPath(old)
	to := filepath.Join(MusicDir, "renamed.mp3")
	touch(t, to) // the file was renamed on disk
	s, ok := Moved(old, to)
	if !ok || s.ID != before.ID || s.Name != "renamed.mp3" || s.Path != to || !s.LastPlayed.Equal(played) {
		t.Fatalf("Moved = %+v, %v", s, ok)
	}
	if _, ok := SongByPath(old); ok {
		t.Error("the old path is still in the library")
	}
	if _, ok := Moved(old, to); ok {
		t.Error("moving a path not in the library worked")
	}
	reload()
	if s, ok := SongByPath(to); !ok || !s.LastPlayed.Equal(played) {
		t.Errorf("after a restart: %+v, %v", s, ok)
	}
}
