package filemanager

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// setup points the library at a fresh home folder with ~/Music holding a.mp3.
func setup(t *testing.T) (home string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	old := MusicDir
	MusicDir = filepath.Join(home, "Music")
	t.Cleanup(func() { MusicDir = old })
	// Cleanups run last-first: save while HOME is still the temp folder, so
	// the background saver has nothing left to write into the real library.
	t.Cleanup(Flush)
	mutex.Lock()
	setFiles(nil)
	folders, offline = nil, nil
	mutex.Unlock()
	touch(t, filepath.Join(MusicDir, "a.mp3"))
	return home
}

// reload is a restart: pending changes are saved, then the library is read.
func reload() {
	Flush()
	Load()
}

func touch(t *testing.T, p string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, nil, 0o666); err != nil {
		t.Fatal(err)
	}
}

func names() map[string]bool {
	mutex.Lock()
	defer mutex.Unlock()
	m := map[string]bool{}
	for i, s := range files {
		if s.ID != i {
			panic("ids out of step")
		}
		m[s.Name] = true
	}
	return m
}

func TestImportPersistsAndForget(t *testing.T) {
	home := setup(t)
	other := filepath.Join(home, "ext", "My Songs")
	touch(t, filepath.Join(other, "b.mp3"))
	touch(t, filepath.Join(other, "sub", "c.MP3"))
	touch(t, filepath.Join(other, "notes.txt"))

	reload()
	if got := names(); len(got) != 1 || !got["a.mp3"] {
		t.Fatalf("after first load: %v", got)
	}
	r, err := Import(context.Background(), other)
	if err != nil || r.Added != 2 || r.Total != 3 {
		t.Fatalf("import: %+v %v", r, err)
	}
	// Importing again adds nothing; a deleted file goes away.
	os.Remove(filepath.Join(other, "b.mp3"))
	if r, _ = Import(context.Background(), other); r.Added != 0 || r.Removed != 1 {
		t.Fatalf("reimport: %+v", r)
	}

	// The library survives a restart without rescanning the other folder.
	touch(t, filepath.Join(other, "d.mp3")) // not imported until /import
	reload()
	if got := names(); len(got) != 2 || !got["a.mp3"] || !got["c.MP3"] {
		t.Fatalf("after reload: %v", got)
	}

	if _, err := Forget(MusicDir); err == nil {
		t.Fatal("forgetting ~/Music should fail")
	}
	if n, err := Forget(other); err != nil || n != 1 {
		t.Fatalf("forget: %d %v", n, err)
	}
	reload()
	if got := names(); len(got) != 1 || len(Folders()) != 1 {
		t.Fatalf("after forget + reload: %v %v", got, Folders())
	}
}

func TestUnreachableFolderIsKept(t *testing.T) {
	home := setup(t)
	drive := filepath.Join(home, "drive")
	touch(t, filepath.Join(drive, "x.mp3"))
	reload()
	if _, err := Import(context.Background(), drive); err != nil {
		t.Fatal(err)
	}
	// Unplug the drive: its song is hidden but stays in the library file.
	moved := drive + ".away"
	if err := os.Rename(drive, moved); err != nil {
		t.Fatal(err)
	}
	reload()
	if got := names(); got["x.mp3"] {
		t.Fatalf("offline song is playable: %v", got)
	}
	if FolderSongs(drive) != 1 {
		t.Fatal("offline song was dropped")
	}
	// Plug it back in: the next start shows it again.
	os.Rename(moved, drive)
	reload()
	if got := names(); !got["x.mp3"] {
		t.Fatalf("song did not come back: %v", got)
	}
}

func TestOldConfigIsMigrated(t *testing.T) {
	home := setup(t)
	old := filepath.Join(home, "OldMusic")
	touch(t, filepath.Join(old, "o.mp3"))
	touch(t, filepath.Join(home, ".go_music", "config.cnf"))
	os.WriteFile(filepath.Join(home, ".go_music", "config.cnf"), []byte(old+"\n"), 0o666)
	reload()
	if got := names(); !got["o.mp3"] || !got["a.mp3"] {
		t.Fatalf("old music folder not imported: %v", got)
	}
	if _, err := os.Stat(filepath.Join(home, ".go_music", "config.cnf")); err == nil {
		t.Fatal("config.cnf was not removed")
	}
}

func TestLastPlayedIsSaved(t *testing.T) {
	setup(t)
	reload()
	s := Matches("a", 1)[0]
	if !s.LastPlayed.IsZero() {
		t.Fatal("new song has a last played time")
	}
	when := time.Date(2026, 12, 6, 21, 30, 0, 0, time.UTC)
	MarkPlayed(s.Path, when)
	MarkPlayed("/not/in/library.mp3", when) // ignored
	reload()
	if got := Matches("a", 1)[0].LastPlayed; !got.Equal(when) {
		t.Fatalf("last played after restart = %v, want %v", got, when)
	}
	// A rescan keeps it.
	if _, err := Import(context.Background(), MusicDir); err != nil {
		t.Fatal(err)
	}
	reload()
	if got := Matches("a", 1)[0].LastPlayed; !got.Equal(when) {
		t.Fatalf("last played after rescan = %v", got)
	}
}
