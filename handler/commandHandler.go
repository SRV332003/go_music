package handler

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/eiannone/keyboard"
)

func HandleCommand(command rune, key keyboard.Key) (success bool) {
	args := []string{}

	success = true

	switch key {
	case keyboard.KeyArrowRight:
		args = append(args, "10")
		skipHandler(args)
		success = false
	case keyboard.KeyArrowLeft:
		args = append(args, "-10")
		skipHandler(args)
		success = false
	case keyboard.KeyArrowUp:
		volumeUpHandler(args)
		success = false
	case keyboard.KeyArrowDown:
		volumeDownHandler(args)
		success = false
	case keyboard.KeySpace:
		pausePlayHandler(args)
		success = false
	case keyboard.KeyCtrlC, keyboard.KeyCtrlD:
		// Raw mode delivers these as keys, not signals.
		fmt.Println()
		exitHandler(args)
	}
	if !success {
		return
	}

	switch command {

	case 'c':
		fmt.Printf("%c\n", command)
		ClearScr()
	case 'p':
		fmt.Printf("%c\n", command)
		pausePlayHandler(args)
	case 's':
		fmt.Printf("%c\n", command)
		advSearchHandler(args)
	case 'r':
		fmt.Printf("%c\n", command)
		randomSongHandler(args)
	case 'q':
		fmt.Printf("%c\n", command)
		exitHandler(args)
	case 'l':
		fmt.Printf("%c\n", command)
		loopHandler(args)
	case 'n':
		fmt.Printf("%c\n", command)
		nextHandler(args)
	case 'h':
		fmt.Printf("%c\n", command)
		help()
	case '+':
		// fmt.Printf("%c\n", command)
		volumeUpHandler(args)
		success = false
	case '-':
		// fmt.Printf("%c\n", command)
		volumeDownHandler(args)
		success = false
	default:
		success = false
	}
	return
}

// stdin is shared by every word command, so input it reads ahead (a pasted
// second line) is kept for the next one instead of being dropped.
var stdin = bufio.NewReader(os.Stdin)

func HandleWordInputs() {
	str, err := stdin.ReadString('\n')
	if err != nil && (err != io.EOF || str == "") {
		// Ctrl+D or a closed stdin: cancel this command.
		fmt.Println()
		return
	}

	HandleWordCommands(strings.TrimSpace(str))
}
