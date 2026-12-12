package filemanager

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/SRV332003/go_music/tui"
)

// ErrSameName is returned by NewPath when the song already has the name.
var ErrSameName = errors.New("the song already has that name")

// NewPath checks name as a new name for song's file and returns the path
// the file would have: in the same folder, ending in .mp3 (added when name
// does not). It does not rename anything.
func NewPath(song Song, name string) (string, error) {
	name = strings.TrimSpace(tui.Clean(name))
	if !strings.EqualFold(filepath.Ext(name), ".mp3") {
		name += ".mp3"
	}
	if err := checkName(name); err != nil {
		return "", err
	}
	to := filepath.Join(filepath.Dir(song.Path), name)
	if to == song.Path {
		return "", ErrSameName
	}
	// Another file there is not overwritten. The same file under another
	// case (a case-insensitive disk, as on macOS and Windows) is a rename.
	if fi, err := os.Stat(to); err == nil {
		if old, err := os.Stat(song.Path); err != nil || !os.SameFile(fi, old) {
			return "", fmt.Errorf("a file named %q is already there", name)
		}
	}
	return to, nil
}

// checkName refuses names that are empty or that are not a file name on
// this system.
func checkName(name string) error {
	if strings.TrimSpace(Title(name)) == "" {
		return errors.New("the new name is empty")
	}
	bad := `/\`
	if runtime.GOOS == "windows" {
		bad += `<>:"|?*`
	}
	if i := strings.IndexAny(name, bad); i >= 0 {
		return fmt.Errorf("a name cannot hold %q", name[i])
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return errors.New("a name cannot hold control characters")
		}
	}
	if runtime.GOOS == "windows" && strings.HasSuffix(Title(name), ".") {
		return errors.New("a name cannot end in a dot")
	}
	return nil
}

// Moved records that the song file at old is now at new (renamed): it
// keeps its id and when it was last played, and its name follows the file.
// It returns the song, and false when old is not in the library.
func Moved(old, new string) (Song, bool) {
	mutex.Lock()
	defer mutex.Unlock()
	i, ok := byPath[old]
	if !ok {
		return Song{}, false
	}
	delete(byPath, old)
	files[i].Path, files[i].Name = new, songName(new)
	byPath[new] = i
	changed()
	return files[i], true
}
