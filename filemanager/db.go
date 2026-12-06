package filemanager

import (
	"encoding/json"
	"log"
	"os"
	"sync"
	"time"

	"github.com/SRV332003/go_music/appdir"
)

// db is the library file, ~/.go_music/library.json.
type db struct {
	Version int      `json:"version"`
	Folders []string `json:"folders"` // imported folders, absolute paths
	Songs   []dbSong `json:"songs"`
}

type dbSong struct {
	Name       string     `json:"name"`
	Path       string     `json:"path"`
	LastPlayed *time.Time `json:"last_played,omitempty"` // nil if never played
}

const dbVersion = 1

func dbFile() string { return appdir.Path("library.json") }

// readDB reads the library file. A missing file is fs.ErrNotExist.
func readDB() (db, error) {
	var d db
	b, err := os.ReadFile(dbFile())
	if err != nil {
		return db{}, err
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return db{}, err
	}
	return d, nil
}

// Saving. Changes to the library call changed (holding mutex), which asks
// the saver goroutine to write the file. The snapshot is taken under mutex
// but written without it, so callers on the speaker goroutine (MarkPlayed)
// never wait for the disk. Each snapshot carries the change count it saw,
// and an older snapshot is never written over a newer one.
var (
	changes int64      // guarded by mutex
	saveMu  sync.Mutex // orders writes; guards written
	written int64      // change count of the file on disk
	dirty   = make(chan struct{}, 1)
	saver   sync.Once
)

// changed records a change to the library and saves it in the background.
// The caller holds mutex.
func changed() {
	changes++
	saver.Do(func() {
		go func() {
			for range dirty {
				save()
			}
		}()
	})
	select {
	case dirty <- struct{}{}:
	default: // a save is already pending; it will see this change
	}
}

// Flush writes pending changes now. handler.Quit calls it before exiting.
func Flush() { save() }

func save() {
	mutex.Lock()
	gen := changes
	b, err := snapshotLocked()
	mutex.Unlock()
	if err != nil {
		log.Println("Could not save the library:", err)
		return
	}
	saveMu.Lock()
	defer saveMu.Unlock()
	if gen <= written {
		return
	}
	if err := writeFile(b); err != nil {
		log.Println("Could not save the library:", err)
		return
	}
	written = gen
}

// snapshotLocked encodes the library. The caller holds mutex.
func snapshotLocked() ([]byte, error) {
	d := db{Version: dbVersion, Folders: folders, Songs: make([]dbSong, 0, len(files)+len(offline))}
	for _, s := range files {
		ds := dbSong{Name: s.Name, Path: s.Path}
		if !s.LastPlayed.IsZero() {
			t := s.LastPlayed
			ds.LastPlayed = &t
		}
		d.Songs = append(d.Songs, ds)
	}
	for _, s := range offline {
		if _, ok := byPath[s.Path]; !ok {
			d.Songs = append(d.Songs, s)
		}
	}
	if d.Folders == nil {
		d.Folders = []string{}
	}
	return json.MarshalIndent(d, "", " ")
}

// writeFile writes the library file: to a temporary file first, then
// renamed over the old one, so a crash never leaves half a library.
func writeFile(b []byte) error {
	if err := os.MkdirAll(appdir.Dir(), 0o777); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(appdir.Dir(), "library-*.json")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), dbFile())
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
