// Package art draws a song's cover in the terminal: the picture embedded
// in the mp3 (see package tags), shrunk to a few cells and drawn with
// half-block characters (two pixels per cell, the top one as the text color
// and the bottom one as the background). It also finds the cover's main
// color, which tints the now-playing card.
package art

import (
	"bytes"
	"image"
	_ "image/jpeg" // the decoders the covers need
	_ "image/png"
	"log"
	"math"
	"path/filepath"
	"strings"
	"sync"

	"github.com/SRV332003/go_music/tags"
	"github.com/SRV332003/go_music/tui"
)

// Cover is a song's picture, scaled to a size of cells.
type Cover struct {
	Rows   []string // one string per cell row, colored
	Accent tui.RGB  // its main color
	Has    bool     // false: the song has no picture (Rows is empty)
}

type key struct {
	path       string
	cols, rows int
	colors     tui.ColorMode
}

var (
	mu      sync.Mutex
	covers  = map[key]*Cover{}
	loading = map[key]bool{}
	order   []key // oldest first, to keep the cache small
)

const keep = 24 // covers kept

// Get returns the cover of the mp3 at path drawn in cols×rows cells, or
// nil while it is loaded in the background; ready is called (from another
// goroutine) once it is.
func Get(path string, cols, rows int, ready func()) *Cover {
	k := key{path, cols, rows, tui.Colors()}
	mu.Lock()
	defer mu.Unlock()
	if c, ok := covers[k]; ok {
		return c
	}
	if !loading[k] {
		loading[k] = true
		go func() {
			c := load(path, cols, rows)
			mu.Lock()
			delete(loading, k)
			covers[k] = c
			order = append(order, k)
			if len(order) > keep {
				delete(covers, order[0])
				order = order[1:]
			}
			mu.Unlock()
			if ready != nil {
				ready()
			}
		}()
	}
	return nil
}

func load(path string, cols, rows int) *Cover {
	t, err := tags.Read(path)
	if err != nil || len(t.Picture) == 0 {
		return &Cover{}
	}
	img, _, err := image.Decode(bytes.NewReader(t.Picture))
	if err != nil {
		log.Printf("art: %s: %v", filepath.Base(path), err)
		return &Cover{}
	}
	img = crop(img, float64(cols)/float64(rows*2))
	px := scale(img, cols, rows*2)
	return &Cover{Rows: render(px, cols, rows), Accent: accent(px), Has: true}
}

// crop cuts img to the aspect ratio (width/height) from its middle, after
// removing the black bars YouTube thumbnails often have.
func crop(img image.Image, aspect float64) image.Image {
	b := trimBars(img)
	w, h := float64(b.Dx()), float64(b.Dy())
	if w <= 0 || h <= 0 {
		return img
	}
	if w/h > aspect {
		nw := int(h * aspect)
		x0 := b.Min.X + (b.Dx()-nw)/2
		b = image.Rect(x0, b.Min.Y, x0+nw, b.Max.Y)
	} else {
		nh := int(w / aspect)
		y0 := b.Min.Y + (b.Dy()-nh)/2
		b = image.Rect(b.Min.X, y0, b.Max.X, y0+nh)
	}
	return subImage{img, b}
}

type subImage struct {
	image.Image
	r image.Rectangle
}

func (s subImage) Bounds() image.Rectangle { return s.r }

// trimBars is img's bounds without the dark bars at its top and bottom
// (or sides), as letterboxed thumbnails have.
func trimBars(img image.Image) image.Rectangle {
	b := img.Bounds()
	dark := func(x0, y0, x1, y1 int) bool {
		var sum, n float64
		stepX, stepY := max(1, (x1-x0)/32), max(1, (y1-y0)/32)
		for y := y0; y < y1; y += stepY {
			for x := x0; x < x1; x += stepX {
				r, g, bl, _ := img.At(x, y).RGBA()
				sum += float64(r+g+bl) / 3 / 257
				n++
			}
		}
		return n > 0 && sum/n < 18
	}
	t, btm := b.Min.Y, b.Max.Y
	for t < btm-8 && dark(b.Min.X, t, b.Max.X, t+1) {
		t++
	}
	for btm > t+8 && dark(b.Min.X, btm-1, b.Max.X, btm) {
		btm--
	}
	l, r := b.Min.X, b.Max.X
	for l < r-8 && dark(l, t, l+1, btm) {
		l++
	}
	for r > l+8 && dark(r-1, t, r, btm) {
		r--
	}
	if (btm-t)*(r-l) < b.Dx()*b.Dy()/4 { // a mostly dark picture: keep it
		return b
	}
	return image.Rect(l, t, r, btm)
}

// scale averages img down to w×h pixels.
func scale(img image.Image, w, h int) [][]tui.RGB {
	b := img.Bounds()
	px := make([][]tui.RGB, h)
	for y := range px {
		px[y] = make([]tui.RGB, w)
		y0 := b.Min.Y + y*b.Dy()/h
		y1 := max(y0+1, b.Min.Y+(y+1)*b.Dy()/h)
		for x := range px[y] {
			x0 := b.Min.X + x*b.Dx()/w
			x1 := max(x0+1, b.Min.X+(x+1)*b.Dx()/w)
			var r, g, bl, n uint64
			stepX, stepY := max(1, (x1-x0)/8), max(1, (y1-y0)/8)
			for yy := y0; yy < y1; yy += stepY {
				for xx := x0; xx < x1; xx += stepX {
					cr, cg, cb, _ := img.At(xx, yy).RGBA()
					r, g, bl, n = r+uint64(cr>>8), g+uint64(cg>>8), bl+uint64(cb>>8), n+1
				}
			}
			px[y][x] = tui.RGB{R: uint8(r / n), G: uint8(g / n), B: uint8(bl / n)}
		}
	}
	return px
}

// render draws pixels (rows*2 of them high) as rows of "▀" cells.
func render(px [][]tui.RGB, cols, rows int) []string {
	out := make([]string, rows)
	for y := 0; y < rows; y++ {
		var b strings.Builder
		for x := 0; x < cols; x++ {
			top, bot := px[2*y][x], px[2*y+1][x]
			b.WriteString(top.Fg())
			b.WriteString(bot.Bg())
			b.WriteString("▀")
		}
		b.WriteString("\x1b[0m")
		out[y] = b.String()
	}
	return out
}

// accent is the picture's main color: the average of its most colorful
// pixels, made bright enough to read as text on a dark screen.
func accent(px [][]tui.RGB) tui.RGB {
	type hsv struct {
		c    tui.RGB
		s, v float64
	}
	var all []hsv
	for _, row := range px {
		for _, c := range row {
			r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
			mx, mn := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
			s := 0.0
			if mx > 0 {
				s = (mx - mn) / mx
			}
			all = append(all, hsv{c, s, mx})
		}
	}
	var r, g, b, w float64
	for _, p := range all {
		weight := p.s * p.s * p.v // colorful and not dark
		r += float64(p.c.R) * weight
		g += float64(p.c.G) * weight
		b += float64(p.c.B) * weight
		w += weight
	}
	if w < 0.5 { // a grey picture: no color of its own
		return tui.RGB{}
	}
	c := tui.RGB{R: uint8(r / w), G: uint8(g / w), B: uint8(b / w)}
	return readable(c)
}

// readable brightens c until it reads well on a dark background, keeping
// its hue.
func readable(c tui.RGB) tui.RGB {
	lum := func(c tui.RGB) float64 { return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B) }
	for i := 0; i < 12 && lum(c) < 140; i++ {
		c = c.Mix(tui.RGB{R: 255, G: 255, B: 255}, 0.12)
		// Push the strongest channel up, so the color stays a color.
		mx := max(c.R, c.G, c.B)
		if mx < 250 {
			f := 250 / float64(mx)
			c = tui.RGB{R: uint8(math.Min(255, float64(c.R)*f)), G: uint8(math.Min(255, float64(c.G)*f)), B: uint8(math.Min(255, float64(c.B)*f))}
		}
	}
	return c
}
