package handler

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/SRV332003/go_music/cmdname"
	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/tui"
)

// Run runs the terminal UI until the player exits.
func Run(version string) {
	startMediaKeys()
	startUpdates(ReleaseVersion)
	loadLook()
	mouseOn = loadSetting("mouse", "on") == "on"
	k := func(key, what string) string { return key + tui.Dim.Sprint(" "+what+"   ") }
	tui.Run(tui.Config{
		Panel:    panel,
		SongList: songList,
		Click:    onClick,
		Picture:  picture,
		Mouse:    mouseOn,
		Complete: complete,
		Status:   status,
		Submit:   Submit,
		Key:      onKey,
		Quit:     Quit,
		Prompt:   "Search songs, paste a YouTube link, or type / for commands",
		Hint:     k("space", "pause") + k("←/→", "seek") + k("↑/↓", "volume") + k("/ls", "library") + k("/", "commands") + k("ctrl+c", "quit"),
		Title:    "", // no name on the border
		Width:    loadWidth(),
		Logs:     loadSetting("logs", "on") == "on",
		Banner: []string{
			"",
			tui.AccentB.Sprint(cmdname.Name()) + tui.Muted.Sprintf(" %s  ·  %d songs from %s  ·  next song: %s",
				version, filemanager.LenFiles(), foldersText(), recom.CurrentMode()),
			"",
			"",
		},
	})
}

// loadSetting reads a one-word setting from ~/.go_music/<name>.
func loadSetting(name, def string) string {
	b, err := os.ReadFile(filepath.Join(filemanager.ConfigDir(), name))
	if v := strings.TrimSpace(string(b)); err == nil && v != "" {
		return v
	}
	return def
}

func saveSetting(name, v string) {
	if err := os.MkdirAll(filemanager.ConfigDir(), 0o777); err == nil {
		err = os.WriteFile(filepath.Join(filemanager.ConfigDir(), name), []byte(v+"\n"), 0o666)
		if err != nil {
			tui.Println("Could not save the setting:", err)
		}
	}
}

// logsCmd shows or hides the logs box.
func logsCmd(arg string) {
	switch strings.ToLower(arg) {
	case "":
		on := !tui.LogsShown()
		tui.SetLogs(on)
		saveSetting("logs", map[bool]string{true: "on", false: "off"}[on])
	case "on", "off":
		tui.SetLogs(arg == "on")
		saveSetting("logs", strings.ToLower(arg))
	default:
		tui.Println("Usage: /logs [on|off]")
	}
}

// loadWidth reads the saved width (percent of the terminal), or 0 for the
// default when none is saved or it is not a valid percent.
func loadWidth() int {
	v := loadSetting("width", "")
	if v == "" {
		return 0
	}
	p, err := parsePercent(v)
	if err != nil {
		log.Printf("Ignoring ~/.go_music/width (%q): %v", v, err)
		return 0
	}
	return p
}

// parsePercent reads "60" or "60%" as a width between tui.MinWidth and
// tui.MaxWidth.
func parsePercent(s string) (int, error) {
	p, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if err != nil || p < tui.MinWidth || p > tui.MaxWidth {
		return 0, fmt.Errorf("the width is a percent from %d to %d", tui.MinWidth, tui.MaxWidth)
	}
	return p, nil
}

// widthStep is how much Shift+Left/Right change the width.
const widthStep = 5

// stepWidth makes the player d percent wider (narrower when negative), right
// away, and saves it.
// It steps from the width actually shown and stops at the terminal's floor
// (below it the boxes stay at their minimum columns, so a step would change
// nothing on screen).
func stepWidth(d int) {
	lo, hi := tui.WidthRange()
	before := tui.WidthPercent()
	p := max(lo, min(hi, max(lo, before)+d))
	tui.SetWidth(p) // also when unchanged: the border shows the width at the limit
	if p != before {
		saveSetting("width", strconv.Itoa(p))
	}
}

// floorNote says when a width is below what this terminal can show.
func floorNote(p int) string {
	if lo, _ := tui.WidthRange(); p < lo {
		return fmt.Sprintf(" This terminal is too narrow for it: the player stays at its minimum of %d columns (about %d%%) until the terminal is wider.", tui.MinCols, lo)
	}
	return ""
}

// previewWidth shows the width typed in "/width N" before Enter is pressed,
// and the saved width again for any other input. Called by complete.
func previewWidth(input string) {
	name, arg, ok := strings.Cut(strings.TrimPrefix(input, "/"), " ")
	if ok && strings.HasPrefix(input, "/") && strings.EqualFold(name, "width") {
		if p, err := parsePercent(arg); err == nil {
			tui.PreviewWidth(p)
			return
		}
	}
	tui.PreviewWidth(0)
}

// widthCmd shows or sets the share of the terminal's width the player
// takes. It is saved in ~/.go_music/width.
func widthCmd(arg string) {
	switch arg = strings.ToLower(strings.TrimSpace(arg)); arg {
	case "":
		lo, hi := tui.WidthRange()
		tui.Printf("Width: %d%% of the terminal.%s Change it with /width <%d-%d> or /width default (shift+←/→ in steps).\n",
			tui.WidthPercent(), floorNote(tui.WidthPercent()), lo, hi)
	case "default":
		tui.SetWidth(tui.DefaultWidth)
		if err := os.Remove(filepath.Join(filemanager.ConfigDir(), "width")); err != nil && !os.IsNotExist(err) {
			tui.Println("Could not reset the setting:", err)
		}
		tui.Printf("Width: %d%% (the default).\n", tui.DefaultWidth)
	default:
		p, err := parsePercent(arg)
		if err != nil {
			tui.Printf("Usage: /width <%d-%d>|default (%v)\n", tui.MinWidth, tui.MaxWidth, err)
			return
		}
		tui.SetWidth(p)
		saveSetting("width", strconv.Itoa(p))
		tui.Printf("Width: %d%%.%s\n", p, floorNote(p))
	}
}

// onKey handles the keys that act right away on an empty input.
func onKey(k tui.Key) {
	switch k {
	case tui.KeySpace:
		player.PausePlay()
	case tui.KeyLeft:
		player.Skip(-10)
	case tui.KeyRight:
		player.Skip(10)
	case tui.KeyUp:
		player.ChangeVolume(0.5)
	case tui.KeyDown:
		player.ChangeVolume(-0.5)
	case tui.KeyShiftLeft:
		stepWidth(-widthStep)
	case tui.KeyShiftRight:
		stepWidth(widthStep)
	}
}

// status is the line above the input box.
func status(w int) string {
	return statusLine(player.Now(), fmt.Sprint(recom.CurrentMode()), w)
}

// statusLine lays out the status line for st in w columns. The time always
// shows, then the progress bar, then the title, cut short to the room left
// (never the other way around); the volume/loop/mode tags only show when
// the title still gets a fair share of the line.
func statusLine(st player.State, mode string, w int) string {
	bar.statusW = 0
	if st.Title == "" {
		return tui.Dim.Sprint("■ ") + tui.Muted.Sprint("Nothing playing") + tui.Dim.Sprint("   type a song name, or / for commands")
	}
	loop := "off"
	if st.Loop {
		loop = "on"
	}
	tags := fmt.Sprintf("vol %d%% · loop %s · next: %s", st.Volume, loop, mode)
	icon, style := tui.Accent.Sprint("▶ "), tui.Bold
	if st.Paused {
		icon, style, tags = tui.Warn.Sprint("❚❚ "), tui.Muted, "paused · "+tags
	}
	frac := 0.0
	if st.Len > 0 {
		frac = float64(st.Pos) / float64(st.Len)
	}
	// The position takes as many columns as the length, so the title does
	// not get a column shorter when the minutes gain a digit.
	length := clock(st.Len)
	times := tui.Muted.Sprintf("%*s / %s", len(length), clock(st.Pos), length)
	right := tui.Muted.Sprint(tags)
	titleW := tui.Width(st.Title)

	// Tried in order: the first whose title gets at least minTitle columns
	// (or all it needs, when shorter) wins.
	layouts := []struct {
		bar      int // 0: no bar
		tags     bool
		minTitle int
	}{
		{20, true, 24}, {10, true, 24}, // tags only beside a fair share of title
		{20, false, 16}, {10, false, 10}, {6, false, 4},
		{0, false, 1}, // too narrow for a bar: the time still shows
	}
	for _, l := range layouts {
		fixed := tui.Width(icon) + 2 + tui.Width(times)
		if l.bar > 0 {
			fixed += l.bar + 2
		}
		if l.tags {
			fixed += 2 + tui.Width(right)
		}
		room := w - fixed
		if room < min(titleW, l.minTitle) {
			continue
		}
		left := icon + style.Sprint(tui.Truncate(st.Title, room)) + "  "
		if l.bar > 0 {
			bar.statusX0, bar.statusW = tui.Width(left), l.bar
			left += tui.Bar(frac, l.bar) + "  "
		}
		left += times
		if !l.tags {
			return left
		}
		return left + fmt.Sprintf("%*s", w-tui.Width(left)-tui.Width(right), "") + right
	}
	return tui.Truncate(icon+times, w) // not even a column for the title
}

// tildePath writes the home folder as ~.
func tildePath(p string) string {
	home, err := os.UserHomeDir()
	if err == nil && home != "" && strings.HasPrefix(p, home) {
		return "~" + p[len(home):]
	}
	return p
}

func clock(d time.Duration) string {
	s := int(d.Seconds())
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// foldersText names the library's folders for the banner: the one folder,
// or how many there are.
func foldersText() string {
	f := filemanager.Folders()
	if len(f) == 1 {
		return tildePath(f[0])
	}
	return fmt.Sprintf("%d folders", len(f))
}
