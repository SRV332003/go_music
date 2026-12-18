package handler

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/tui"
)

const (
	maxSongRows = 20 // the UI shows 7 at a time
	maxDirRows  = 30
)

var nextModes = []struct{ name, desc string }{
	{"mix", "habits or random, 50/50"},
	{"gsp", "from your listening habits"},
	{"random", "any song from the library"},
}

// complete gives the rows under the input box for what is typed.
func complete(input string) ([]tui.Row, string) {
	previewWidth(input)
	switch {
	case input == "":
		return nil, ""
	case strings.HasPrefix(input, "/"):
		return completeCommand(input[1:])
	case isLink(strings.TrimSpace(input)):
		link := strings.TrimSpace(input)
		return []tui.Row{{Name: "Download and play", Desc: link, Line: input, Run: "/download " + link, Echo: "download: " + link}}, ""
	}
	return completeSearch(input)
}

// completeSearch: songs of the library, then a row that searches YouTube,
// then YouTube's suggestions for what is typed.
func completeSearch(q string) ([]tui.Row, string) {
	var rows []tui.Row
	for _, s := range filemanager.Matches(q, maxSongRows) {
		rows = append(rows, songRow(s, "/play "))
	}
	query := strings.TrimSpace(q)
	rows = append(rows, tui.Row{
		Name: fmt.Sprintf("Search YouTube for “%s”", query), Meta: "↵", Red: true,
		Line: q, Run: "/yt " + query, Echo: "search YouTube: " + query,
	})
	for _, sug := range suggestions(query) {
		rows = append(rows, suggestRow(sug))
	}
	return rows, ""
}

// songRow is a library song as a row: its name, Enter plays
// it (head + id) and Ctrl+Q (or Alt+Enter, or a right click) queues it.
func songRow(s filemanager.Song, head string) tui.Row {
	t := filemanager.Title(s.Name)
	id := strconv.Itoa(s.ID + 1)
	meta := "#" + id
	if n := recom.QueuedAt(s.Path); n > 0 {
		meta = fmt.Sprintf("queued #%d · %s", n, meta)
	}
	return tui.Row{
		Name: t, Meta: meta, Line: t,
		Run: head + id, Echo: "play " + t,
		Alt: "/queue " + id, AltEcho: "queue " + t,
	}
}

func completeCommand(s string) ([]tui.Row, string) {
	name, arg, hasArg := strings.Cut(s, " ")
	if !hasArg {
		var rows []tui.Row
		for _, c := range commands {
			if c.hidden || !strings.HasPrefix(c.name, strings.ToLower(name)) {
				continue
			}
			// Tab leaves a space after a command that takes arguments, so
			// their suggestions show; Enter runs it as is (or completes it
			// when it needs one).
			r := tui.Row{Name: "/" + c.name, Desc: c.desc, Meta: c.args, Line: "/" + c.name, Run: "/" + c.name, NeedsMore: c.needsArg}
			if c.args != "" {
				r.Line += " "
			}
			rows = append(rows, r)
		}
		if len(rows) == 0 {
			return nil, fmt.Sprintf("unknown command /%s · type / to see them all", name)
		}
		return rows, ""
	}

	c, ok := findCommand(name)
	if !ok {
		return nil, fmt.Sprintf("unknown command /%s · type / to see them all", name)
	}
	head := "/" + name + " "
	arg = strings.TrimLeft(arg, " ")
	switch c.name {
	case "play":
		return completePlay(head, arg)
	case "rename":
		return completeRename(head, arg)
	case "mode":
		cur := string(recom.CurrentMode())
		var rows []tui.Row
		for _, m := range nextModes {
			if strings.HasPrefix(m.name, strings.ToLower(arg)) {
				r := tui.Row{Name: m.name, Desc: m.desc, Line: head + m.name}
				if m.name == cur {
					r.Meta = "current"
				}
				rows = append(rows, r)
			}
		}
		return rows, "/mode alone shows what was learned"
	case "width":
		cur := tui.WidthPercent()
		var rows []tui.Row
		if strings.HasPrefix("default", strings.ToLower(arg)) {
			rows = append(rows, tui.Row{Name: "default", Desc: fmt.Sprintf("%d%% of the terminal", tui.DefaultWidth), Line: head + "default"})
		}
		for _, p := range []int{60, 70, 80, 90, 100} {
			if v := strconv.Itoa(p); strings.HasPrefix(v, strings.TrimSuffix(arg, "%")) && arg != v {
				r := tui.Row{Name: v + "%", Line: head + v}
				if p == cur {
					r.Meta = "current"
				}
				rows = append(rows, r)
			}
		}
		return rows, fmt.Sprintf("now %d%% · any percent from %d to %d · shift+←/→ changes it in steps", cur, tui.MinWidth, tui.MaxWidth)
	case "logs":
		var rows []tui.Row
		cur := map[bool]string{true: "on", false: "off"}[tui.LogsShown()]
		for _, v := range []struct{ name, desc string }{{"on", "show raw logs beside the player"}, {"off", "hide the logs box"}} {
			if strings.HasPrefix(v.name, strings.ToLower(arg)) {
				r := tui.Row{Name: v.name, Desc: v.desc, Line: head + v.name}
				if v.name == cur {
					r.Meta = "current"
				}
				rows = append(rows, r)
			}
		}
		return rows, ""
	case "theme":
		cur := tui.CurrentTheme().Name
		var rows []tui.Row
		for _, t := range tui.Themes {
			if strings.HasPrefix(t.Name, strings.ToLower(arg)) {
				r := tui.Row{Name: t.Accent.Paint(t.Name), Desc: t.Desc, Line: head + t.Name}
				if t.Name == cur {
					r.Meta = "current"
				}
				rows = append(rows, r)
			}
		}
		return rows, ""
	case "fade":
		cur := fadeName(player.Fade())
		var rows []tui.Row
		for _, v := range []string{"off", "2", "4", "6", "8", "12"} {
			if strings.HasPrefix(v, strings.ToLower(arg)) {
				desc := "seconds the songs overlap"
				if v == "off" {
					desc = "songs change at once"
				}
				r := tui.Row{Name: v, Desc: desc, Line: head + v}
				if v == cur || v+"s" == cur {
					r.Meta = "current"
				}
				rows = append(rows, r)
			}
		}
		return rows, ""
	case "viz", "recs", "mouse", "update", "suggest", "automix", "video":
		cur := map[string]bool{"viz": vizOn, "recs": recsOn, "mouse": mouseOn, "update": loadSetting("auto_update", "on") == "on", "suggest": suggestOn, "automix": automixOn, "video": videoOn}[c.name]
		var rows []tui.Row
		for _, v := range []string{"on", "off"} {
			if strings.HasPrefix(v, strings.ToLower(arg)) {
				r := tui.Row{Name: v, Desc: c.desc, Line: head + v}
				if v == onOff(cur) {
					r.Meta = "current"
				}
				rows = append(rows, r)
			}
		}
		return rows, ""
	case "queue":
		var rows []tui.Row
		for _, v := range []struct{ name, desc string }{{"clear", "empty the queue"}, {"remove", "take a song out: /queue remove <n>"}, {"play", "play a queued song now: /queue play <n>"}, {"clear played", "take out the songs the queue has played"}} {
			if arg != "" && strings.HasPrefix(v.name, strings.ToLower(arg)) {
				rows = append(rows, tui.Row{Name: v.name, Desc: v.desc, Line: head + v.name})
			}
		}
		if arg == "" {
			return nil, fmt.Sprintf("a song to add (name or id) · %d queued · alone, open the queue to play, remove or reorder", queuedCount())
		}
		if _, err := strconv.Atoi(arg); err != nil && !strings.HasPrefix(arg, "remove") && !strings.HasPrefix(arg, "play ") {
			for _, song := range filemanager.Matches(arg, maxSongRows) {
				r := songRow(song, "/queue ")
				r.Line, r.Echo = head+strconv.Itoa(song.ID+1), "queue "+filemanager.Title(song.Name)
				r.Alt, r.AltEcho = "", ""
				rows = append(rows, r)
			}
		}
		return rows, ""
	case "alias":
		if arg != "" && strings.HasPrefix("remove", arg) {
			return []tui.Row{{Name: "remove", Desc: "delete the custom command name", Line: head + "remove"}}, ""
		}
		return nil, "/alias <name> sets it · /alias remove deletes it · /alias alone shows it"
	case "import":
		if arg == "" {
			return nil, "a folder to add (~, relative paths and spaces work) · alone, rescan all imported folders"
		}
		return completeDir(head, arg)
	case "forget":
		return completeFolders(head, arg)
	case "skip":
		return nil, "seconds to seek, negative goes back (default 10)"
	case "download":
		return nil, "paste a YouTube link"
	case "yt":
		return nil, "what to search for on YouTube"
	}
	return nil, c.desc
}

// completePlay names the song an id stands for, or lists songs whose name
// holds the typed words.
func completePlay(head, arg string) ([]tui.Row, string) {
	n := filemanager.LenFiles()
	if arg == "" {
		if n == 0 {
			return nil, "no songs yet · /import <folder> adds a folder"
		}
		return nil, fmt.Sprintf("a song id (1-%d, see /ls) or part of its name", n)
	}
	if id, err := strconv.Atoi(arg); err == nil {
		if s := filemanager.GetSongByID(id - 1); s.Path != "" {
			t := filemanager.Title(s.Name)
			return []tui.Row{{Name: t, Meta: fmt.Sprintf("#%d", id), Line: head + arg, Echo: "play " + t}}, ""
		}
		return nil, fmt.Sprintf("no song %d (ids are 1-%d)", id, n)
	}
	var rows []tui.Row
	for _, s := range filemanager.Matches(arg, maxSongRows) {
		r := songRow(s, head)
		r.Line, r.Run = head+strconv.Itoa(s.ID+1), ""
		rows = append(rows, r)
	}
	if len(rows) == 0 {
		return nil, "no song matches"
	}
	return rows, ""
}

// completeDir lists the folders that complete the path being typed,
// resolving it the way filemanager.ResolveDir does.
func completeDir(head, arg string) ([]tui.Row, string) {
	hint := "a folder with songs (~, relative paths and spaces work)"
	var rows []tui.Row
	if arg != "" && strings.HasPrefix("default", arg) {
		rows = append(rows, tui.Row{Name: "default", Desc: "~/Music", Line: head + "default"})
	}
	seps := "/"
	if runtime.GOOS == "windows" {
		seps = `/\`
	}
	cut := strings.LastIndexAny(arg, seps) + 1
	dirText, base := arg[:cut], arg[cut:]
	if arg == "~" {
		dirText, base = "~"+string(os.PathSeparator), ""
	}
	dir := dirText
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, `~\`) {
		home, _ := os.UserHomeDir()
		dir = filepath.Join(home, dir[1:])
	}
	if dir == "" {
		dir = "."
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return rows, hint
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		if !strings.HasPrefix(strings.ToLower(name), strings.ToLower(base)) {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(filepath.Join(dir, name)); err == nil {
				isDir = fi.IsDir()
			}
		}
		if isDir {
			names = append(names, name)
		}
	}
	sort.Slice(names, func(i, j int) bool { return strings.ToLower(names[i]) < strings.ToLower(names[j]) })
	for _, name := range names[:min(len(names), maxDirRows)] {
		rows = append(rows, tui.Row{Name: name + string(os.PathSeparator), Line: head + dirText + name + string(os.PathSeparator)})
	}
	return rows, hint
}

// completeFolders lists the imported folders whose path holds what is typed.
func completeFolders(head, arg string) ([]tui.Row, string) {
	var rows []tui.Row
	for _, f := range filemanager.Folders() {
		if f == filemanager.MusicDir {
			continue // imported at every start, cannot be forgotten
		}
		t := tildePath(f)
		if arg != "" && !strings.Contains(strings.ToLower(t), strings.ToLower(arg)) && !strings.Contains(strings.ToLower(f), strings.ToLower(arg)) {
			continue
		}
		rows = append(rows, tui.Row{Name: t, Meta: fmt.Sprintf("%d songs", filemanager.FolderSongs(f)), Line: head + f})
	}
	if len(rows) == 0 {
		return nil, "no imported folder to remove (~/Music always stays)"
	}
	return rows, "removes the folder's songs from the library; the files stay"
}
