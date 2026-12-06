//go:build !windows

package tui

// enableVT reports whether the terminal handles ANSI escapes; terminals
// outside Windows do.
func enableVT() bool { return true }
