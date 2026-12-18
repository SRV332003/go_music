package main

import (
	"fmt"
	"log"
	"os"
	"os/signal"
	"regexp"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/SRV332003/go_music/appdir"
	"github.com/SRV332003/go_music/cmdname"
	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/handler"
	"github.com/SRV332003/go_music/mediakeys"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/tui"
)

// Set by GoReleaser at release build time (-X main.version=...). Local
// builds keep the defaults and take what Go recorded in the binary instead.
var (
	version = ""
	commit  = ""
	date    = ""
	builtBy = ""
)

// versionText describes this build.
func versionText() string {
	v, c, d, by := version, commit, date, builtBy
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				if c == "" {
					c = s.Value
				}
			case "vcs.time":
				if d == "" {
					d = s.Value
				}
			}
		}
		if v == "" {
			// e.g. v1.2.1-0.2026...-d48634d2074a (+dirty with uncommitted
			// changes), or (devel) under go run.
			v = info.Main.Version
		}
	}
	if v == "" {
		v = "unknown"
	}
	out := "go_music " + v
	if len(c) > 7 {
		c = c[:7]
	}
	if c != "" {
		out += "\ncommit " + c
	}
	if d != "" {
		out += "\nbuilt " + d
	}
	if by != "" {
		out += " by " + by
	}
	return out
}

func main() {

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "--version", "-v", "version":
			fmt.Println(versionText())
			return
		case "update", "--update", "-u":
			os.Exit(selfUpdate())
		}
	}

	// System logs go to the UI's logs box (kept from here, shown once the
	// UI runs).
	log.SetFlags(log.Ltime)
	log.SetOutput(tui.LogWriter())

	appdir.Migrate() // ~/.config/dhvani -> ~/.go_music, before anything reads it
	filemanager.Load()
	cmdname.PromptFirstRun() // before the UI takes the terminal
	recom.Load()

	// The terminal is in raw mode, so Ctrl+C is a key, not a signal; these
	// come from outside (kill, a closed terminal). Quit saves the history
	// and gives the terminal back.
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
	go func() {
		<-sig
		tui.Post(handler.Quit)
	}()

	// macOS delivers media keys only to a Cocoa run loop on the main
	// thread, so the UI runs on another goroutine.
	handler.ReleaseVersion = version
	mediakeys.RunMain(func() { handler.Run(shortVersion()) })
}

// shortVersion is the version for the banner, e.g. v1.3.0.
func shortVersion() string {
	v := version
	if v == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			v = info.Main.Version
		}
	}
	if v == "" || v == "(devel)" {
		return "dev"
	}
	return bannerVersion(v)
}

// describe is `git describe` output past a tag: "-3-gf82559b" (commits
// since the tag and the commit), maybe with "-dirty".
var describe = regexp.MustCompile(`-\d+-g[0-9a-f]{7,}(-dirty)?$`)

// bannerVersion keeps the release a version names: v1.4.0 from
// "v1.4.0-1-gf82559b-dirty" (git describe) or "v1.4.0+dirty", and
// v1.4.1-dev from a pseudo-version. --version still prints it whole.
func bannerVersion(v string) string {
	v = strings.TrimSuffix(strings.TrimSuffix(v, "+dirty"), "-dirty")
	if i := strings.Index(v, "-0."); i > 0 { // a pseudo-version: keep the base
		return v[:i] + "-dev"
	}
	return describe.ReplaceAllString(v, "")
}
