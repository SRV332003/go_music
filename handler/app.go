package handler

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SRV332003/go_music/cmdname"
	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/tui"

	"golang.org/x/term"
)

// Run runs the terminal UI until the player exits.
func Run(version string) {

	k := func(key, what string) string { return key + tui.Dim.Sprint(" "+what+"   ") }
	tui.Run(tui.Config{
		Complete: complete,
		Status:   status,
		Submit:   Submit,
		Key:      onKey,
		Quit:     Quit,
		Prompt:   "Search songs, paste a YouTube link, or type / for commands",
		Hint:     k("space", "pause") + k("←/→", "seek") + k("↑/↓", "volume") + k("/", "commands") + k("ctrl+c", "quit"),
		Title:    cmdname.Name(),
		Phone:    loadView() == viewPhone,
		Logs:     loadSetting("logs", "on") == "on",
		Banner: []string{
			"",
			tui.AccentB.Sprint(cmdname.Name()) + tui.Muted.Sprintf(" %s  ·  %d songs in %s  ·  next song: %s",
				version, filemanager.LenFiles(), tildePath(filemanager.MusicDir), recom.CurrentMode()),
			"",
			"",
		},
	})
}

// The view setting: the full terminal width, or a phone-sized column in
// the middle. It is saved in ~/.config/dhvani/view.
const (
	viewFull  = "full"
	viewPhone = "phone"
)

func viewFile() string { return filepath.Join(filemanager.ConfigDir(), "view") }

// loadSetting reads a one-word setting from ~/.config/dhvani/<name>.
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

func loadView() string {
	b, _ := os.ReadFile(viewFile())
	if strings.TrimSpace(string(b)) == viewPhone {
		return viewPhone
	}
	return viewFull
}

// viewCmd shows or sets the view.
func viewCmd(arg string) {
	cur := viewFull
	if tui.IsPhone() {
		cur = viewPhone
	}
	switch strings.ToLower(arg) {
	case "":
		tui.Printf("View: %s. Change it with /view full or /view phone.\n", cur)
		return
	case viewFull, viewPhone:
	default:
		tui.Println("Usage: /view [full|phone]")
		return
	}
	v := strings.ToLower(arg)
	saveSetting("view", v)
	tui.SetPhone(v == viewPhone)
	if v == viewPhone && tui.PhoneWidth+2 > termCols() {
		tui.Println("The terminal is too narrow for the phone view; it shows when the terminal is wider.")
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
	}
}

// status is the line above the input box.
func status(w int) string {
	st := player.Now()
	if st.Title == "" {
		return tui.Dim.Sprint("■ ") + tui.Muted.Sprint("Nothing playing") + tui.Dim.Sprint("   type a song name, or / for commands")
	}
	loop := "off"
	if st.Loop {
		loop = "on"
	}
	tags := fmt.Sprintf("vol %d%% · loop %s · next: %s", st.Volume, loop, recom.CurrentMode())
	icon, title := tui.Accent.Sprint("▶ "), tui.Bold.Sprint(st.Title)
	if st.Paused {
		icon, title, tags = tui.Warn.Sprint("❚❚ "), tui.Muted.Sprint(st.Title), "paused · "+tags
	}
	frac := 0.0
	if st.Len > 0 {
		frac = float64(st.Pos) / float64(st.Len)
	}
	times := tui.Muted.Sprint(clock(st.Pos) + " / " + clock(st.Len))
	right := tui.Muted.Sprint(tags)
	// Shorten the bar before dropping the tags; then drop the bar.
	for _, bar := range []int{20, 10} {
		left := icon + title + "  " + tui.Bar(frac, bar) + "  " + times
		if gap := w - tui.Width(left) - tui.Width(right); gap >= 2 {
			return left + fmt.Sprintf("%*s", gap, "") + right
		}
	}
	if left := icon + title + "  " + tui.Bar(frac, 10) + "  " + times; tui.Width(left) <= w {
		return left
	}
	return icon + title + "  " + times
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

func termCols() int {
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil {
		return w
	}
	return 80
}
