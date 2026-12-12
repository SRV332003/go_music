package handler

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/tui"
)

// loadLook reads the saved look settings (theme, card parts). Called
// before the UI starts.
func loadLook() {
	if t, ok := tui.FindTheme(loadSetting("theme", tui.Themes[0].Name)); ok {
		tui.SetTheme(t)
	}
	vizOn = loadSetting("viz", "on") == "on"
	upNextOn = loadSetting("upnext", "on") == "on"
	suggestOn = loadSetting("suggest", "on") == "on"
}

func onOff(b bool) string { return map[bool]string{true: "on", false: "off"}[b] }

// toggle makes a /command that turns a setting on or off (alone, it flips
// it) and saves it.
func toggle(setting string, v *bool, what string, apply func(bool)) func(string) {
	return func(arg string) {
		switch strings.ToLower(arg) {
		case "":
			*v = !*v
		case "on", "off":
			*v = strings.ToLower(arg) == "on"
		default:
			tui.Printf("Usage: /%s [on|off]\n", setting)
			return
		}
		if apply != nil {
			apply(*v)
		}
		saveSetting(setting, onOff(*v))
		tui.Printf("%s: %s.\n", what, onOff(*v))
	}
}

var mouseOn = true

func themeCmd(arg string) {
	if arg == "" {
		cur := tui.CurrentTheme().Name
		for _, t := range tui.Themes {
			mark := "  "
			if t.Name == cur {
				mark = tui.Accent.Sprint("❯ ")
			}
			tui.Println(mark + t.Accent.PaintB(t.Name) + "  " + tui.Muted.Sprint(t.Desc))
		}
		tui.Println(tui.Muted.Sprint("/theme <name> switches (lines already printed keep their colors)"))
		return
	}
	t, ok := tui.FindTheme(arg)
	if !ok {
		tui.Printf("No theme %q. Type /theme to see them.\n", arg)
		return
	}
	tui.SetTheme(t)
	saveSetting("theme", t.Name)
	tui.Println("Theme: " + t.Accent.PaintB(t.Name) + ".")
}

// queueCmd lists the queue, adds a song to it, removes one or clears it.
func queueCmd(arg string) {
	fields := strings.Fields(arg)
	switch {
	case len(fields) == 0:
		q := recom.Queue()
		if len(q) == 0 {
			tui.Println("The queue is empty. Add songs with /queue <name or id>, or ctrl+q on a song in the list.")
			return
		}
		tui.Println(tui.AccentB.Sprint("Queue") + tui.Muted.Sprintf("  %d songs, played before the next-song picks", len(q)))
		for i, s := range q {
			tui.Println(tui.Muted.Sprintf("%3d  ", i+1) + filemanager.Title(s.Name))
		}
		tui.Println(tui.Muted.Sprint("/queue remove <n> · /queue clear"))
	case fields[0] == "clear":
		tui.Printf("Cleared %d songs from the queue.\n", recom.ClearQueue())
	case fields[0] == "remove" && len(fields) == 2:
		i, err := strconv.Atoi(fields[1])
		s, ok := recom.Unqueue(i)
		if err != nil || !ok {
			tui.Println("No such place in the queue. Type /queue to see it.")
			return
		}
		tui.Println("Removed from the queue: " + filemanager.Title(s.Name))
	default:
		var song filemanager.Song
		if id, err := strconv.Atoi(arg); err == nil {
			song = filemanager.GetSongByID(id - 1)
		} else if m := filemanager.Matches(arg, 1); len(m) > 0 {
			song = m[0]
		}
		if song.Path == "" {
			tui.Printf("No song matches %q.\n", arg)
			return
		}
		n := recom.Enqueue(song)
		msg := tui.Accent.Sprint("≡ ") + filemanager.Title(song.Name) + tui.Sep + tui.Dim.Sprintf("queued #%d", n)
		if l := tui.TakeEcho(); l != nil {
			l.Set(msg)
		} else {
			tui.AddLine(msg)
		}
		tui.Flash(fmt.Sprintf("queued #%d", n))
	}
}

// libraryCmd opens the library as a list to browse and filter.
func libraryCmd(string) {
	if filemanager.LenFiles() == 0 {
		tui.Println(filemanager.EmptyMessage())
		return
	}
	k := func(key, what string) string { return key + tui.Dim.Sprint(" "+what+"   ") }
	tui.Browse(tui.BrowseConfig{
		Title: "Library",
		Items: libraryRows,
		Keys:  k("↑↓", "move") + k("enter", "play") + k("ctrl+q", "queue") + k("esc", "close"),
	})
}

// libraryRows is the library for the browser: recently played first, or
// the songs matching filter, best first.
func libraryRows(filter string) []tui.Row {
	var songs []filemanager.Song
	if strings.TrimSpace(filter) == "" {
		songs = filemanager.Songs()
		sort.SliceStable(songs, func(i, j int) bool {
			a, b := songs[i].LastPlayed, songs[j].LastPlayed
			if a.IsZero() != b.IsZero() {
				return !a.IsZero()
			}
			if !a.Equal(b) {
				return a.After(b)
			}
			return strings.ToLower(songs[i].Name) < strings.ToLower(songs[j].Name)
		})
	} else {
		songs = filemanager.Matches(filter, filemanager.LenFiles())
	}
	queued := map[string]bool{}
	for _, s := range recom.Queue() {
		queued[s.Path] = true
	}
	now := time.Now()
	rows := make([]tui.Row, len(songs))
	for i, s := range songs {
		t := filemanager.Title(s.Name)
		meta := ago(s.LastPlayed, now)
		if queued[s.Path] {
			meta = "queued · " + meta
		}
		id := strconv.Itoa(s.ID + 1)
		rows[i] = tui.Row{
			Name: t, Meta: fmt.Sprintf("%s  #%s", meta, id),
			Run: "/play " + id, Echo: "play " + t,
			Alt: "/queue " + id, AltEcho: "queue " + t,
		}
	}
	return rows
}

// songList returns library rows for the persistent song list in the center box.
// Called on every UI tick; must be fast.
func songList(w, h int) []tui.Row {
	if filemanager.LenFiles() == 0 {
		return nil
	}
	return libraryRows("")
}

// ago says how long ago t was, briefly: "now", "5m", "3h", "2d", "4w",
// "6mo"; "never" for a zero time.
func ago(t, now time.Time) string {
	if t.IsZero() {
		return "never"
	}
	d := now.Sub(t)
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	case d < 60*24*time.Hour:
		return fmt.Sprintf("%dw ago", int(d.Hours()/24/7))
	default:
		return fmt.Sprintf("%dmo ago", int(d.Hours()/24/30))
	}
}

// views writes a view count briefly: 281M, 15.8M, 3.5K.
func views(n int64) string {
	f := float64(n)
	switch {
	case n < 0:
		return ""
	case n >= 1e9:
		return trimZero(fmt.Sprintf("%.1f", f/1e9)) + "B views"
	case n >= 1e6:
		return trimZero(fmt.Sprintf("%.1f", f/1e6)) + "M views"
	case n >= 1e3:
		return trimZero(fmt.Sprintf("%.1f", f/1e3)) + "K views"
	}
	return fmt.Sprintf("%d views", n)
}

// trimZero drops a needless decimal: "15.0" and "514.9" (over 100, the
// decimal is noise) become "15" and "515".
func trimZero(s string) string {
	if f, err := strconv.ParseFloat(s, 64); err == nil && f >= 100 {
		return fmt.Sprintf("%.0f", f)
	}
	return strings.TrimSuffix(s, ".0")
}
