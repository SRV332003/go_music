package tui

import (
	"strings"
	"sync/atomic"

	"github.com/fatih/color"
)

// tint is the color the main box's accents take instead of the theme's (the
// song playing's color), or nil for the theme's own.
var tint atomic.Pointer[RGB]

// SetTint makes everything drawn in the accent color in the main box (the
// banner, markers, the input box, lines already printed) take c, from the
// next frame on; nil goes back to the theme's accent. Safe from any
// goroutine.
func SetTint(c *RGB) {
	if c == nil {
		tint.Store(nil)
		return
	}
	v := *c
	tint.Store(&v)
}

// seqOf is the escape sequence that c starts its text with.
func seqOf(c *color.Color) string {
	s, _, _ := strings.Cut(c.Sprint("\x00"), "\x00")
	return s
}

// tinter rewrites the accent's escapes to the tint's, or is nil when there
// is no tint (or no color).
func tinter() *strings.Replacer {
	t := tint.Load()
	if t == nil || color.NoColor || Colors() == ColorsNone {
		return nil
	}
	plain, bold := seqOf(Accent), seqOf(AccentB)
	if plain == "" || bold == "" {
		return nil
	}
	return strings.NewReplacer(bold, "\x1b[1m"+t.Fg(), plain, t.Fg())
}
