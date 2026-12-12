package recom

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/recom/gsp"
	"github.com/SRV332003/go_music/tui"
)

// op is work for the history writer: a play to append, or, when from is
// set, a song file renamed from from to to, whose plays follow it.
type op struct {
	e        gsp.Event
	from, to string
}

// Moved makes the history, the queue and the songs chosen ahead follow a
// song file renamed from old to new, in memory now and in the history file
// in the background. The player calls it under the speaker lock (see
// player.Rename), so it never waits on the disk.
func Moved(old, new string) {
	mu.Lock()
	n := 0
	for i := range events {
		if events[i].Path == old {
			events[i].Path = new
			n++
		}
	}
	for _, list := range [][]string{session, recent} {
		for i := range list {
			if list[i] == old {
				list[i] = new
			}
		}
	}
	song, ok := filemanager.SongByPath(new)
	follow := func(s *filemanager.Song) {
		if s.Path != old {
			return
		}
		if ok {
			*s = song
		} else {
			s.Path, s.Name = new, filepath.Base(new)
		}
	}
	for i := range queue {
		follow(&queue[i])
	}
	for i := range ahead {
		follow(&ahead[i].Song)
	}
	if aheadAfter == old {
		aheadAfter = new
	}
	recCache.key = ""
	// The model knows songs by path: learn again, so the renamed song
	// keeps its habits.
	if n > 0 {
		if mining {
			fresh = remineEvery
		} else {
			fresh, mining = 0, true
			go remine(append([]gsp.Event(nil), events...))
		}
	}
	full := false
	if writes != nil {
		select {
		case writes <- op{from: old, to: new}:
		default:
			full = true
		}
	}
	mu.Unlock()
	if full {
		tui.Println("Listening history is behind; its plays of the renamed song were not updated.")
	}
}

// movePaths rewrites the history file at path so plays of from are plays
// of to. Other lines are kept as they are, unreadable ones too.
func movePaths(path, from, to string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var out bytes.Buffer
	changed := false
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Bytes()
		var e gsp.Event
		if json.Unmarshal(line, &e) == nil && e.Path == from {
			e.Path = to
			if nb, err := json.Marshal(e); err == nil {
				line, changed = nb, true
			}
		}
		out.Write(line)
		out.WriteByte('\n')
	}
	if err := sc.Err(); err != nil {
		return err
	}
	if !changed {
		return nil
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "history-*.jsonl")
	if err != nil {
		return err
	}
	_, err = tmp.Write(out.Bytes())
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
