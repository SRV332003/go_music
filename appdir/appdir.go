// Package appdir is the folder the player keeps everything in: settings,
// the song library and the listening history. It is ~/.go_music.
package appdir

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

// home is read on each use (it is cheap), so tests can point HOME elsewhere.
func home() string {
	h, _ := os.UserHomeDir()
	return h
}

// Dir is ~/.go_music.
func Dir() string { return filepath.Join(home(), ".go_music") }

// Path is the file name inside Dir.
func Path(name string) string { return filepath.Join(Dir(), name) }

// oldDir is where versions before 1.4 kept their files.
func oldDir() string { return filepath.Join(home(), ".config", "dhvani") }

// Migrate moves ~/.config/dhvani to ~/.go_music when only the old folder
// exists, so settings, the alias and the history are kept. main calls it
// before anything reads a setting. Problems are logged and the player starts
// with the new folder.
func Migrate() {
	if _, err := os.Stat(Dir()); !errors.Is(err, fs.ErrNotExist) {
		return
	}
	if info, err := os.Stat(oldDir()); err != nil || !info.IsDir() {
		return
	}
	if err := os.Rename(oldDir(), Dir()); err != nil {
		log.Printf("Could not move %s to %s: %v", oldDir(), Dir(), err)
		return
	}
	log.Printf("Moved %s to %s.", oldDir(), Dir())
}
