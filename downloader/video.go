package downloader

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// FindTool returns the path of the named tool (yt-dlp, ffmpeg, ffprobe),
// preferring the bundled copy.
func FindTool(name string) (string, error) { return findTool(name) }

// VideoFormat picks a small video-only stream: the card draws it a few
// dozen cells wide, so 240p is plenty.
const VideoFormat = "bv*[height<=240]/wv*"

// Stream is a video that can be streamed: yt-dlp's look at its page
// (formats, links), saved so each start or seek skips the look. The video
// itself is never saved.
type Stream struct {
	Info    string    // the info JSON file
	Expires time.Time // YouTube's stream links last a few hours
}

// streamLife is how long a look is used: YouTube's links last about 6h.
const streamLife = 4 * time.Hour

// VideoStream has yt-dlp look at the YouTube page link and saves what it
// found in dir, for StreamVideo.
func VideoStream(ctx context.Context, link, dir string) (Stream, error) {
	ytdlpPath, err := findTool(ytdlp)
	if err != nil {
		return Stream{}, err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Stream{}, err
	}
	var stdout, stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, ytdlpPath,
		"--format", VideoFormat,
		"--no-playlist", "--playlist-items", "1", "--no-warnings",
		"--dump-single-json", "--", link)
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return Stream{}, ErrCanceled
		}
		return Stream{}, fmt.Errorf("yt-dlp failed: %w: %s", err, lastLine(stderr.String()))
	}
	f, err := os.CreateTemp(dir, "*.json")
	if err != nil {
		return Stream{}, err
	}
	_, err = f.Write(stdout.Bytes())
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(f.Name())
		return Stream{}, err
	}
	log.Printf("yt-dlp: found the video stream of %s", link)
	return Stream{Info: f.Name(), Expires: time.Now().Add(streamLife)}, nil
}

// StreamVideo is a yt-dlp command that writes the video of s to its
// stdout, from the start, the way yt-dlp fetches it (YouTube refuses some
// of its streams to other clients).
func StreamVideo(ctx context.Context, s Stream) (*exec.Cmd, error) {
	ytdlpPath, err := findTool(ytdlp)
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, ytdlpPath,
		"--load-info-json", s.Info,
		"--format", VideoFormat,
		"--no-warnings", "--quiet", "--no-progress",
		"--output", "-"), nil
}

// RemoveStreams deletes what VideoStream saved in dir.
func RemoveStreams(dir string) {
	m, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	for _, f := range m {
		os.Remove(f)
	}
	os.Remove(dir)
}
