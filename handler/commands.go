// Package handler is the player's side of the terminal UI: what typed lines
// do (Submit), what is suggested while typing (complete), the status line,
// and the keys that act on an empty input.
//
// Typed text searches the library, a line starting with / is a command, and
// a link is downloaded. Keep the commands table, help() and Usage.md in step.
package handler

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SRV332003/go_music/cmdname"
	"github.com/SRV332003/go_music/downloader"
	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/tui"
	"github.com/SRV332003/go_music/video"
)

// command is a slash command.
type command struct {
	name, args, desc string
	needsArg         bool // Enter on its row completes "/name " instead of running
	hidden           bool // not listed (used by rows, or an old name)
	run              func(arg string)
}

var commands []command

func init() {
	commands = []command{
		{name: "play", args: "<id|name>", desc: "play a song by id or name", needsArg: true, run: playCmd},
		{name: "next", desc: "skip to the next song", run: func(string) { player.Next() }},
		{name: "pause", desc: "pause or resume (space)", run: func(string) { player.PausePlay() }},
		{name: "random", desc: "play a random song", run: randomCmd},
		{name: "loop", desc: "repeat this song", run: loopCmd},
		{name: "automix", args: "[on|off]", desc: "DJ-like moves between songs: beats matched when they can be, silences skipped (default on)", run: toggle("automix", &automixOn, "AutoMix", player.SetAutoMix)},
		{name: "fade", args: "[off|1-12]", desc: "crossfade: seconds a song fades into the next (default 4)", run: fadeCmd},
		{name: "mode", args: "[random|gsp|mix]", desc: "how the next song is chosen", run: modeCmd},
		{name: "skip", args: "<sec>", desc: "seek by seconds, negative goes back", run: skipCmd},
		{name: "ls", desc: "browse the library: type to filter, enter plays, ctrl+q queues", run: libraryCmd},
		{name: "queue", args: "[id|name|play <n>|remove <n>|clear [played]]", desc: "a list of songs to play in order, before the picks; alone, open it to play, remove or reorder", run: queueCmd},
		{name: "rename", args: "[#id] <new name>", desc: "rename the playing song (or song #id), its file too", needsArg: true, run: renameCmd},
		{name: "stats", desc: "your top songs, when you listen, your phase", run: statsCmd},
		{name: "import", args: "[folder]", desc: "add a folder's songs to the library; alone, rescan all folders", run: importCmd},
		{name: "forget", args: "<folder>", desc: "remove an imported folder from the library (files stay)", needsArg: true, run: forgetCmd},
		{name: "folders", desc: "list the imported folders", run: foldersCmd},
		{name: "download", args: "<link>", desc: "download a YouTube link and play it", needsArg: true, run: func(a string) { download(a, "") }},
		{name: "alias", args: "[name|remove]", desc: "the custom command name", run: aliasCmd},
		{name: "width", args: "[percent|default]", desc: "how much of the terminal's width the player takes", run: widthCmd},
		{name: "logs", args: "[on|off]", desc: "show or hide the logs box", run: logsCmd},
		{name: "theme", args: "[name]", desc: "the colors: cyan, warm, mono, contrast", run: themeCmd},
		{name: "video", args: "[on|off]", desc: "the song's music video on the card, streamed from YouTube (songs downloaded from there)", run: toggle("video", &videoOn, "Music videos", nil)},
		{name: "viz", args: "[on|off]", desc: "the spectrum on the now-playing card", run: toggle("viz", &vizOn, "Spectrum", nil)},
		{name: "recs", args: "[on|off]", desc: "songs your listening history suggests, under the card", run: toggle("recs", &recsOn, "Recommendations", nil)},
		{name: "update", args: "[on|off]", desc: "look for a new version now; on/off: install new versions automatically (default on)", run: updateCmd},
		{name: "mouse", args: "[on|off]", desc: "click to seek or play, wheel to scroll (shift/option-drag selects text)", run: toggle("mouse", &mouseOn, "Mouse", tui.SetMouse)},
		{name: "suggest", args: "[on|off]", desc: "YouTube's search suggestions while typing (sends what you type to Google)", run: toggle("suggest", &suggestOn, "YouTube suggestions", nil)},
		{name: "clear", desc: "clear the output", run: func(string) { tui.Clear() }},
		{name: "help", desc: "show what you can do", run: func(string) { help() }},
		{name: "quit", desc: "exit the player (ctrl+c)", run: func(string) { Quit() }},
		{name: "yt", args: "<query>", desc: "search YouTube", hidden: true, run: youtubeSearch},
		{name: "library", hidden: true, run: libraryCmd},
		{name: "exit", hidden: true, run: func(string) { Quit() }},
	}
}

func findCommand(name string) (command, bool) {
	name = strings.ToLower(name)
	for _, c := range commands {
		if c.name == name {
			return c, true
		}
	}
	return command{}, false
}

// Submit runs a line: a /command, a link, or a search.
func Submit(line string) {
	line = strings.TrimSpace(line)
	switch {
	case line == "":
	case strings.HasPrefix(line, "/"):
		name, arg, _ := strings.Cut(line[1:], " ")
		c, ok := findCommand(name)
		if !ok {
			tui.Printf("Unknown command /%s. Type / to see them all.\n", name)
			return
		}
		c.run(strings.TrimSpace(arg))
	case isLink(line):
		download(line, "")
	default:
		// Text without a picked row (or without a terminal): the best match
		// of the library, else YouTube.
		if m := filemanager.Matches(line, 1); len(m) > 0 {
			player.Play(m[0])
			return
		}
		youtubeSearch(line)
	}
}

func isLink(s string) bool {
	return !strings.ContainsAny(s, " \t") && (strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") ||
		strings.HasPrefix(s, "www.youtube.") || strings.HasPrefix(s, "youtube.com/") || strings.HasPrefix(s, "youtu.be/"))
}

func playCmd(arg string) {
	if arg == "" {
		player.PausePlay()
		return
	}
	if id, err := strconv.Atoi(arg); err == nil {
		player.Play(filemanager.GetSongByID(id - 1)) // Play reports a missing song
		return
	}
	m := filemanager.Matches(arg, 1)
	if len(m) == 0 {
		tui.Printf("No song matches %q.\n", arg)
		return
	}
	player.Play(m[0])
}

func randomCmd(string) {
	song := filemanager.GetRandom()
	if song.Path == "" {
		tui.Println(filemanager.EmptyMessage())
		return
	}
	player.PlayRandom(song)
}

func loopCmd(string) {
	player.SetLoop(!player.GetLoop())
	if player.GetLoop() {
		tui.Println("Loop on: this song repeats.")
	} else {
		tui.Println("Loop off.")
	}
}

func skipCmd(arg string) {
	if arg == "" {
		player.Skip(10)
		return
	}
	i, err := strconv.Atoi(arg)
	if err != nil {
		tui.Println("Usage: /skip <seconds>  (negative goes back)")
		return
	}
	player.Skip(i)
}

var importing bool // only touched on the UI goroutine

// importCmd imports a folder, or rescans every imported folder, in the
// background (a big folder can take a while to walk).
func importCmd(arg string) {
	if importing {
		tui.Println("An import is already running; wait for it or press ctrl+c to cancel it.")
		return
	}
	dirs := []string{arg}
	label := "importing " + tildePath(filemanager.ResolveDir(arg)) + "…"
	if arg == "" {
		dirs = filemanager.Folders()
		label = fmt.Sprintf("rescanning %d folders…", len(dirs))
	}
	importing = true
	ctx, cancel := context.WithCancel(context.Background())
	done := tui.Busy(label, cancel)
	go func() {
		type result struct {
			r   filemanager.ImportResult
			dir string
			err error
		}
		var results []result
		for _, d := range dirs {
			r, err := filemanager.Import(ctx, d)
			results = append(results, result{r, d, err})
			if err == filemanager.ErrCanceled {
				break
			}
		}
		done()
		cancel()
		tui.Post(func() {
			importing = false
			for _, x := range results {
				switch {
				case x.err == filemanager.ErrCanceled:
					tui.Println(tui.Muted.Sprint("Import canceled."))
				case x.err != nil:
					tui.Println("Could not import:", x.err)
				default:
					msg := fmt.Sprintf("%s: %d new songs", tildePath(x.r.Dir), x.r.Added)
					if x.r.Removed > 0 {
						msg += fmt.Sprintf(", %d gone", x.r.Removed)
					}
					tui.Println(tui.Accent.Sprint("✓ ") + msg)
				}
			}
			tui.Printf("%d songs in the library.\n", filemanager.LenFiles())
		})
	}()
}

func forgetCmd(arg string) {
	if arg == "" {
		tui.Println("Usage: /forget <folder>  (see /folders)")
		return
	}
	n, err := filemanager.Forget(arg)
	if err != nil {
		tui.Println(err)
		return
	}
	tui.Printf("Removed %s and its %d songs from the library (the files are still there).\n",
		tildePath(filemanager.ResolveDir(arg)), n)
}

func foldersCmd(string) {
	for _, f := range filemanager.Folders() {
		meta := fmt.Sprintf("%d songs", filemanager.FolderSongs(f))
		if f == filemanager.MusicDir {
			meta += ", imported at every start; downloads go here"
		}
		tui.Println(tildePath(f) + "  " + tui.Muted.Sprint(meta))
	}
	tui.Println(tui.Muted.Sprint("/import <folder> adds one · /import rescans them all · /forget <folder> removes one"))
}

func modeCmd(arg string) {
	if arg == "" {
		tui.Print(recom.Status())
		return
	}
	m := strings.ToLower(arg)
	if err := recom.SetMode(recom.Mode(m)); err != nil {
		tui.Println(err)
		return
	}
	tui.Println("Next song mode:", m)
}

func aliasCmd(arg string) {
	switch {
	case arg == "":
		if name := cmdname.Current(); name != "" {
			tui.Printf("Start the player with `%s` or `%s`.\n", name, cmdname.DefaultName)
		} else {
			tui.Println("No custom command name. Set one with: /alias <name>")
		}
	case arg == "remove":
		if err := cmdname.Remove(); err != nil {
			tui.Println(err)
		}
	case !strings.Contains(arg, " "):
		if err := cmdname.Set(arg); err != nil {
			tui.Println(err)
		}
	default:
		tui.Println("Usage: /alias <name> | /alias remove | /alias")
	}
}

// Quit saves the history and exits.
func Quit() {
	player.Shutdown()
	stopVideo()
	video.Cleanup()
	filemanager.Flush()
	tui.Stop()
	fmt.Println("Bye Bye! Miss You :')")
	os.Exit(0)
}

// ---- YouTube ----

const ytResults = 8

// youtubeSearch searches YouTube in the background; the results replace the
// suggestions, with the query back in the input.
func youtubeSearch(q string) {
	if q == "" {
		tui.Println("Usage: /yt <query>")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := tui.Busy("searching YouTube…", cancel)
	// One history line: the search, then how it went.
	line := tui.TakeEcho()
	say := func(s string) {
		s = tui.Red.Sprint("⌕ ") + tui.Muted.Sprint("YouTube: "+q) + tui.Sep + tui.Dim.Sprint(s+"  "+time.Now().Format("15:04"))
		if line != nil {
			line.Set(s)
		} else {
			line = tui.AddLine(s)
		}
	}
	say("searching…")
	go func() {
		res, err := downloader.FetchSearch(ctx, q, ytResults)
		done()
		cancel()
		tui.Post(func() {
			switch {
			case err == downloader.ErrCanceled:
				say("canceled")
			case err != nil:
				say("failed")
				tui.Println("YouTube search failed:", err)
			case len(res) == 0:
				say("no results")
			default:
				say(fmt.Sprintf("%d results", len(res)))
				rows := make([]tui.Row, len(res))
				for i, r := range res {
					rows[i] = ytRow(q, r)
					ytTitles.Store(r.URL, r.Title)
				}
				tui.Pin(q, rows)
			}
		})
	}()
}

// longVideo is when a result is likely a mix or a loop, not a song.
const longVideo = 15 * 60

// ytRow is the row of a YouTube result: its title, channel and views, and
// its length (marked when it is long enough to be a mix or a loop).
func ytRow(q string, r downloader.Result) tui.Row {
	desc := r.Channel
	if v := views(r.Views); v != "" {
		desc = strings.TrimPrefix(desc+" · "+v, " · ")
	}
	meta := r.Duration
	if r.Seconds >= longVideo {
		meta = tui.Warn.Sprint("long " + r.Duration)
	}
	return tui.Row{
		Name: r.Title, Desc: desc, Meta: meta,
		Line: q,
		Run:  "/download " + r.URL,
		Echo: "download: " + r.Title,
	}
}

// ytTitles remembers result titles by URL, to name downloads.
var ytTitles sync.Map

var downloading bool // only touched on the UI goroutine

// download fetches url in the background, showing a progress line, then
// adds the song to the library and plays it.
func download(url, title string) {
	if url == "" {
		tui.Println("Usage: /download <youtube-link>")
		return
	}
	if downloading {
		tui.Println("A download is already running; wait for it or press ctrl+c to cancel it.")
		return
	}
	if title == "" {
		if t, ok := ytTitles.Load(url); ok {
			title = t.(string)
		} else {
			title = url
		}
	}
	downloading = true
	ctx, cancel := context.WithCancel(context.Background())
	job := tui.StartJob(tui.Accent.Sprint("↓ ")+tui.Truncate(title, 40), cancel)
	job.Progress(tui.Muted.Sprint("starting…"))
	// The history line follows the download in place, then becomes the
	// song playing.
	name := title
	line := tui.TakeEcho()
	say := func(s string) {
		s = tui.Accent.Sprint("↓ ") + name + tui.Sep + s
		if line != nil {
			line.Set(s)
		} else {
			line = tui.AddLine(s)
		}
	}
	say(tui.Dim.Sprint("starting…"))
	go func() {
		dest, err := downloader.Getfile(ctx, url, func(f float64, speed string) {
			if f < 0 {
				job.Progress(tui.Muted.Sprint("converting to mp3…"))
				say(tui.Dim.Sprint("converting…")) // line is set by now; Set is safe here
				return
			}
			job.Progress(tui.Bar(f, 24) + tui.Muted.Sprintf("  %3.0f%%  %s", f*100, speed))
			say(tui.Dim.Sprintf("%3.0f%%  %s", f*100, speed))
		})
		job.Done()
		cancel()
		tui.Post(func() {
			downloading = false
			switch {
			case err == downloader.ErrCanceled:
				say(tui.Muted.Sprint("canceled"))
			case err != nil:
				say(tui.Red.Sprint("failed"))
				tui.Println("Download failed:", err)
			default:
				tui.Flash("saved to " + tildePath(filepath.Dir(dest)))
				tui.WithEcho(line, func() { player.PlayWhy(filemanager.AddSong(dest), "downloaded") })
			}
		})
	}()
}

// ---- help ----

func help() {
	k := func(key, what string) string { return fmt.Sprintf("  %-14s %s\n", key, tui.Muted.Sprint(what)) }
	var b strings.Builder
	b.WriteString(tui.AccentB.Sprint("Type") + "\n")
	b.WriteString(k("a song name", "search your library; then a row that searches YouTube, and YouTube's suggestions"))
	b.WriteString(k("/", "list the commands"))
	b.WriteString(k("a link", "download it and play it"))
	b.WriteString(tui.AccentB.Sprint("Keys") + "\n")
	b.WriteString(k("enter", "run the highlighted row (or what you typed)"))
	b.WriteString(k("ctrl+q", "queue the highlighted song (it plays after this one); alt/option+enter or a right click too; /queue to edit"))
	b.WriteString(k("tab  →", "complete without running"))
	b.WriteString(k("↑ ↓", "move in the list"))
	b.WriteString(k("esc", "close the list, then clear the input"))
	b.WriteString(k("ctrl+c", "clear the input; cancel a download; on empty input, quit"))
	b.WriteString(k("ctrl+p ctrl+n", "earlier lines you entered"))
	b.WriteString(k("pgup pgdn", "scroll the output (alt+pgup/pgdn: the logs); or scroll with the trackpad or wheel"))
	b.WriteString(k("shift+← →", "make the player narrower / wider (saved)"))
	b.WriteString(k("mouse", "click the progress bar to seek, a row to run it, a song on the card to play it; right-click a song to queue it (on the card's queue: to remove it); wheel scrolls"))
	b.WriteString(tui.AccentB.Sprint("When the input is empty") + "\n")
	b.WriteString(k("space", "pause / resume"))
	b.WriteString(k("← →", "seek 10 seconds"))
	b.WriteString(k("↑ ↓", "volume"))
	if runtime.GOOS == "darwin" {
		b.WriteString(k("F7 F8 F9", "media keys, from any app: restart / pause / next"))
	} else {
		b.WriteString(k("media keys", "from any app: play/pause, next, previous (restarts the song)"))
	}
	b.WriteString(tui.AccentB.Sprint("Commands") + "\n")
	for _, c := range commands {
		if !c.hidden {
			b.WriteString(k("/"+strings.TrimSpace(c.name+" "+c.args), c.desc))
		}
	}
	if notices := bundledNotices(); notices != "" {
		b.WriteString("\nThis software uses libraries from the FFmpeg project under the LGPLv3, and yt-dlp (GPLv3+).\n" +
			"Licenses and source locations: " + notices + "\n")
	}
	tui.Print(b.String())
}

// bundledNotices returns the path of the third-party notices file installed
// alongside bundled yt-dlp/FFmpeg (the Windows MSI), or "" when the tools come
// from the system instead.
func bundledNotices() string {
	dir := downloader.BundledDir()
	if dir == "" {
		return ""
	}
	p := filepath.Join(dir, "licenses", "THIRD_PARTY_NOTICES.txt")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return p
}
