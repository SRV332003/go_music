package filemanager

import (
	"errors"
	"fmt"
	"io/fs"
	"log"

	"math/rand"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/SRV332003/go_music/models"

	"golang.org/x/term"
)

type Song = models.Song

func LenFiles() int {
	mutex.Lock()
	defer mutex.Unlock()
	return len(files)
}

// files is the library. It is changed only on the main goroutine (cd, adding
// a download), but GetRandom also reads it from the speaker goroutine, so
// changes and cross-goroutine reads hold mutex.
var files []Song
var byPath = map[string]int{} // path -> index in files
var mutex sync.Mutex

var userDir, _ = os.UserHomeDir()
var configFile = path.Join(userDir, ".config", "dhvani", "config.cnf")
var configDir = path.Join(userDir, ".config", "dhvani")

// ConfigDir is the folder of the player's settings and listening history.
func ConfigDir() string { return configDir }

var MusicDir string
var defaultMusicDir = path.Join(userDir, "Music")

func init() {

	MusicDir = defaultMusicDir
	b, err := os.ReadFile(configFile)

	if errors.Is(err, fs.ErrNotExist) {
		if err := writeConfig(MusicDir); err != nil {
			log.Println("Could not create the config file:", err)
		} else {
			log.Println("Config file created.")
		}
	} else if err != nil {
		log.Println("Could not read the config file, using", MusicDir, ":", err)
	} else {
		// Editors often add a trailing newline; an empty file means default.
		if dir := strings.TrimSpace(string(b)); dir != "" {
			MusicDir = dir
		}
		log.Println("Music dir from config file:", MusicDir)
	}

	// A missing default dir is created; any other missing dir is reported
	// and the library starts empty, so the user can still `cd` elsewhere.
	if MusicDir == defaultMusicDir {
		os.MkdirAll(MusicDir, 0777)
	}
	if err := checkDir(MusicDir); err != nil {
		fmt.Println(err, "- use `:cd <folder>` to choose your music folder.")
		return
	}
	refreshList()
}

// writeConfig saves dir as the music dir in the config file.
func writeConfig(dir string) error {
	if err := os.MkdirAll(configDir, 0777); err != nil {
		return err
	}
	return os.WriteFile(configFile, []byte(dir), 0666)
}

// checkDir returns an error unless dir is an existing directory.
func checkDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("music folder %q not found", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a folder", dir)
	}
	return nil
}

func ListFiles() {
	if len(files) == 0 {
		fmt.Println("No songs in", MusicDir)
		return
	}
	// One 40-column entry per column that fits; at least one, also when the
	// width is unknown (not a terminal) or narrower than 40.
	n := 1
	if cols, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
		n = max(1, cols/40)
	}
	count := 0
	for _, song := range files {
		count += 1
		if count%n == 0 {
			fmt.Println(song)
		} else {
			fmt.Print(song, "\t")
		}
	}
	if count%n != 0 {
		fmt.Println()
	}
}

func GetSongByID(id int) Song {
	mutex.Lock()
	defer mutex.Unlock()
	return songByID(id)
}

// songByID is GetSongByID for callers that hold mutex.
func songByID(id int) Song {
	if id < len(files) && id > -1 {
		return files[id]
	}
	return Song{}
}

// songName is the display name for a song file in the library.
func songName(path string) string {
	return strings.TrimSpace(strings.ReplaceAll(filepath.Base(path), "00 - ", ""))
}

// AddSong adds the song file at path to the library, or returns the existing
// entry if it is already there (e.g. the same video downloaded again).
func AddSong(path string) Song {
	mutex.Lock()
	defer mutex.Unlock()
	for _, s := range files {
		if s.Path == path {
			return s
		}
	}
	s := Song{ID: len(files), Name: songName(path), Path: path}
	files = append(files, s)
	byPath[path] = s.ID
	return s
}

// SongByPath returns the library's song at path, if it is in the library.
// It is called from the speaker goroutine.
func SongByPath(path string) (Song, bool) {
	mutex.Lock()
	defer mutex.Unlock()
	i, ok := byPath[path]
	if !ok {
		return Song{}, false
	}
	return files[i], true
}

// GetRandom returns a random song, or an empty Song if the library is empty.
// It is called from the speaker goroutine.
func GetRandom() Song {
	mutex.Lock()
	defer mutex.Unlock()
	if len(files) == 0 {
		return Song{}
	}
	return songByID(rand.Intn(len(files)))
}

// SetMusicDir makes dir the music folder, saves it in the config and
// rescans the library. "default" means ~/Music, and a leading ~ is the home
// folder. Problems are printed and leave the current folder unchanged.
func SetMusicDir(dir string) {

	if dir == "default" {
		dir = defaultMusicDir
	} else if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		dir = filepath.Join(userDir, dir[1:])
	}
	if dir == "" {
		return
	}
	// Save an absolute path, so the config works from any working directory.
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}

	if err := checkDir(dir); err != nil {
		fmt.Println(err)
		return
	}
	if dir == MusicDir {
		return
	}

	if err := writeConfig(dir); err != nil {
		fmt.Println("Could not save the music folder:", err)
		return
	}
	MusicDir = dir
	refreshList()
	fmt.Println(len(files), "songs in", dir)
}

// refreshList rescans MusicDir for mp3 files. Entries that cannot be read
// are skipped (and logged) rather than aborting the scan.
func refreshList() {
	mutex.Lock()
	defer mutex.Unlock()

	files = nil
	byPath = map[string]int{}

	err := filepath.WalkDir(MusicDir, func(path string, d fs.DirEntry, err error) error {

		if err != nil {
			log.Println("Skipping", path, ":", err)
			if d != nil && d.IsDir() && path != MusicDir {
				return fs.SkipDir
			}
			return nil
		}

		if !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".mp3") {

			song := Song{ID: len(files), Name: songName(path), Path: path}

			fmt.Println(song)
			files = append(files, song)
			byPath[path] = song.ID
		}

		return nil
	})
	if err != nil {
		log.Println("Could not scan", MusicDir, ":", err)
	}

}
