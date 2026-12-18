package downloader

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// UpdateYtDlp runs `yt-dlp -U` on the yt-dlp the player uses, because
// YouTube changes often break older versions. It does so only for a copy
// in a folder the user can write to (the standalone binary install.sh and
// install.ps1 put next to the player, or one the user downloaded): the
// MSI's pinned copy and system packages are left alone, and yt-dlp itself
// declines to update pip or Homebrew installs. Output goes to logf.
func UpdateYtDlp(ctx context.Context, logf func(string, ...any)) error {
	path, err := findTool(ytdlp)
	if err != nil {
		return err
	}
	real := path
	if r, err := filepath.EvalSymlinks(path); err == nil {
		real = r
	}
	if !writableDir(filepath.Dir(real)) {
		logf("yt-dlp: %s is not in a folder this user can write to; not updating it", path)
		return nil
	}
	if strings.Contains(filepath.ToSlash(real), "/Cellar/") {
		return nil // Homebrew's: brew upgrade updates it
	}
	cmd := exec.CommandContext(ctx, path, "-U")
	cmd.Stdin = nil // never the terminal
	out, err := cmd.CombinedOutput()
	for _, l := range strings.Split(string(out), "\n") {
		if l = strings.TrimSpace(ansiEsc.ReplaceAllString(l, "")); l != "" {
			logf("yt-dlp: %s", l)
		}
	}
	if err != nil {
		return fmt.Errorf("yt-dlp -U: %w", err)
	}
	return nil
}

// writableDir reports whether files can be created in dir.
func writableDir(dir string) bool {
	f, err := os.CreateTemp(dir, ".go_music-check-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}
