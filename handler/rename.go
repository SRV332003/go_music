package handler

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/tui"
)

const renameUsage = "Usage: /rename <new name> renames the playing song · /rename #<id> <new name> any song"

// renameCmd renames a song: its file, and so its name in the player. The
// library, the queue and the listening history follow it, and a song that
// is playing keeps playing.
func renameCmd(arg string) {
	song, name, err := renameTarget(arg)
	if err != nil {
		tui.Println(err)
		return
	}
	to, err := filemanager.NewPath(song, name)
	if errors.Is(err, filemanager.ErrSameName) {
		tui.Println(tui.Muted.Sprint("It already has that name."))
		return
	}
	if err != nil {
		tui.Println("Could not rename:", err)
		return
	}
	from := song.Path
	err = player.Rename(from, to, func() filemanager.Song {
		s, _ := filemanager.Moved(from, to)
		recom.Moved(from, to)
		return s
	})
	if err != nil {
		tui.Println("Could not rename:", err)
		return
	}
	line := tui.Accent.Sprint("✎ ") + tui.Muted.Sprint(filemanager.Title(song.Name)+" → ") +
		tui.Bold.Sprint(filemanager.Title(nameOf(to))) + tui.Sep + tui.Dim.Sprint("renamed  "+time.Now().Format("15:04"))
	if l := tui.TakeEcho(); l != nil {
		l.Set(line)
	} else {
		tui.AddLine(line)
	}
}

// nameOf is the library's name for the file at path.
func nameOf(path string) string {
	if s, ok := filemanager.SongByPath(path); ok {
		return s.Name
	}
	return path[strings.LastIndexAny(path, `/\`)+1:]
}

// renameTarget is the song arg names ("#<id> <name>"; else the song
// playing) and its new name.
func renameTarget(arg string) (filemanager.Song, string, error) {
	if strings.HasPrefix(arg, "#") {
		idText, name, _ := strings.Cut(arg[1:], " ")
		id, err := strconv.Atoi(idText)
		if err != nil {
			return filemanager.Song{}, "", errors.New(renameUsage)
		}
		song := filemanager.GetSongByID(id - 1)
		if song.Path == "" {
			return song, "", fmt.Errorf("No song %d (ids are 1-%d, see /ls).", id, filemanager.LenFiles())
		}
		if strings.TrimSpace(name) == "" {
			return song, "", errors.New(renameUsage)
		}
		return song, name, nil
	}
	song := player.Now().Song
	if song.Path == "" {
		return song, "", errors.New("Nothing is playing. /rename #<id> <new name> renames a song of the library.")
	}
	if arg == "" {
		return song, "", errors.New(renameUsage)
	}
	return song, arg, nil
}

// completeRename offers the name to edit: the playing song's, or for
// "#<id>" or "#<words>" a library song's.
func completeRename(head, arg string) ([]tui.Row, string) {
	edit := func(s filemanager.Song, prefix, desc string) tui.Row {
		t := filemanager.Title(s.Name)
		return tui.Row{Name: t, Desc: desc, Meta: fmt.Sprintf("#%d", s.ID+1), Line: head + prefix + t, NeedsMore: true}
	}
	if rest, ok := strings.CutPrefix(arg, "#"); ok {
		if strings.Contains(rest, " ") {
			if _, err := strconv.Atoi(rest[:strings.Index(rest, " ")]); err == nil {
				return nil, "the new name · enter renames the song and its file"
			}
		}
		if id, err := strconv.Atoi(rest); err == nil {
			if s := filemanager.GetSongByID(id - 1); s.Path != "" {
				return []tui.Row{edit(s, "#"+rest+" ", "enter to edit its name")}, ""
			}
			return nil, fmt.Sprintf("no song %d (ids are 1-%d)", id, filemanager.LenFiles())
		}
		var rows []tui.Row
		if rest != "" {
			for _, s := range filemanager.Matches(rest, maxSongRows) {
				rows = append(rows, edit(s, "#"+strconv.Itoa(s.ID+1)+" ", "enter to edit its name"))
			}
		}
		if len(rows) == 0 {
			return nil, "a song id or part of its name, then the new name"
		}
		return rows, ""
	}
	cur := player.Now().Song
	if cur.Path == "" {
		return nil, "nothing is playing · #<id> <new name> renames a song of the library"
	}
	if arg == "" {
		return []tui.Row{edit(cur, "", "playing · enter to edit its name")}, "#<id> renames another song"
	}
	return nil, fmt.Sprintf("enter renames “%s” · .mp3 is added", filemanager.Title(cur.Name))
}
