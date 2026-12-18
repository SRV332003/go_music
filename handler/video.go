package handler

import (
	"time"

	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/tui"
	"github.com/SRV332003/go_music/video"
)

// The music video on the card (/video): streamed from YouTube for songs
// downloaded from there, never saved.
var videoOn = true

// Sizes of the video: no wider than videoMaxCols (each cell is drawn
// every frame, and a wide picture is a lot to write to the terminal), and
// not shown in fewer than videoMinRows rows.
const (
	videoMaxCols = 96
	videoMinRows = 6
)

// The video is drawn as a real picture in terminals that show them (the
// kitty graphics protocol: tui.Graphics), else in half-block cells. The
// players and slot belong to the UI goroutine (panel and picture run
// there).
var (
	vplayer = &video.Player{}        // half blocks, 12.5 frames a second
	pplayer = &video.Player{FPS: 25} // pictures, every picture tick
	slot    *videoSlot               // where panel left room for the picture
	shown   struct {
		f  *video.Frame
		id uint64
	}
)

// videoSlot is the room panel left for the picture: rows Row… of the
// panel, columns Col…, and the stream to draw there.
type videoSlot struct {
	Row, Col, Cols, Rows int
	stream               video.Stream
}

// Picture sizes: decoded no larger than this (the terminal scales it to
// the cells), smaller when pictures go through the tty (over SSH).
const (
	pictureMaxW       = 480
	pictureMaxWRemote = 240
)

// videoLines draws the video of the song playing in at most rows rows of
// w columns, centered; nil when it has none, is off or there is no room.
// With pictures, the rows are blank and slot says where the picture goes
// (at row of the panel, which the caller says). While its stream is being
// found, it keeps the room blank, so the rows under it do not jump when it
// comes.
func videoLines(st player.State, w, rows, row int) []string {
	pics := tui.Graphics()
	if !videoOn || (!pics && tui.Colors() == tui.ColorsNone) {
		stopVideo()
		return nil
	}
	page := video.Page(st.Song.Path)
	if page == "" {
		stopVideo()
		return nil
	}
	prefetchNext(st)
	cols := w
	if !pics {
		cols = min(w, videoMaxCols) // every cell is written on every frame
	}
	h := cols * 9 / 32 // 16:9: a cell is about twice as high as wide
	if h > rows {
		h = rows
		cols = h * 32 / 9
	}
	if h < videoMinRows {
		stopVideo()
		return nil
	}
	out := make([]string, h)
	s, ok := video.Resolve(page, nil)
	if !ok {
		stopVideo()
		return out
	}
	col := (w - cols) / 2
	if pics {
		vplayer.Stop()
		slot = &videoSlot{Row: row, Col: col, Cols: cols, Rows: h, stream: s}
		return out
	}
	pplayer.Stop()
	pad := tui.Pad("", col)
	for i, r := range vplayer.Rows(s, st.Pos, cols, h) {
		out[i] = pad + r
	}
	return out
}

func stopVideo() {
	vplayer.Stop()
	pplayer.Stop()
	slot = nil
}

// picture is the frame to draw over the room panel left (tui.Config.Picture).
func picture() *tui.Picture {
	sl := slot
	if sl == nil {
		pplayer.Stop()
		return nil
	}
	maxW := pictureMaxW
	if !tui.GraphicsLocal() {
		maxW = pictureMaxWRemote
	}
	pw := min(maxW, sl.Cols*8)
	ph := (pw*sl.Rows*2/sl.Cols + 1) &^ 1 // the cells' shape, two pixels a row
	f := pplayer.Frame(sl.stream, player.Now().Pos, pw, ph)
	if f == nil {
		return nil
	}
	if f != shown.f {
		shown.f, shown.id = f, shown.id+1
	}
	return &tui.Picture{Row: sl.Row, Col: sl.Col, Cols: sl.Cols, Rows: sl.Rows, W: pw, H: ph, Px: f.Px, ID: shown.id}
}

// prefetchNext finds the stream of the song that plays next in its last
// half minute, so its video shows as soon as it starts.
func prefetchNext(st player.State) {
	if st.Len-st.Pos > 30*time.Second {
		return
	}
	if up := recom.UpNext(st.Song, 1); len(up) > 0 {
		if page := video.Page(up[0].Song.Path); page != "" {
			video.Resolve(page, nil)
		}
	}
}
