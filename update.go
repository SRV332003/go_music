package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strconv"
	"time"

	"github.com/SRV332003/go_music/appdir"
	"github.com/SRV332003/go_music/downloader"
	"github.com/SRV332003/go_music/updater"
)

// selfUpdate is `go_music update`: it installs the latest release now, from
// the shell, the way the player was installed (as /update does inside the
// player), and updates a user-writable yt-dlp. It returns the exit code.
func selfUpdate() int {
	exe, err := os.Executable()
	if err != nil {
		fmt.Fprintln(os.Stderr, "go_music: cannot find this program:", err)
		return 1
	}
	updater.Cleanup(exe) // what an earlier update on Windows moved aside
	current, ok := updater.ParseVersion(version)
	if !ok {
		fmt.Fprintln(os.Stderr, "This is not a release build (go run, go install or a local build), so it does not update itself. Update it the way you built it.")
		return 1
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	ctx, stop := context.WithTimeout(ctx, 10*time.Minute)
	defer stop()
	logf := func(f string, a ...any) { fmt.Fprintf(os.Stderr, f+"\n", a...) }

	fmt.Printf("go_music %s: looking for a new version…\n", current)
	res, err := updater.Update(ctx, current, exe, logf)
	code := 0
	switch {
	case res.Installed:
		fmt.Printf("Updated to %s. It runs the next time you start go_music.\n", res.Latest)
	case res.Note != "":
		fmt.Println(res.Note)
	case err == nil:
		fmt.Printf("%s is the latest version.\n", current)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "go_music:", err)
		code = 1
	} else if !res.Installed && res.Latest != (updater.Version{}) {
		code = 1 // a newer version is out but was not installed
	}
	// The same as the player's daily look: record it, and keep yt-dlp
	// current.
	if !res.Retry && (err == nil || res.Latest != (updater.Version{})) {
		os.MkdirAll(appdir.Dir(), 0o777)
		os.WriteFile(appdir.Path("update_checked"), []byte(strconv.FormatInt(time.Now().Unix(), 10)+"\n"), 0o666)
	}
	if yerr := downloader.UpdateYtDlp(ctx, logf); yerr != nil {
		logf("yt-dlp: %v", yerr)
	}
	return code
}
