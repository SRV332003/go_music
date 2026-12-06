package main

import (
	"fmt"
	"os"

	"github.com/SRV332003/go_music/cmdname"
	"github.com/SRV332003/go_music/handler"
	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/recom"

	"github.com/eiannone/keyboard"
	"github.com/fatih/color"
)

func main() {

	if !cmdname.PromptFirstRun() {
		handler.ClearScr()
	}
	recom.Load()
	fmt.Print(color.CyanString("dhvani > "))

	for {

		char, key, err := keyboard.GetSingleKey()
		if err != nil {
			// No usable terminal (stdin closed or not a terminal).
			fmt.Fprintln(os.Stderr, "\nCannot read the keyboard:", err)
			player.Shutdown()
			os.Exit(1)
		}

		if char == ':' {

			fmt.Print(color.HiRedString("\rdhvani >> "))
			handler.HandleWordInputs()
			fmt.Print(color.CyanString("dhvani > "))

		} else {

			if handler.HandleCommand(char, key) {
				fmt.Print(color.CyanString("dhvani > "))
				continue
			} else {
				fmt.Print(color.CyanString("\rdhvani > "))
			}
		}
	}

}
