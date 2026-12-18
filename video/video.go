// Package video plays a song's music video in the terminal, streamed,
// never downloaded: it finds the song's YouTube page (the link yt-dlp wrote
// into the mp3), has yt-dlp look at it once, then has yt-dlp stream the
// video into ffmpeg, which decodes it into small frames; they are kept in
// step with where the song is and drawn as half-block cells ("▀", two
// pixels a cell).
package video

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/SRV332003/go_music/downloader"
	"github.com/SRV332003/go_music/tags"
	"github.com/SRV332003/go_music/tui"
)

// FPS is how many frames a second are drawn by default: the UI redraws
// its rows every 80ms. Pictures (kitty graphics) are drawn every 40ms, so
// a Player for them sets its FPS to 25.
const FPS = 12.5

// startLead is how far ahead of the song a stream is started.
const startLead = 2 * time.Second

// latency is how far behind the decoder's position the sound comes out
// of the speakers (the speaker's buffer, as player.Samples).
const latency = 100 * time.Millisecond

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// ID is the YouTube video id in link, "" when it has none.
func ID(link string) string {
	u, err := url.Parse(strings.TrimSpace(link))
	if err != nil {
		return ""
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	host = strings.TrimPrefix(host, "m.")
	id := ""
	switch host {
	case "youtube.com", "music.youtube.com":
		id = u.Query().Get("v")
		if id == "" {
			for _, pre := range []string{"/shorts/", "/embed/", "/live/"} {
				if strings.HasPrefix(u.Path, pre) {
					id = strings.Split(strings.TrimPrefix(u.Path, pre), "/")[0]
				}
			}
		}
	case "youtu.be":
		id = strings.Split(strings.TrimPrefix(u.Path, "/"), "/")[0]
	}
	if !idRe.MatchString(id) {
		return ""
	}
	return id
}

var pages struct {
	sync.Mutex
	m map[string]string
}

// Page is the YouTube page of the song at path, "" when it did not come
// from YouTube. The song's tag is read once.
func Page(path string) string {
	pages.Lock()
	link, ok := pages.m[path]
	pages.Unlock()
	if ok {
		return link
	}
	if t, err := tags.Read(path); err == nil && ID(t.URL) != "" {
		link = t.URL
	}
	pages.Lock()
	if pages.m == nil {
		pages.m = map[string]string{}
	}
	pages.m[path] = link
	pages.Unlock()
	return link
}

// Stream is where a video streams from.
type Stream = downloader.Stream

// tmpDir is where yt-dlp's looks are kept while the player runs.
var tmpDir = filepath.Join(os.TempDir(), fmt.Sprintf("dhvani-video-%d", os.Getpid()))

// Cleanup deletes what was kept to stream videos. Call it before exiting.
func Cleanup() { downloader.RemoveStreams(tmpDir) }

// resolveFunc asks where a page's video streams from (tests replace it).
var resolveFunc = func(page string) (Stream, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	return downloader.VideoStream(ctx, page, tmpDir)
}

// failWait is how long a page whose stream could not be found is left
// alone before trying again.
const failWait = 10 * time.Minute

var streams struct {
	sync.Mutex
	m map[string]*streamEntry
}

type streamEntry struct {
	s       Stream
	busy    bool
	failed  time.Time
	waiting []func()
}

// Resolve returns the stream of the YouTube page, ok false while it is
// still being found: it is then looked up in the background (yt-dlp takes
// a few seconds), and ready, if not nil, is called when it is known. Links
// are kept until they are about to expire.
func Resolve(page string, ready func()) (Stream, bool) {
	streams.Lock()
	defer streams.Unlock()
	if streams.m == nil {
		streams.m = map[string]*streamEntry{}
	}
	e := streams.m[page]
	if e == nil {
		e = &streamEntry{}
		streams.m[page] = e
	}
	if e.s.Info != "" && time.Until(e.s.Expires) > 5*time.Minute {
		return e.s, true
	}
	if ready != nil {
		e.waiting = append(e.waiting, ready)
	}
	if e.busy || time.Since(e.failed) < failWait {
		return Stream{}, false
	}
	e.busy = true
	go func() {
		s, err := resolveFunc(page)
		streams.Lock()
		e.busy = false
		if err != nil {
			e.failed = time.Now()
			log.Printf("video: %v", err)
		} else {
			e.s = s
		}
		waiting := e.waiting
		e.waiting = nil
		streams.Unlock()
		if err == nil {
			for _, f := range waiting {
				f()
			}
		}
	}()
	return Stream{}, false
}

// Frame is a decoded picture: W×H pixels, RGB, at T seconds of the video.
type Frame struct {
	T  float64
	Px []byte
}

// Source decodes the video at s from at seconds into w×h frames, fps a
// second, until stop is called; the channel closes at the end.
type Source func(s Stream, at float64, w, h int, fps float64) (frames <-chan Frame, stop func())

// Player gives the frame of a video for where the song is. Its methods
// are for one goroutine (the UI's).
type Player struct {
	Source Source  // nil: ffmpeg
	FPS    float64 // frames a second; 0: FPS

	src       Stream
	w, h      int
	frames    <-chan Frame
	stop      func()
	next, cur *Frame
	ahead     float64   // the newest frame's time
	got       time.Time // when the last frame came
	rows      []string  // cur, drawn
	drawn     *Frame
}

// Rows is the video streaming from s at pos (the song's position) as rows
// of w cells (h rows: 2h pixels high), nil before its first frame comes.
func (p *Player) Rows(s Stream, pos time.Duration, w, h int) []string {
	if p.Frame(s, pos, w, 2*h) == nil {
		return nil
	}
	if p.drawn != p.cur {
		p.rows, p.drawn = Render(p.cur.Px, p.w, p.h), p.cur
	}
	return p.rows
}

// Frame is the frame (w×h pixels) of the video streaming from s to show
// at pos (the song's position), nil before the first one comes. It stays
// the same frame until the next is due.
func (p *Player) Frame(s Stream, pos time.Duration, w, h int) *Frame {
	t := (pos - latency).Seconds()
	switch {
	case s.Info != p.src.Info || w != p.w || h != p.h:
		p.start(s, t, w, h)
	case p.cur != nil && t < p.cur.T-0.5: // went back
		p.start(s, t, w, h)
	case p.cur != nil && p.next == nil && t > p.ahead+3 && time.Since(p.got) > time.Second: // went ahead
		// Only when frames stopped coming: once the stream starts it
		// catches up by itself (it decodes faster than it plays).
		p.start(s, t, w, h)
	}
	for {
		if p.next == nil && p.frames != nil {
			select {
			case f, ok := <-p.frames:
				if !ok {
					p.frames = nil
				} else {
					p.next, p.ahead, p.got = &f, f.T, time.Now()
				}
			default:
			}
		}
		if p.next == nil || p.next.T > t {
			break
		}
		p.cur, p.next = p.next, nil
	}
	return p.cur
}

// Stop ends the decoding.
func (p *Player) Stop() {
	if p.stop != nil {
		p.stop()
	}
	*p = Player{Source: p.Source, FPS: p.FPS}
}

func (p *Player) start(s Stream, at float64, w, h int) {
	p.Stop()
	src := p.Source
	if src == nil {
		src = ffmpeg
	}
	// The stream takes a few seconds to start: begin it a little ahead,
	// where the song will be by then.
	at += startLead.Seconds()
	p.src, p.w, p.h, p.ahead = s, w, h, at
	fps := p.FPS
	if fps <= 0 {
		fps = FPS
	}
	p.frames, p.stop = src(s, max(0, at), w, h, fps)
}

// Render draws w×h RGB pixels as h/2 rows of "▀" cells (the top pixel in
// the foreground, the bottom one in the background). A color is written
// only when it changes along the row.
func Render(px []byte, w, h int) []string {
	out := make([]string, h/2)
	at := func(x, y int) tui.RGB {
		i := 3 * (y*w + x)
		// Dropping the lowest bits makes longer runs of one color (fewer
		// escapes to write) without a visible change.
		return tui.RGB{R: px[i] &^ 3, G: px[i+1] &^ 3, B: px[i+2] &^ 3}
	}
	var b strings.Builder
	for y := range out {
		b.Reset()
		var fg, bg tui.RGB
		for x := 0; x < w; x++ {
			top, bot := at(x, 2*y), at(x, 2*y+1)
			if x == 0 || top != fg {
				b.WriteString(top.Fg())
				fg = top
			}
			if x == 0 || bot != bg {
				b.WriteString(bot.Bg())
				bg = bot
			}
			b.WriteString("▀")
		}
		b.WriteString("\x1b[0m")
		out[y] = b.String()
	}
	return out
}

var noFFmpeg sync.Once

// ffmpeg is the Source that has yt-dlp stream the video into ffmpeg, which
// skips to at (decoding the start: it is small) and scales it to fit w×h,
// keeping its shape (black bars fill the rest), fps frames a second.
func ffmpeg(s Stream, at float64, w, h int, fps float64) (<-chan Frame, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan Frame, 2)
	go func() {
		defer close(ch)
		bin, err := downloader.FindTool("ffmpeg")
		if err != nil {
			noFFmpeg.Do(func() { log.Printf("video: %v; music videos need it", err) })
			return
		}
		vf := fmt.Sprintf("fps=%g,scale=%d:%d:force_original_aspect_ratio=decrease:flags=area,pad=%d:%d:(ow-iw)/2:(oh-ih)/2", fps, w, h, w, h)
		dl, err := downloader.StreamVideo(ctx, s)
		if err != nil {
			log.Printf("video: %v", err)
			return
		}
		cmd := exec.CommandContext(ctx, bin, "-nostdin", "-hide_banner", "-loglevel", "error",
			"-ss", fmt.Sprintf("%.3f", at), "-i", "pipe:0",
			"-an", "-sn", "-vf", vf, "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
		var stderr, dlErr bytes.Buffer
		cmd.Stderr, dl.Stderr = &stderr, &dlErr
		pipe, err := dl.StdoutPipe()
		if err != nil {
			return
		}
		cmd.Stdin = pipe
		out, err := cmd.StdoutPipe()
		if err != nil {
			return
		}
		if err := dl.Start(); err != nil {
			log.Printf("video: yt-dlp: %v", err)
			return
		}
		defer func() {
			cancel()
			dl.Wait()
		}()
		if err := cmd.Start(); err != nil {
			log.Printf("video: ffmpeg: %v", err)
			return
		}
		for k := 0; ; k++ {
			px := make([]byte, w*h*3)
			if _, err := io.ReadFull(out, px); err != nil {
				break
			}
			select {
			case ch <- Frame{T: at + float64(k)/fps, Px: px}:
			case <-ctx.Done():
			}
			if ctx.Err() != nil {
				break
			}
		}
		if err := cmd.Wait(); err != nil && ctx.Err() == nil {
			log.Printf("video: ffmpeg: %v %s %s", err, lastLine(stderr.String()), lastLine(dlErr.String()))
		}
	}()
	return ch, cancel
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return s
}
