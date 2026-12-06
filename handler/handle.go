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
		fields := strings.Fields(s)
		command := strings.ToLower(fields[0])
		args := fields[1:]

		switch command {

		case "ls":
			lsHandler(args)
		case "play":
			playHandler(args)
		case "cd":
			// The path is the rest of the line, so it may contain spaces.
			cdHandler(strings.TrimSpace(s[len(fields[0]):]))
		case "skip":
			skipHandler(args)
		case "alias":
			aliasHandler(args)
		case "mode":
			modeHandler(args)
		case "exit":
			// Leave command mode (as documented in Usage.md).
		default:
			fmt.Printf("Unknown command %q. Press h for help.\n", command)
		}
	}

}
