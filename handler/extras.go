package handler

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"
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
	recsOn = loadSetting("recs", "on") == "on"
	suggestOn = loadSetting("suggest", "on") == "on"
	if d, ok := parseFade(loadSetting("fade", "")); ok {
		player.SetFade(d)
	}
	automixOn = loadSetting("automix", "on") == "on"
	videoOn = loadSetting("video", "on") == "on"
	player.SetAutoMix(automixOn)
}

var automixOn = true

// parseFade reads a crossfade setting: "off" or seconds (1 to 12).
func parseFade(s string) (time.Duration, bool) {
	s = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), "s")
	if s == "off" || s == "0" {
		return 0, true
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil || n < 1 || n > player.MaxFade.Seconds() {
		return 0, false
	}
	return time.Duration(n * float64(time.Second)), true
}

// fadeName says a crossfade setting for the user.
func fadeName(d time.Duration) string {
	if d <= 0 {
		return "off"
	}
	return strconv.FormatFloat(d.Seconds(), 'f', -1, 64) + "s"
}

// fadeCmd shows or sets the crossfade between songs.
func fadeCmd(arg string) {
	if arg == "" {
		tui.Printf("Crossfade: %s. /fade <1-%d> sets the seconds, /fade off turns it off.\n", fadeName(player.Fade()), int(player.MaxFade.Seconds()))
		return
	}
	d, ok := parseFade(arg)
	if !ok {
		tui.Printf("Usage: /fade [off|1-%d]  (seconds)\n", int(player.MaxFade.Seconds()))
		return
	}
	player.SetFade(d)
	saveSetting("fade", fadeName(d))
	if d == 0 {
		say("Crossfade off: songs change at once.")
		return
	}
	say(fmt.Sprintf("Crossfade: %s. A song that plays on fades into the next.", fadeName(d)))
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

// queueCmd opens the queue to edit, adds a song to it, plays one from it,
// removes one or clears it.
func queueCmd(arg string) {
	fields := strings.Fields(arg)
	place := func() (int, bool) { // the place given after the subcommand
		if len(fields) != 2 {
			return 0, false
		}
		i, err := strconv.Atoi(strings.TrimPrefix(fields[1], "#"))
		return i, err == nil
	}
	switch {
	case len(fields) == 0:
		queueEditor()
	case fields[0] == "clear" && len(fields) == 2 && fields[1] == "played":
		n := recom.ClearPlayed()
		say(fmt.Sprintf("Took %d played %s out of the queue.", n, plural(n, "song", "songs")))
	case fields[0] == "clear":
		n := recom.ClearQueue()
		say(fmt.Sprintf("Cleared the queue (%d %s).", n, plural(n, "song", "songs")))
	case fields[0] == "remove":
		i, ok := place()
		s, found := recom.Unqueue(i)
		if !ok || !found {
			tui.Println("No such place in the queue. Type /queue to see it.")
			return
		}
		say(tui.Muted.Sprint("− ") + filemanager.Title(s.Name) + tui.Sep + tui.Dim.Sprint("removed from the queue"))
	case fields[0] == "play":
		i, ok := place()
		s, found := recom.PlayQueued(i)
		if !ok || !found {
			tui.Println("No such place in the queue. Type /queue to see it.")
			return
		}
		if err := player.PlayWhy(s, "from the queue"); err != nil {
			tui.Println("Could not play it:", err)
		}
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
		enqueue(song)
	}
}

// enqueue adds song to the queue and says so on the "› queue …" line. With
// nothing playing there is nothing to wait for, so it plays right away
// (from the queue); a song still to play keeps its place.
func enqueue(song filemanager.Song) {
	title := filemanager.Title(song.Name)
	n, added := recom.Enqueue(song)
	if player.Now().Song.Path == "" {
		if s, ok := recom.PlayQueued(n); ok {
			if err := player.PlayWhy(s, "from the queue"); err != nil {
				tui.Println("Could not play it:", err)
			}
		}
		return
	}
	when := fmt.Sprintf("#%d in the queue", n)
	if _, at := recom.Queue(); n == at+1 {
		when = "plays next"
	}
	if !added {
		say(tui.Accent.Sprint("≡ ") + title + tui.Sep + tui.Dim.Sprint("already queued · "+when))
		tui.Flash("already queued #" + strconv.Itoa(n))
		return
	}
	say(tui.Accent.Sprint("≡ ") + title + tui.Sep + tui.Dim.Sprint("queued · "+when))
	tui.Flash(fmt.Sprintf("queued #%d · /queue to edit", n))
}

// say turns the "› …" line of the command running into msg, or prints msg.
func say(msg string) {
	if l := tui.TakeEcho(); l != nil {
		l.Set(msg)
	} else {
		tui.AddLine(msg)
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// queuedCount is how many queued songs are still to play.
func queuedCount() int {
	q, at := recom.Queue()
	return len(q) - at
}

// queueEditor opens the queue as a list, at the song playing from it:
// Enter plays a song now (the songs after it follow), Delete (or Ctrl+X)
// takes it out, Shift+↑/↓ move it.
func queueEditor() {
	k := func(key, what string) string { return key + tui.Dim.Sprint(" "+what+"   ") }
	_, at := recom.Queue()
	tui.Browse(tui.BrowseConfig{
		Title: "Queue",
		Sel:   max(0, at-1),
		Items: queueRows,
		Keys:  k("enter", "play now") + k("del/ctrl+x", "remove") + k("shift+↑↓", "move") + k("esc", "close"),
		Empty: "The queue is empty. Queued songs play in order after the one playing, before the automatic picks, and stay in the list once played. " +
			"To queue a song, press ctrl+q on it (or right-click it) in the suggestions, /ls or the song list, or type /queue <name>.",
		Remove: func(r tui.Row) {
			if s, ok := recom.Unqueue(r.Ref); ok {
				tui.Flash("removed " + tui.Truncate(filemanager.Title(s.Name), 30))
			}
		},
		Move: func(r tui.Row, d int) bool {
			return recom.MoveQueued(r.Ref, r.Ref+d) == r.Ref+d
		},
	})
}

// queueRows is the queue for its editor, in order: all of it, or the songs
// whose names hold every word of filter.
func queueRows(filter string) []tui.Row {
	words := strings.Fields(strings.ToLower(filter))
	var rows []tui.Row
	q, at := recom.Queue()
	playing := player.Now().Song.Path
	for i, s := range q {
		t := filemanager.Title(s.Name)
		lt := strings.ToLower(t)
		keep := true
		for _, w := range words {
			keep = keep && strings.Contains(lt, w)
		}
		if !keep {
			continue
		}
		meta, desc := fmt.Sprintf("#%d", i+1), ""
		switch {
		case i == at-1 && s.Path == playing:
			desc = "▶ playing"
		case i < at:
			desc = "played"
		case i == at:
			desc = "next"
		}
		rows = append(rows, tui.Row{
			Name: t, Desc: desc, Meta: meta, Ref: i + 1,
			Run: fmt.Sprintf("/queue play %d", i+1), Echo: "play " + t,
		})
	}
	return rows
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
		Keys:  k("↑↓", "move") + k("enter", "play") + k("ctrl+q/right-click", "queue") + k("esc", "close"),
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
	queued := map[string]int{} // songs still to play
	q, at := recom.Queue()
	for i, s := range q[at:] {
		queued[s.Path] = at + i + 1
	}
	now := time.Now()
	rows := make([]tui.Row, len(songs))
	for i, s := range songs {
		t := filemanager.Title(s.Name)
		meta := ago(s.LastPlayed, now)
		if n := queued[s.Path]; n > 0 {
			meta = fmt.Sprintf("queued #%d · %s", n, meta)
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
