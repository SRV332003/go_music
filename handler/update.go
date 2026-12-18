package handler

import (
	"context"
	"log"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/SRV332003/go_music/appdir"
	"github.com/SRV332003/go_music/downloader"
	"github.com/SRV332003/go_music/tui"
	"github.com/SRV332003/go_music/updater"
)

// The automatic update (/update): a release build looks for a new release
// in the background, at most once a day (the time of the last look is in
// ~/.go_music/update_checked), and installs it; it runs from the next start.
// A release still being published is looked at again an hour later. Each
// daily look also runs `yt-dlp -U` on a user-writable yt-dlp.
var upd struct {
	mu      sync.Mutex
	current updater.Version
	release bool // a release build: only those update
	running bool // a look is under way
	done    bool // a new version is installed: nothing more to do until a restart
}

// updateDelay is how long after the start the first look waits, so it
// does not compete with the start.
const updateDelay = 15 * time.Second

// ReleaseVersion is the version GoReleaser stamped into a release build
// (main.version); "" in any other build. Only release builds update
// themselves: a local build made at a tag looks like a release in the
// banner, and must not be replaced by one.
var ReleaseVersion string

// startUpdates starts the background updates for this version, when it
// is a release and they are on (/update off turns them off).
func startUpdates(version string) {
	if exe, err := os.Executable(); err == nil {
		updater.Cleanup(exe) // what an update on Windows moved aside
	}
	v, ok := updater.ParseVersion(version)
	upd.current, upd.release = v, ok
	if !ok {
		log.Printf("updater: %q is not a release build, so it does not update itself", version)
		return
	}
	go func() {
		time.Sleep(updateDelay)
		for {
			if loadSetting("auto_update", "on") == "on" && time.Since(lastUpdateCheck()) >= updater.Every {
				runUpdate(false)
			}
			upd.mu.Lock()
			done := upd.done
			upd.mu.Unlock()
			if done {
				return
			}
			time.Sleep(time.Hour)
		}
	}()
}

func lastUpdateCheck() time.Time {
	b, err := os.ReadFile(appdir.Path("update_checked"))
	if err != nil {
		return time.Time{}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return time.Time{}
	}
	return time.Unix(n, 0)
}

// runUpdate looks for a new release and installs it. asked is true for
// /update: then it also says when there is nothing new, and the spinner
// shows. It runs on any goroutine; what it says is printed.
func runUpdate(asked bool) {
	upd.mu.Lock()
	if upd.running || upd.done {
		running, done := upd.running, upd.done
		upd.mu.Unlock()
		if asked && running {
			tui.Println(tui.Muted.Sprint("Already looking for a new version."))
		} else if asked && done {
			tui.Println("A new version is installed. Restart the player to use it.")
		}
		return
	}
	upd.running = true
	upd.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	finish := func() {}
	if asked {
		finish = tui.Busy("looking for a new version…", cancel)
	}
	exe, _ := os.Executable()
	res, err := updater.Update(ctx, upd.current, exe, log.Printf)
	finish()
	if err != nil {
		log.Printf("updater: %v", err)
	}
	// A failed look (offline, say) or a release still being published is
	// tried again in an hour; anything else waits a day.
	looked := !res.Retry && (err == nil || res.Latest != (updater.Version{}))
	if looked {
		os.MkdirAll(appdir.Dir(), 0o777)
		os.WriteFile(appdir.Path("update_checked"), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o666)
		// yt-dlp goes out of date with YouTube: keep it current too.
		if yerr := downloader.UpdateYtDlp(ctx, log.Printf); yerr != nil {
			log.Printf("updater: %v", yerr)
		}
	}

	upd.mu.Lock()
	upd.running = false
	upd.done = res.Installed
	upd.mu.Unlock()

	switch {
	case res.Retry && !asked:
		// Quiet: the next hourly look will most likely install it.
	case res.Note != "":
		mark := tui.Accent.Sprint("↑ ")
		tui.Println(mark + res.Note)
		if res.Installed {
			tui.Flash("updated to " + res.Latest.String() + " · restart to use it")
		}
	case err != nil && asked:
		tui.Println("Could not look for a new version:", err)
	case asked:
		tui.Println(tui.Muted.Sprintf("%s is the latest version.", upd.current))
	}
}

// updateCmd looks for a new version now (/update), or turns the automatic
// updates on or off.
func updateCmd(arg string) {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "":
		if !upd.release {
			tui.Println("This is not a release build (go run, go install or a local build), so it does not update itself. Update it the way you built it.")
			return
		}
		go runUpdate(true)
	case "on", "off":
		saveSetting("auto_update", strings.ToLower(arg))
		if strings.EqualFold(arg, "on") {
			tui.Println("Automatic updates are on: the player looks for a new version once a day and installs it for the next start.")
		} else {
			tui.Println("Automatic updates are off. /update looks for a new version when you ask.")
		}
	default:
		tui.Println("Usage: /update [on|off]")
	}
}
