// Package downloader searches YouTube and downloads audio as mp3 by shelling
// out to yt-dlp (https://github.com/yt-dlp/yt-dlp), which in turn uses ffmpeg
// for the mp3 conversion. Both must be installed and on PATH.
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

func checkDeps() error {
	// yt-dlp needs both ffmpeg and ffprobe for --extract-audio.
	for _, bin := range []string{ytdlp, "ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			return fmt.Errorf("%s not found on PATH; please install it", bin)
		}
	}
	return nil
}

// Getfile downloads the audio of the given YouTube URL as an mp3 into the
// configured music directory. It returns the file name and full path.
func Getfile(url string) (string, string, error) {
	if err := checkDeps(); err != nil {
		return "", "", err
	}

	log.Println("Fetching", url)

	pathFile, err := os.CreateTemp("", "dhvani-path-*")
	if err != nil {
		return "", "", err
	}
	pathFile.Close()
	defer os.Remove(pathFile.Name())

	cmd := exec.Command(ytdlp,
		"--extract-audio",
		"--audio-format", "mp3",
		"--audio-quality", "0",
		"--no-playlist",
		"--no-warnings",
		"--output", filepath.Join(filemanager.MusicDir, "%(title)s.%(ext)s"),
		"--print-to-file", "after_move:filepath", pathFile.Name(),
		"--", url,
	)
	cmd.Stdout = os.Stdout // show yt-dlp's progress to the user
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("yt-dlp failed: %w", err)
	}

	b, err := os.ReadFile(pathFile.Name())
	if err != nil {
		return "", "", err
	}
	dest := strings.TrimSpace(string(b))
	if dest == "" {
		return "", "", fmt.Errorf("yt-dlp did not report a downloaded file")
	}

	log.Println("Saved file at", dest)
	return filepath.Base(dest), dest, nil
}

// FetchSearch returns up to 10 YouTube results for searchStr, each as
// [url, title, channel].
func FetchSearch(searchStr string) ([][]string, error) {
	if err := checkDeps(); err != nil {
		return nil, err
	}

	var stderr bytes.Buffer
	cmd := exec.Command(ytdlp,
		"--flat-playlist",
		"--no-warnings",
		"--print", "%(id)s\t%(title)s\t%(channel)s",
		"ytsearch10:"+searchStr,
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
		results = append(results, []string{
			"https://www.youtube.com/watch?v=" + parts[0],
			strings.TrimSpace(parts[1]),
			strings.TrimSpace(parts[2]),
		})
	}
	return results, nil
}
