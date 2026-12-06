// Package filemanager is the song library: the songs of every imported
// folder, kept in ~/.go_music/library.json so the player remembers them
// between runs.
package filemanager

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SRV332003/go_music/appdir"
	"github.com/SRV332003/go_music/models"
	"github.com/SRV332003/go_music/tui"
)

type Song = models.Song

// The library. files is changed on the UI goroutine and by a running import,
// and read from the speaker goroutine (GetRandom, SongByPath), so every use
// holds mutex. IDs are indices into files, renumbered when songs go away.
var (
	mutex   sync.Mutex
	files   []Song
	byPath  = map[string]int{} // path -> index in files
	folders []string           // imported folders, absolute paths
	// offline are songs of folders that were not reachable at startup (an
	// unplugged drive). They are not played, but kept in the library file
	// until their folder is imported again or forgotten.
	offline []dbSong
)

var userDir, _ = os.UserHomeDir()

// ConfigDir is the folder of the player's settings, library and history.
func ConfigDir() string { return appdir.Dir() }

// MusicDir is ~/Music: imported at every start, and where downloads go.
var MusicDir = filepath.Join(userDir, "Music")

// ErrCanceled is returned by Import when its context is canceled.
var ErrCanceled = errors.New("import canceled")

func LenFiles() int {
	mutex.Lock()
	defer mutex.Unlock()
	return len(files)
}

// Folders returns the imported folders.
func Folders() []string {
	mutex.Lock()
	defer mutex.Unlock()
	return append([]string(nil), folders...)
}

// EmptyMessage is what to say when the library has no songs.
func EmptyMessage() string {
	return "No songs yet. Add a folder with /import <folder>, or download one."
}

// Load reads the library file, drops songs whose files are gone, and imports
// ~/Music (creating it if missing). main calls it once at startup, after
// handling flags such as --version that must not touch the library.
func Load() {
	if err := os.MkdirAll(MusicDir, 0o777); err != nil {
		log.Println("Could not create", MusicDir, ":", err)
	}

	d, err := readDB()
	fresh := errors.Is(err, fs.ErrNotExist)
	if err != nil && !fresh {
		// Keep the unreadable file for the user instead of overwriting it.
		bad := dbFile() + ".bad"
		os.Rename(dbFile(), bad)
		tui.Printf("Could not read the library (%v); it was kept as %s and a new one started.\n", err, bad)
	}
	loadDB(d)

	if fresh {
		log.Println("Creating the library", dbFile())
		migrateOldConfig()
	}
	if _, err := Import(context.Background(), MusicDir); err != nil {
		tui.Println("Could not import", MusicDir, ":", err)
		mutex.Lock()
		changed()
		mutex.Unlock()
	}
	Flush() // the file is up to date once the player starts
	log.Printf("Library: %d songs from %d folders", LenFiles(), len(Folders()))
}

// loadDB fills the library from d. Songs of reachable folders whose files
// are gone are dropped; songs of unreachable folders go to offline.
func loadDB(d db) {
	mutex.Lock()
	defer mutex.Unlock()
	folders, offline = nil, nil
	reachable := map[string]bool{}
	for _, f := range d.Folders {
		if !hasFolder(f) {
			folders = append(folders, f)
			reachable[f] = checkDir(f) == nil
			if !reachable[f] {
				log.Printf("Folder %s is not reachable; its songs are hidden until it is back", f)
			}
		}
	}
	var songs []Song
	gone := 0
	for _, s := range d.Songs {
		if f := folderOf(s.Path); f != "" && !reachable[f] {
			offline = append(offline, s)
			continue
		}
		if _, err := os.Stat(s.Path); err != nil {
			gone++
			continue
		}
		song := Song{Name: s.Name, Path: s.Path}
		if s.LastPlayed != nil {
			song.LastPlayed = *s.LastPlayed
		}
		songs = append(songs, song)
	}
	if gone > 0 {
		log.Printf("Library: %d songs whose files are gone were removed", gone)
	}
	setFiles(songs)
}

// migrateOldConfig imports the music folder that versions before the
// library kept in config.cnf, when it is not ~/Music, then deletes the file.
func migrateOldConfig() {
	cfg := appdir.Path("config.cnf")
	b, err := os.ReadFile(cfg)
	if err != nil {
		return
	}
	if dir := strings.TrimSpace(string(b)); dir != "" && filepath.Clean(dir) != MusicDir {
		if r, err := Import(context.Background(), dir); err != nil {
			log.Printf("Could not import the old music folder %s: %v", dir, err)
			return
		} else {
			log.Printf("Imported the old music folder %s (%d songs)", r.Dir, r.Added)
		}
	}
	os.Remove(cfg)
}

// ResolveDir turns what the user typed into an absolute folder path: "~" is
// the home folder, "default" is ~/Music, relative paths are from the working
// directory. It does not check the folder.
func ResolveDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "default" {
		return MusicDir
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		dir = filepath.Join(userDir, dir[1:])
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	return filepath.Clean(dir)
}

// checkDir returns an error unless dir is an existing directory.
func checkDir(dir string) error {
	info, err := os.Stat(dir)
	if err != nil {
		return fmt.Errorf("folder %q not found", dir)
	}
	if !info.IsDir() {
		return fmt.Errorf("%q is not a folder", dir)
	}
	return nil
}

// ImportResult is what an import changed.
type ImportResult struct {
	Dir     string // the folder, absolute
	Added   int    // songs new to the library
	Removed int    // songs of this folder whose files are gone
	Total   int    // songs in the library afterwards
}

// Import adds the .mp3 files under dir (recursively) to the library and
// remembers dir. Importing a folder again picks up new files and drops the
// songs whose files are gone. The folder is walked without holding the
// library lock, so it may run on any goroutine; canceling ctx stops it with
// ErrCanceled and changes nothing.
func Import(ctx context.Context, dir string) (ImportResult, error) {
	dir = ResolveDir(dir)
	if dir == "" {
		return ImportResult{}, errors.New("no folder given")
	}
	if err := checkDir(dir); err != nil {
		return ImportResult{}, err
	}
	found, err := scan(ctx, dir)
	if err != nil {
		return ImportResult{}, err
	}

	mutex.Lock()
	defer mutex.Unlock()
	res := ImportResult{Dir: dir}
	in := make(map[string]bool, len(found))
	for _, p := range found {
		in[p] = true
	}
	var songs []Song
	for _, s := range files {
		if under(dir, s.Path) && !in[s.Path] {
			res.Removed++
			continue
		}
		songs = append(songs, s)
	}
	have := make(map[string]bool, len(songs))
	for _, s := range songs {
		have[s.Path] = true
	}
	for _, p := range found {
		if !have[p] {
			songs = append(songs, Song{Name: songName(p), Path: p})
			res.Added++
		}
	}
	setFiles(songs)
	offline = dropUnder(offline, dir)
	if !hasFolder(dir) {
		folders = append(folders, dir)
	}
	res.Total = len(files)
	changed()
	return res, nil
}

// scan returns the .mp3 files under dir. Entries that cannot be read are
// skipped (and logged) rather than aborting the scan.
func scan(ctx context.Context, dir string) ([]string, error) {
	var found []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ErrCanceled
		}
		if err != nil {
			log.Println("Skipping", path, ":", err)
			if d != nil && d.IsDir() && path != dir {
				return fs.SkipDir
			}
			return nil
		}
		if !d.IsDir() && strings.EqualFold(filepath.Ext(path), ".mp3") {
			found = append(found, path)
		}
		return nil
	})
	if errors.Is(err, ErrCanceled) {
		return nil, ErrCanceled
	}
	if err != nil {
		log.Println("Could not scan", dir, ":", err)
	}
	return found, nil
}

// Forget removes an imported folder (and folders imported inside it) and
// its songs from the library. The files stay on disk. ~/Music cannot be
// forgotten, because it is imported at every start.
func Forget(dir string) (removed int, err error) {
	dir = ResolveDir(dir)
	if dir == MusicDir {
		return 0, fmt.Errorf("%s is imported every time the player starts, so it cannot be removed", dir)
	}
	mutex.Lock()
	defer mutex.Unlock()
	if !hasFolder(dir) {
		return 0, fmt.Errorf("%s is not an imported folder (see /import)", dir)
	}
	var keep []string
	for _, f := range folders {
		if !under(dir, f) {
			keep = append(keep, f)
		}
	}
	folders = keep
	var songs []Song
	for _, s := range files {
		if under(dir, s.Path) {
			removed++
			continue
		}
		songs = append(songs, s)
	}
	n := len(offline)
	offline = dropUnder(offline, dir)
	removed += n - len(offline)
	setFiles(songs)
	changed()
	return removed, nil
}

// FolderSongs counts the library's songs under dir (offline ones too).
func FolderSongs(dir string) (n int) {
	mutex.Lock()
	defer mutex.Unlock()
	for _, s := range files {
		if under(dir, s.Path) {
			n++
		}
	}
	for _, s := range offline {
		if under(dir, s.Path) {
			n++
		}
	}
	return n
}

// under reports whether path is dir or inside it.
func under(dir, path string) bool {
	if path == dir {
		return true
	}
	if !strings.HasSuffix(dir, string(filepath.Separator)) {
		dir += string(filepath.Separator)
	}
	return strings.HasPrefix(path, dir)
}

// folderOf returns the imported folder that holds path (the deepest one),
// or "". The caller holds mutex.
func folderOf(path string) string {
	best := ""
	for _, f := range folders {
		if under(f, path) && len(f) > len(best) {
			best = f
		}
	}
	return best
}

// hasFolder reports whether dir is imported. The caller holds mutex.
func hasFolder(dir string) bool {
	for _, f := range folders {
		if f == dir {
			return true
		}
	}
	return false
}

func dropUnder(songs []dbSong, dir string) []dbSong {
	var keep []dbSong
	for _, s := range songs {
		if !under(dir, s.Path) {
			keep = append(keep, s)
		}
	}
	return keep
}

// setFiles makes songs the library, numbering them. The caller holds mutex.
func setFiles(songs []Song) {
	files = songs
	byPath = make(map[string]int, len(songs))
	for i := range files {
		files[i].ID = i
		byPath[files[i].Path] = i
	}
}

func ListFiles() {
	mutex.Lock()
	songs := append([]Song(nil), files...)
	mutex.Unlock()
	if len(songs) == 0 {
		tui.Println(EmptyMessage())
		return
	}
	// As many 40-column entries per line as fit (at least one).
	const cell = 40
	cols := max(1, tui.ContentWidth()/cell)
	cellW := min(cell, tui.ContentWidth())
	var line strings.Builder
	for i, s := range songs {
		entry := tui.Muted.Sprintf("%3d  ", s.ID+1) + Title(s.Name)
		if (i+1)%cols == 0 || i == len(songs)-1 {
			line.WriteString(tui.Truncate(entry, cellW))
			tui.Println(line.String())
			line.Reset()
		} else {
			line.WriteString(tui.Pad(entry, cellW))
		}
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

// Title is a song's name without the .mp3 ending.
func Title(name string) string {
	if ext := filepath.Ext(name); strings.EqualFold(ext, ".mp3") {
		return strings.TrimSpace(name[:len(name)-len(ext)])
	}
	return name
}

// songName is the display name for a song file in the library.
func songName(path string) string {
	return strings.TrimSpace(strings.ReplaceAll(filepath.Base(path), "00 - ", ""))
}

// AddSong adds the song file at path to the library (and saves it), or
// returns the existing entry if it is already there (e.g. the same video
// downloaded again).
func AddSong(path string) Song {
	mutex.Lock()
	defer mutex.Unlock()
	if i, ok := byPath[path]; ok {
		return files[i]
	}
	s := Song{ID: len(files), Name: songName(path), Path: path}
	files = append(files, s)
	byPath[path] = s.ID
	changed()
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

// MarkPlayed records that the song at path started playing at t. It is
// called from the speaker goroutine, so it only updates memory; the file is
// saved in the background.
func MarkPlayed(path string, t time.Time) {
	mutex.Lock()
	defer mutex.Unlock()
	if i, ok := byPath[path]; ok {
		files[i].LastPlayed = t
		changed()
	}
}

// Songs is a copy of the library.
func Songs() []Song {
	mutex.Lock()
	defer mutex.Unlock()
	return append([]Song(nil), files...)
}
