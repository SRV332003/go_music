// Package downloader searches YouTube and downloads audio as mp3 by shelling
// out to yt-dlp (https://github.com/yt-dlp/yt-dlp), which in turn uses ffmpeg
// and ffprobe for the mp3 conversion. The tools are taken from BundledDir if
// present (the Windows MSI installs them there), otherwise from PATH.
package downloader

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"

	"github.com/SRV332003/go_music/filemanager"
)

const ytdlp = "yt-dlp"

// BundledDir is the "deps" folder next to the executable, where packages that
// bundle yt-dlp and FFmpeg install them (and their licenses).
func BundledDir() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "deps")
}

// findTool returns the path of the named tool, preferring the bundled copy.
// It does not rely on PATH alone because the MSI's PATH entry is per-user and
// does not reach terminals that were already open.
func findTool(name string) (string, error) {
	if dir := BundledDir(); dir != "" {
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
// passed only when both are the bundled copies; otherwise yt-dlp finds them on
// PATH itself (and any ffmpeg-location in the user's yt-dlp config applies).
func ffmpegLocation() ([]string, error) {
	ffmpeg, err := findTool("ffmpeg")
	if err != nil {
		return nil, err
	}
	ffprobe, err := findTool("ffprobe")
	if err != nil {
		return nil, err
	}
	if dir := BundledDir(); dir != "" && filepath.Dir(ffmpeg) == dir && filepath.Dir(ffprobe) == dir {
		return []string{"--ffmpeg-location", dir}, nil
	}
	return nil, nil
}

// runInterruptible runs a yt-dlp command so that Ctrl+C cancels just that
// command: the terminal sends SIGINT to yt-dlp too, which stops it, while the
// player catches the signal for the duration instead of exiting.
func runInterruptible(run func() error) error {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt)
	defer signal.Stop(sig)
	return run()
}

// Getfile downloads the audio of the given YouTube URL as an mp3 into the
// configured music directory and returns the path of the mp3 file.
func Getfile(url string) (string, error) {
	ytdlpPath, err := findTool(ytdlp)
	if err != nil {
		return "", err
	}
	ffmpegArgs, err := ffmpegLocation()
	if err != nil {
		return "", err
	}

	log.Println("Fetching", url)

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
		// MusicDir goes in --paths, not the --output template, so a "%" in it
		// is taken literally.
		"--paths", filemanager.MusicDir,
		"--output", "%(title)s.%(ext)s",
		"--print-to-file", "after_move:filepath", pathFile.Name(),
	}
	args = append(args, ffmpegArgs...)
	args = append(args, "--", url)
	cmd := exec.Command(ytdlpPath, args...)
	cmd.Stdout = os.Stdout // show yt-dlp's progress to the user
	cmd.Stderr = os.Stderr
	if err := runInterruptible(cmd.Run); err != nil {
		return "", fmt.Errorf("yt-dlp failed: %w", err)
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

	log.Println("Saved file at", dest)
	return dest, nil
}

// FetchSearch returns up to n YouTube results for searchStr, each as
// [url, title, channel].
func FetchSearch(searchStr string, n int) ([][]string, error) {
	ytdlpPath, err := findTool(ytdlp)
	if err != nil {
		return nil, err
	}

	var stderr bytes.Buffer
	cmd := exec.Command(ytdlpPath,
		"--flat-playlist",
		"--no-warnings",
		"--print", "%(url)s\t%(title)s\t%(channel)s",
		fmt.Sprintf("ytsearch%d:%s", n, searchStr),
	)
	cmd.Stderr = &stderr
	var out []byte
	err = runInterruptible(func() (err error) {
		out, err = cmd.Output()
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("yt-dlp search failed: %w: %s", err, strings.TrimSpace(stderr.String()))
	}

	results := [][]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		parts := strings.SplitN(line, "\t", 3)
		if len(parts) != 3 || parts[0] == "" {
			continue
		}
		results = append(results, []string{parts[0], strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])})
	}
	return results, nil
}
