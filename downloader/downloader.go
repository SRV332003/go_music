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

// Getfile downloads the audio of the given YouTube URL as an mp3 into the
// configured music directory and returns the path of the mp3 file.
func Getfile(url string) (string, error) {
	ytdlpPath, err := findTool(ytdlp)
	if err != nil {
		return "", err
	}
	// yt-dlp needs both ffmpeg and ffprobe for --extract-audio.
	ffmpegPath, err := findTool("ffmpeg")
	if err != nil {
		return "", err
	}
	if _, err := findTool("ffprobe"); err != nil {
		return "", err
	}

	log.Println("Fetching", url)

	pathFile, err := os.CreateTemp("", "dhvani-path-*")
	if err != nil {
		return "", err
	}
	pathFile.Close()
	defer os.Remove(pathFile.Name())

	cmd := exec.Command(ytdlpPath,
		"--extract-audio",
		"--audio-format", "mp3",
		"--audio-quality", "0",
		"--no-playlist",
		"--playlist-items", "1", // a playlist-only URL: just its first song
		"--no-warnings",
		"--ffmpeg-location", filepath.Dir(ffmpegPath),
		// MusicDir goes in --paths, not the --output template, so a "%" in it
		// is taken literally.
		"--paths", filemanager.MusicDir,
		"--output", "%(title)s.%(ext)s",
		"--print-to-file", "after_move:filepath", pathFile.Name(),
		"--", url,
	)
	cmd.Stdout = os.Stdout // show yt-dlp's progress to the user
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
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
	out, err := cmd.Output()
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
