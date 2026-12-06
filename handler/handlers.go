package handler

import (
	"fmt"
	"github.com/SRV332003/go_music/cmdname"
	"github.com/SRV332003/go_music/downloader"
	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/recom"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/eiannone/keyboard"

	"strconv"
	"strings"
)

func loopHandler(args []string) {
	if player.GetLoop() {
		player.SetLoop(false)
		fmt.Println("Okay, I won't repeat it :)")
		return
	} else {
		player.SetLoop(true)
		fmt.Println("Okay, I'll repeat it :)")
		return
	}
}

func skipHandler(args []string) {
	if len(args) == 0 {
		player.Skip(10)
		return
	}
	i, err := strconv.Atoi(args[0])
	if err != nil {
		fmt.Println("Usage: skip <seconds>  (negative goes back)")
		return
	}
	player.Skip(i)
}

func playHandler(args []string) {
	if len(args) == 0 {
		player.PausePlay()
		return
	}

	i, err := strconv.Atoi(args[0])
	if err != nil {
		fmt.Println("Usage: play <id>  (ids are shown by ls)")
		return
	}
	player.Play(filemanager.GetSongByID(i - 1))

}

func advSearchHandler(args []string) {
	if filemanager.LenFiles() == 0 {
		fmt.Println("No songs in", filemanager.MusicDir)
		return
	}
	song, err := filemanager.AdvSearch()
	if err != nil {
		fmt.Println("No song found")
		return
	}
	player.Play(song)
}

func randomSongHandler(args []string) {
	song := filemanager.GetRandom()
	if song.Path == "" {
		fmt.Println("No songs in", filemanager.MusicDir)
		return
	}
	player.PlayRandom(song)
}

// aliasHandler shows, sets or removes the custom command name that starts
// the player in addition to go_music.
func aliasHandler(args []string) {
	switch {
	case len(args) == 0:
		if name := cmdname.Current(); name != "" {
			fmt.Printf("Start the player with `%s` or `%s`.\n", name, cmdname.DefaultName)
		} else {
			fmt.Println("No custom command name. Set one with: alias <name>")
		}
	case len(args) == 1 && args[0] == "remove":
		if err := cmdname.Remove(); err != nil {
			fmt.Println(err)
		}
	case len(args) == 1:
		if err := cmdname.Set(args[0]); err != nil {
			fmt.Println(err)
		}
	default:
		fmt.Println("Usage: alias <name> | alias remove | alias")
	}
}

func exitHandler(args []string) {
	player.Shutdown()
	fmt.Println("Bye Bye! Miss You :')")
	os.Exit(0)
}

func cdHandler(dir string) {
	if dir == "" {
		fmt.Println("Usage: cd <folder>  (or `cd default` for ~/Music)")
		return
	}
	filemanager.SetMusicDir(dir)
}

// modeHandler shows or sets how the next song is chosen.
func modeHandler(args []string) {
	switch len(args) {
	case 0:
		fmt.Print(recom.Status())
	case 1:
		if err := recom.SetMode(recom.Mode(strings.ToLower(args[0]))); err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println("Next song mode:", strings.ToLower(args[0]))
	default:
		fmt.Println("Usage: mode [random|gsp|mix]")
	}
}

func nextHandler(args []string) {
	player.Next()
}

func lsHandler(args []string) {
	filemanager.ListFiles()
}

func pausePlayHandler(args []string) {
	player.PausePlay()
}

// ClearScr clears the terminal. There is no `clear` command on Windows, so
// it uses `cls` there and ANSI escapes (what `clear` prints) elsewhere.
func ClearScr() {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("cmd", "/c", "cls")
		cmd.Stdout = os.Stdout
		cmd.Run()
		return
	}
	fmt.Print("\033[H\033[2J\033[3J")
}

func volumeUpHandler(args []string) {
	player.ChangeVolume(0.5)
}

func volumeDownHandler(args []string) {
	player.ChangeVolume(-0.5)
}

func help() {
	ClearScr()
	fmt.Printf(`For basic usage you can refer the following commands:

r -> random song in home music directory ~/Music
l -> toggle the loop (off by default)
n -> next song (chosen by the next song mode, see the mode command)
s -> search and play song in music directory
p -> toggle play, pause
q -> exit the player (also Ctrl+C)
c -> clear the terminal
h -> show help commands
: -> allows to write word commands.

Words commands:

cd <folder>              --> changes the music directory and reloads the files (cd default = ~/Music)
: <song-name>            --> show search results of youtube and allow playing/downloading from the results
~ <youtube-song-link>    --> download the audio of the link in music directory and play
skip <second>            --> skip the current song by given seconds (default = 10sec)
ls                       --> shows all songs in music directory with ids
play <id>                --> play the song with given id
alias <name>             --> start the player with <name> as well as go_music (alias = show, alias remove = delete)
mode [random|gsp|mix]    --> how the next song is chosen: random, from your listening habits (gsp), or 50/50 (mix, default); mode alone shows what was learned`)
	if notices := bundledNotices(); notices != "" {
		fmt.Print("\n\nThis software uses libraries from the FFmpeg project under the LGPLv3, and yt-dlp (GPLv3+).\n" +
			"Licenses and source locations: " + notices)
	}
	fmt.Print("\n\nPress any key to continue...")
	keyboard.GetSingleKey()
	ClearScr()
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
