package handler

import (
	"fmt"
	"github.com/SRV332003/go_music/downloader"
	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/eiannone/keyboard"

	"strconv"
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
		fmt.Println("Invalid argument")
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
		fmt.Println("Invalid argument")
		return
	}
	player.Play(filemanager.GetSongByID(i - 1))

}

func advSearchHandler(args []string) {
	song, err := filemanager.AdvSearch()
	if err != nil {
		fmt.Println("No song found")
		return
	}
	player.Play(song)
}

func randomSongHandler(args []string) {
	song := filemanager.GetRandom()
	player.Play(song)
}

func exitHandler(args []string) {
	fmt.Println("Bye Bye! Miss You :')")
	os.Exit(0)
}

func cdHandler(args []string) {
	if len(args) == 0 {
		fmt.Println("Invalid argument")
		return
	}

	filemanager.SetMusicDir(args[0])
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

func ClearScr() {
	cmd := exec.Command("clear")
	cmd.Stdout = os.Stdout
	cmd.Run()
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
l -> toggle the loop
n -> next song
s -> search and play song in music directory
p -> toggle play, pause
q -> exit the player
c -> clear the terminal
h -> show help commands
: -> allows to write word commands.

Words commands:

cd <full-directory-path> --> changes the music directory and reloads the files
: <song-name>            --> show search results of youtube and allow playing/downloading from the results
~ <youtube-song-link>    --> download the audio of the link in music directory and play
skip <second>            --> skip the current song by given seconds (default = 10sec)
ls                       --> shows all songs in music directory with ids
play <id>                --> play the song with given id`)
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
