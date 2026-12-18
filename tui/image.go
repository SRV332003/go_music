package tui

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
)

// Pictures: real images drawn over cells of the panel with the kitty
// graphics protocol (https://sw.kovidgoyal.net/kitty/graphics-protocol/),
// for terminals that speak it (kitty, Ghostty, WezTerm and others). At
// start Run asks the terminal (queryGraphics); its answers come in as
// input (APC sequences, which the key parser hands to gotAPC). Each
// picture tick asks the app for its picture (Config.Picture) and, when it
// changed or moved, places it over its cells. The new image goes up
// before the old one is deleted (two ids, taking turns), so it never
// flickers.

// Picture is an image to draw over the panel: W×H RGB pixels shown over
// Cols×Rows cells whose top-left cell is at Row, Col of the panel. ID
// changes whenever Px does.
type Picture struct {
	Row, Col   int
	Cols, Rows int
	W, H       int
	Px         []byte
	ID         uint64
}

// How pictures reach the terminal, once it said it can show them: by a
// temp file it reads (no copy through the tty: a local terminal), or in
// the escape itself (anywhere, also over SSH, but slower).
const (
	gfxNone int32 = iota
	gfxDirect
	gfxFile
)

var gfx atomic.Int32

// Graphics says the terminal shows pictures (SetPicture's).
func Graphics() bool { return gfx.Load() != gfxNone }

// GraphicsLocal says pictures go by file (no size limit worth minding).
func GraphicsLocal() bool { return gfx.Load() == gfxFile }

// The ids of the queries, and the two ids pictures take turns with.
const (
	queryFile   = 7301
	queryDirect = 7302
	picA        = 7311
	picB        = 7312
)

// queryGraphics is what asks the terminal whether it shows kitty
// pictures, by a temp file and directly: a 1×1 pixel it answers OK to
// without showing.
func queryGraphics() string {
	var b strings.Builder
	if f, err := os.CreateTemp("", tempPattern); err == nil {
		f.Write([]byte{0, 0, 0})
		f.Close()
		fmt.Fprintf(&b, "\x1b_Gi=%d,s=1,v=1,a=q,t=t,f=24;%s\x1b\\", queryFile, base64.StdEncoding.EncodeToString([]byte(f.Name())))
	}
	fmt.Fprintf(&b, "\x1b_Gi=%d,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\", queryDirect)
	return b.String()
}

// gotAPC takes an APC sequence the terminal sent (without ESC _ and
// ESC \): the answers to queryGraphics.
func gotAPC(s string) {
	if !strings.HasPrefix(s, "G") {
		return
	}
	keys, msg, _ := strings.Cut(s[1:], ";")
	if msg != "OK" {
		return
	}
	for _, kv := range strings.Split(keys, ",") {
		switch kv {
		case fmt.Sprintf("i=%d", queryFile):
			gfx.Store(gfxFile)
		case fmt.Sprintf("i=%d", queryDirect):
			gfx.CompareAndSwap(gfxNone, gfxDirect)
		}
	}
}

// picState is what is on screen. Only with u.mu held.
type picState struct {
	shown int    // the id shown, 0 when none
	key   string // the picture and place it shows
}

// drawPicture puts p (nil: none) on screen over the panel, as drawn last.
// Call with u.mu held.
func (u *ui) drawPicture(p *Picture) {
	if !u.active || !Graphics() {
		return
	}
	h := u.hit
	visible := p != nil && u.browse == nil && h.panelN > 0 && p.Row >= 0 && p.Row+p.Rows <= h.panelN &&
		p.Col >= 0 && h.mainX0+p.Col+p.Cols <= h.mainX1 && len(p.Px) == p.W*p.H*3
	if !visible {
		if u.pic.shown != 0 {
			fmt.Fprintf(screenOut, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", u.pic.shown)
			u.pic = picState{}
		}
		return
	}
	y, x := h.panelY0+p.Row, h.mainX0+p.Col
	key := fmt.Sprintf("%d %d %d %d %d", p.ID, y, x, p.Cols, p.Rows)
	if key == u.pic.key && !u.picDirty {
		return
	}
	id := picA
	if u.pic.shown == picA {
		id = picB
	}
	var b strings.Builder
	b.WriteString("\x1b[?2026h\x1b7") // synchronized; keep the cursor
	fmt.Fprintf(&b, "\x1b[%d;%dH", y+1, x+1)
	place := fmt.Sprintf("a=T,f=24,s=%d,v=%d,i=%d,p=1,c=%d,r=%d,C=1,q=2", p.W, p.H, id, p.Cols, p.Rows)
	if !writePicture(&b, place, p.Px) {
		return
	}
	if u.pic.shown != 0 {
		fmt.Fprintf(&b, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", u.pic.shown)
	}
	b.WriteString("\x1b8\x1b[?2026l")
	u.pic = picState{shown: id, key: key}
	u.picDirty = false
	screenOut.Write([]byte(b.String()))
}

// writePicture writes the escape that sends px with the keys place: the
// path of a temp file the terminal reads (and deletes), or the pixels,
// compressed, in chunks.
func writePicture(b *strings.Builder, place string, px []byte) bool {
	if gfx.Load() == gfxFile {
		f, err := os.CreateTemp("", tempPattern)
		if err != nil {
			return false
		}
		_, err = f.Write(px)
		if cerr := f.Close(); err != nil || cerr != nil {
			os.Remove(f.Name())
			return false
		}
		fmt.Fprintf(b, "\x1b_G%s,t=t;%s\x1b\\", place, base64.StdEncoding.EncodeToString([]byte(f.Name())))
		return true
	}
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write(px)
	zw.Close()
	data := base64.StdEncoding.EncodeToString(z.Bytes())
	for i := 0; i < len(data); i += 4096 {
		more := 0
		if i+4096 < len(data) {
			more = 1
		}
		keys := "m=1"
		if i == 0 {
			keys = place + ",o=z,m=" + fmt.Sprint(more)
		} else if more == 0 {
			keys = "m=0"
		}
		fmt.Fprintf(b, "\x1b_G%s;%s\x1b\\", keys, data[i:min(i+4096, len(data))])
	}
	return true
}

// clearPictures deletes every picture (when the UI stops).
func clearPictures() string { return "\x1b_Ga=d,d=A,q=2\x1b\\" }

// tempPattern names the temp files pictures go by: the terminal reads
// only files whose path says "tty-graphics-protocol", and deletes them.
var tempPattern = fmt.Sprintf("tty-graphics-protocol-dhvani-%d-*.rgb", os.Getpid())

// removeTempPictures removes what the terminal did not read (at the end).
func removeTempPictures() {
	m, _ := filepath.Glob(filepath.Join(os.TempDir(), tempPattern))
	for _, f := range m {
		os.Remove(f)
	}
}
