package handler

import (
	"fmt"
	"github.com/SRV332003/go_music/downloader"
	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"
	"strings"
)

func HandleWordCommands(s string) {

	if len(s) == 0 {
		fmt.Println("\b")
		return
	}

	if s[0] == ':' {
		handleSearch(s[1:])

	} else if s[0] == '~' {

		name, dest, err := downloader.Getfile(strings.TrimSpace(s[1:]))
		if err != nil {
			fmt.Println("Download failed:", err)
			return
		}
		player.Play(filemanager.AddSong(name, dest))

	} else {
		command := strings.Split(s, " ")[0]
		command = strings.ToLower(command)
		command = strings.TrimSpace(command)
		args := strings.Split(s, " ")[1:]

		switch command {

		case "ls":
			lsHandler(args)
		case "play":
			playHandler(args)
		case "cd":
			cdHandler(args)
		case "skip":
			skipHandler(args)

		}
	}

}
