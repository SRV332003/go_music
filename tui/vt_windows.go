package tui

import (
	"os"

	"golang.org/x/sys/windows"
)

// enableVT turns on ANSI escape handling in the Windows console, which the
// editor draws with. It reports false on consoles without it (before
// Windows 10), where the UI falls back to a plain line.
func enableVT() bool {
	h := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return false
	}
	return windows.SetConsoleMode(h, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING) == nil
}
