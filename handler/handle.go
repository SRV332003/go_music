package handler

import (
	"fmt"
	"strings"
)

func HandleWordCommands(s string) {

	if len(s) == 0 {
		fmt.Println("\b")
		return
	}

	if s[0] == ':' {
		handleSearch(strings.TrimSpace(s[1:]))

	} else if s[0] == '~' {
		downloadAndPlay(strings.TrimSpace(s[1:]))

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
