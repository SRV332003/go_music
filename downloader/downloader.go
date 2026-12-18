// Package downloader searches YouTube and downloads audio as mp3 by shelling
// out to yt-dlp (https://github.com/yt-dlp/yt-dlp), which in turn uses ffmpeg
// and ffprobe for the mp3 conversion. The tools are taken from BundledDir if
// present (the Windows MSI installs them there), otherwise from PATH.
//
// yt-dlp runs with no terminal: its stdin is empty and its output is read
// here, so it never writes over the player's screen.
package downloader

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/tui"
)

const ytdlp = "yt-dlp"

// ErrCanceled is returned when the context was canceled (Ctrl+C).
var ErrCanceled = errors.New("canceled")

// BundledDir is the "deps" folder next to the executable, where packages that
// bundle yt-dlp and FFmpeg install them (and their licenses).
func BundledDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "deps")
}

// exeDir is the folder of the player's binary, where install.sh and
// install.ps1 put yt-dlp and ffmpeg.
func exeDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	return filepath.Dir(exe)
}

// ownDirs are the folders searched before PATH: the bundled deps, then the
// player's own folder.
func ownDirs() []string {
	var dirs []string
	for _, d := range []string{BundledDir(), exeDir()} {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

// findTool returns the path of the named tool, preferring the bundled copy,
// then one next to the player. It does not rely on PATH alone because the
// installers' PATH entries are per-user and do not reach terminals that
// were already open.
func findTool(name string) (string, error) {
	for _, dir := range ownDirs() {
		if p, err := exec.LookPath(filepath.Join(dir, name)); err == nil {
			return p, nil
		}
	}
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("%s not found; please install it", name)
}

// ffmpegLocation checks that ffmpeg and ffprobe, which yt-dlp needs for
// --extract-audio, can be found, and returns the yt-dlp arguments that point
// it at them. --ffmpeg-location names a single place for both tools, so it is
// passed only when both are our own copies (bundled, or next to the player);
// otherwise yt-dlp finds them on PATH itself (and any ffmpeg-location in the
// user's yt-dlp config applies).
func ffmpegLocation() ([]string, error) {
	ffmpeg, err := findTool("ffmpeg")
	if err != nil {
		return nil, err
	}
	ffprobe, err := findTool("ffprobe")
	if err != nil {
		return nil, err
	}
	for _, dir := range ownDirs() {
		if filepath.Dir(ffmpeg) == dir && filepath.Dir(ffprobe) == dir {
			return []string{"--ffmpeg-location", dir}, nil
		}
	}
	return nil, nil
}

// progressTag starts the progress lines yt-dlp prints for us.
const progressTag = "dhvani-progress"

var ansiEsc = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// Getfile downloads the audio of the given YouTube URL as an mp3 into the
// configured music directory and returns the path of the mp3 file.
// progress is called with the fraction done (0-1) and the speed while it
// downloads, and with -1 while it converts to mp3. It may be nil.
func Getfile(ctx context.Context, url string, progress func(done float64, speed string)) (string, error) {
	ytdlpPath, err := findTool(ytdlp)
	if err != nil {
		return "", err
	}
	ffmpegArgs, err := ffmpegLocation()
	if err != nil {
		return "", err
	}

	// Partial and intermediate files go to a folder of our own, so a
	// canceled or failed download leaves nothing in the music folder.
	tmp, err := os.MkdirTemp("", "dhvani-download-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	pathFile, err := os.CreateTemp("", "dhvani-path-*")
	if err != nil {
		return "", err
	}
	pathFile.Close()
	defer os.Remove(pathFile.Name())

	args := []string{
		"--extract-audio",
		"--audio-format", "mp3",
		"--audio-quality", "0",
		"--no-playlist",
		"--playlist-items", "1", // a playlist-only URL: just its first song
		"--no-warnings",
		// Only our progress lines on stdout, one per update.
		"--quiet", "--progress", "--newline",
		"--progress-template", "download:" + progressTag + " %(progress._percent_str)s %(progress._speed_str)s",
		"--progress-template", "postprocess:" + progressTag + " convert",
		// MusicDir goes in --paths, not the --output template, so a "%" in it
		// is taken literally.
		"--paths", filemanager.MusicDir,
		"--paths", "temp:" + tmp,
		"--output", "%(title)s.%(ext)s",
		"--print-to-file", "after_move:filepath", pathFile.Name(),
		// The video's thumbnail goes into the mp3 as its cover (as JPEG,
		// which the player can draw), with the title and artist tags.
		"--embed-thumbnail", "--convert-thumbnails", "jpg",
		"--embed-metadata",
	}
	args = append(args, ffmpegArgs...)
	args = append(args, "--", url)
	cmd := exec.CommandContext(ctx, ytdlpPath, args...)
	log.Printf("yt-dlp: download %s", url)
	var stderr bytes.Buffer
	logW, logDone := logLines("yt-dlp")
	defer logDone()
	cmd.Stderr = io.MultiWriter(&stderr, logW)
	out, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("yt-dlp failed: %w", err)
	}
	sc := bufio.NewScanner(out)
	// The progress is one log line, changed in place.
	var progLog *tui.Line
	logProgress := func(text string) {
		text = time.Now().Format("15:04:05") + " yt-dlp: " + text
		if progLog == nil {
			progLog = tui.AddLogLine(text)
		} else {
			progLog.Set(text)
		}
	}
	converting := false
	for sc.Scan() {
		line := ansiEsc.ReplaceAllString(sc.Text(), "")
		f := strings.Fields(line)
		if len(f) < 2 || f[0] != progressTag {
			log.Printf("yt-dlp: %s", line)
			continue
		}
		if f[1] == "convert" {
			if !converting { // once, though each postprocessor reports
				converting = true
				log.Printf("yt-dlp: converting to mp3")
			}
			if progress != nil {
				progress(-1, "")
			}
			continue
		}
		pct, err := strconv.ParseFloat(strings.TrimSuffix(f[1], "%"), 64)
		if err != nil || progress == nil {
			continue
		}
		speed := ""
		if len(f) > 2 && f[2] != "Unknown" {
			speed = f[2]
		}
		logProgress(fmt.Sprintf("downloading %3.0f%% %s", pct, speed))
		progress(pct/100, speed)
	}
	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return "", ErrCanceled
		}
		return "", fmt.Errorf("yt-dlp failed: %w: %s", err, lastLine(stderr.String()))
	}

	b, err := os.ReadFile(pathFile.Name())
	if err != nil {
		return "", err
	}
	// One line per downloaded file; --playlist-items 1 means at most one.
	dest, _, _ := strings.Cut(strings.TrimSpace(string(b)), "\n")
	if dest == "" {
		return "", fmt.Errorf("yt-dlp did not report a downloaded file")
	}
	log.Printf("yt-dlp: saved %s", dest)
	return dest, nil
}

// Result is one YouTube search result.
type Result struct {
	URL, Title, Channel, Duration string
	Seconds                       int   // the length; 0 when unknown
	Views                         int64 // -1 when unknown
}

// FetchSearch returns up to n YouTube results for searchStr.
func FetchSearch(ctx context.Context, searchStr string, n int) ([]Result, error) {
	ytdlpPath, err := findTool(ytdlp)
	if err != nil {
		return nil, err
	}

	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, ytdlpPath,
		"--flat-playlist",
		"--no-warnings",
		"--print", "%(url)s\t%(title)s\t%(channel)s\t%(duration_string)s\t%(duration)s\t%(view_count)s",
		fmt.Sprintf("ytsearch%d:%s", n, searchStr),
	)
	logW, logDone := logLines("yt-dlp")
	defer logDone()
	cmd.Stderr = io.MultiWriter(&stderr, logW)
	log.Printf("yt-dlp: search %q", searchStr)
	out, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return nil, ErrCanceled
		}
		return nil, fmt.Errorf("yt-dlp search failed: %w: %s", err, lastLine(stderr.String()))
	}

	var results []Result
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.SplitN(line, "\t", 6)
		if len(parts) < 3 || parts[0] == "" {
			continue
		}
		r := Result{URL: parts[0], Title: strings.TrimSpace(parts[1]), Channel: strings.TrimSpace(parts[2]), Views: -1}
		if len(parts) >= 5 {
			if f, err := strconv.ParseFloat(strings.TrimSpace(parts[4]), 64); err == nil {
				r.Seconds = int(f)
			}
		}
		if len(parts) >= 6 {
			if v, err := strconv.ParseInt(strings.TrimSpace(parts[5]), 10, 64); err == nil {
				r.Views = v
			}
		}
		if len(parts) >= 4 && parts[3] != "NA" {
			r.Duration = strings.TrimSpace(parts[3])
			if secs, err := strconv.Atoi(r.Duration); err == nil { // under a minute: "6"
				r.Duration = fmt.Sprintf("0:%02d", secs)
			}
		}
		if r.Channel == "NA" {
			r.Channel = ""
		}
		results = append(results, r)
	}
	log.Printf("yt-dlp: %d results for %q", len(results), searchStr)
	return results, nil
}

// logLines writes what is written to it to the log, a line at a time,
// until done is called.
func logLines(prefix string) (w io.Writer, done func()) {
	pr, pw := io.Pipe()
	go func() {
		sc := bufio.NewScanner(pr)
		for sc.Scan() {
			if line := strings.TrimSpace(ansiEsc.ReplaceAllString(sc.Text(), "")); line != "" {
				log.Printf("%s: %s", prefix, line)
			}
		}
	}()
	return pw, func() { pw.Close() }
}

func lastLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		s = s[i+1:]
	}
	return s
}
