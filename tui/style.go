package tui

import (
	"fmt"
	"hash/fnv"
	"os"
	"strings"
	"unicode"

	"github.com/fatih/color"
)

// Clean removes the invisible format characters (Unicode category Cf: zero
// width spaces and joiners, direction marks, soft hyphens...) from s. Width
// counts them as zero columns, but some terminals draw them a column wide,
// which pushes the rest of a row (and the box border after it) out of line.
// YouTube titles carry them often. Everything shown goes through it.
func Clean(s string) string {
	clean := true
	for _, r := range s {
		if unicode.Is(unicode.Cf, r) {
			clean = false
			break
		}
	}
	if clean {
		return s
	}
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

// ColorMode is how many colors the terminal shows.
type ColorMode int

const (
	ColorsNone ColorMode = iota // NO_COLOR
	Colors256
	ColorsTrue
)

// Colors is what the terminal supports: 24-bit when it says so (COLORTERM,
// or a terminal known to), else 256 colors, which every terminal the UI
// runs in shows.
func Colors() ColorMode {
	if color.NoColor {
		return ColorsNone
	}
	ct := strings.ToLower(os.Getenv("COLORTERM"))
	if ct == "truecolor" || ct == "24bit" {
		return ColorsTrue
	}
	switch os.Getenv("TERM_PROGRAM") {
	case "iTerm.app", "WezTerm", "ghostty", "vscode", "Hyper", "Tabby":
		return ColorsTrue
	}
	if os.Getenv("WT_SESSION") != "" { // Windows Terminal
		return ColorsTrue
	}
	return Colors256
}

// RGB is a 24-bit color.
type RGB struct{ R, G, B uint8 }

// Fg is the escape that sets the text color to c (24-bit, or the nearest
// of the 256 colors), "" without colors.
func (c RGB) Fg() string { return c.sgr(38) }

// Bg is the escape that sets the background to c.
func (c RGB) Bg() string { return c.sgr(48) }

func (c RGB) sgr(base int) string {
	switch Colors() {
	case ColorsTrue:
		return fmt.Sprintf("\x1b[%d;2;%d;%d;%dm", base, c.R, c.G, c.B)
	case Colors256:
		return fmt.Sprintf("\x1b[%d;5;%dm", base, c.To256())
	}
	return ""
}

// Paint colors s with c, and resets after it.
func (c RGB) Paint(s string) string {
	if color.NoColor || s == "" {
		return s
	}
	return c.Fg() + s + "\x1b[0m"
}

// PaintB is Paint in bold.
func (c RGB) PaintB(s string) string {
	if color.NoColor || s == "" {
		return s
	}
	return "\x1b[1m" + c.Fg() + s + "\x1b[0m"
}

// Mix is c moved toward o by t (0: c, 1: o).
func (c RGB) Mix(o RGB, t float64) RGB {
	m := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*t + 0.5) }
	return RGB{m(c.R, o.R), m(c.G, o.G), m(c.B, o.B)}
}

// cube is the six levels of the 6×6×6 color cube of the 256 colors.
var cube = [6]int{0, 95, 135, 175, 215, 255}

// To256 is the nearest of the 256 colors (the color cube or the greys).
func (c RGB) To256() int {
	idx := func(v uint8) int {
		best := 0
		for i, l := range cube {
			if abs(int(v)-l) < abs(int(v)-cube[best]) {
				best = i
			}
		}
		return best
	}
	r, g, b := idx(c.R), idx(c.G), idx(c.B)
	cr, cg, cb := cube[r], cube[g], cube[b]
	cubeDist := sq(int(c.R)-cr) + sq(int(c.G)-cg) + sq(int(c.B)-cb)
	// The grey ramp: 232-255 are 8, 18, ..., 238.
	avg := (int(c.R) + int(c.G) + int(c.B)) / 3
	gi := max(0, min(23, (avg-8+5)/10))
	gv := 8 + gi*10
	greyDist := sq(int(c.R)-gv) + sq(int(c.G)-gv) + sq(int(c.B)-gv)
	if greyDist < cubeDist {
		return 232 + gi
	}
	return 16 + 36*r + 6*g + b
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func sq(x int) int { return x * x }

// Theme is a palette: the accent and the greys the UI and the app use.
type Theme struct {
	Name, Desc string
	Accent     RGB // the main color (borders of the input, markers, bars)
	Text       RGB // bright text
	Muted      RGB // secondary text
	Dim        RGB // borders, hints
	Track      RGB // the empty part of a bar
	Warn       RGB
	Red        RGB
	SongColors bool // tint the now-playing card with each song's own color
}

// Themes are the palettes /theme offers; the first is the default.
var Themes = []Theme{
	{Name: "cyan", Desc: "the classic: cyan on grey", Accent: RGB{80, 200, 220}, Text: RGB{230, 230, 230}, Muted: RGB{130, 130, 140}, Dim: RGB{85, 85, 95}, Track: RGB{55, 55, 62}, Warn: RGB{230, 190, 80}, Red: RGB{235, 85, 85}, SongColors: true},
	{Name: "warm", Desc: "amber and rose", Accent: RGB{255, 170, 70}, Text: RGB{240, 228, 215}, Muted: RGB{160, 135, 120}, Dim: RGB{105, 88, 80}, Track: RGB{65, 52, 48}, Warn: RGB{255, 215, 100}, Red: RGB{240, 95, 110}, SongColors: true},
	{Name: "mono", Desc: "greys only, no song colors", Accent: RGB{235, 235, 235}, Text: RGB{235, 235, 235}, Muted: RGB{140, 140, 140}, Dim: RGB{90, 90, 90}, Track: RGB{55, 55, 55}, Warn: RGB{200, 200, 200}, Red: RGB{200, 200, 200}},
	{Name: "contrast", Desc: "bright text, yellow accent (easier to read)", Accent: RGB{255, 225, 0}, Text: RGB{255, 255, 255}, Muted: RGB{215, 215, 215}, Dim: RGB{160, 160, 160}, Track: RGB{90, 90, 90}, Warn: RGB{255, 160, 0}, Red: RGB{255, 90, 90}},
}

// The theme in use. Read it with CurrentTheme.
var theme = Themes[0]

// CurrentTheme is the palette in use.
func CurrentTheme() Theme { return theme }

// FindTheme returns the theme called name.
func FindTheme(name string) (Theme, bool) {
	for _, t := range Themes {
		if strings.EqualFold(t.Name, name) {
			return t, true
		}
	}
	return Theme{}, false
}

// SetTheme switches the palette. Lines already printed keep their colors;
// everything drawn from state (boxes, status, card, list) changes at the
// next frame. Call it before Run, or on the UI goroutine.
func SetTheme(t Theme) {
	u.mu.Lock()
	defer u.mu.Unlock()
	theme = t
	applyTheme(t)
	u.invalidate()
	u.redrawLocked()
}

// The exported colors as first defined: the default theme uses the
// terminal's own cyan and greys, so it follows the terminal's palette.
var original = map[*color.Color]color.Color{}

func init() {
	for _, c := range []*color.Color{Accent, AccentB, Bold, Muted, Dim, Warn, Red, RedB} {
		original[c] = *c
	}
}

// applyTheme points the exported colors at the theme.
func applyTheme(t Theme) {
	if t.Name == Themes[0].Name {
		for c, v := range original {
			*c = v
		}
		return
	}
	set := func(c *color.Color, rgb RGB, bold, faint bool) {
		attrs := []color.Attribute{}
		if bold {
			attrs = append(attrs, color.Bold)
		}
		if faint {
			attrs = append(attrs, color.Faint)
		}
		switch Colors() {
		case ColorsTrue:
			attrs = append(attrs, 38, 2, color.Attribute(rgb.R), color.Attribute(rgb.G), color.Attribute(rgb.B))
		default:
			attrs = append(attrs, 38, 5, color.Attribute(rgb.To256()))
		}
		*c = *color.New(attrs...)
	}
	set(Accent, t.Accent, false, false)
	set(AccentB, t.Accent, true, false)
	set(Bold, t.Text, true, false)
	set(Muted, t.Muted, false, false)
	set(Dim, t.Dim, false, false)
	set(Warn, t.Warn, false, false)
	set(Red, t.Red, false, false)
	set(RedB, t.Red, true, false)
}

// SongColor is a color for name (an artist, say): the same name always gets
// the same one, picked from bright colors that read well on a dark screen.
func SongColor(name string) RGB {
	palette := []RGB{
		{90, 200, 250}, {100, 220, 170}, {170, 230, 90}, {250, 200, 80},
		{250, 140, 90}, {245, 105, 130}, {225, 120, 220}, {165, 135, 250},
		{110, 160, 255}, {80, 220, 220}, {240, 170, 200}, {200, 210, 110},
	}
	h := fnv.New32a()
	h.Write([]byte(strings.ToLower(strings.TrimSpace(name))))
	return palette[h.Sum32()%uint32(len(palette))]
}
