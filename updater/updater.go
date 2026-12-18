// Package updater keeps a release build of the player up to date. It asks
// GitHub for the latest release at most once a day (in the background, while
// the player runs), and when there is a newer one installs it the way the
// player was installed:
//
//   - a Homebrew install (the binary is under Homebrew's Caskroom or Cellar):
//     `brew update`, then `brew upgrade go_music`;
//   - a release binary copied somewhere writable (install.sh, install.ps1):
//     the release archive for this system is downloaded, checked against
//     the release's checksums.txt, and renamed over the binary. On Windows,
//     where a running .exe cannot be replaced but can be renamed, the old
//     one is first renamed to go_music.exe.old (removed by Cleanup at the
//     next start).
//
// Anything else (no archive for this system, a folder it cannot write, the
// Windows MSI, recognized by its deps folder) only gets a note that a new
// version is out. A release younger than FreshFor without this system's
// archive is still being published (CI attaches the Linux and Windows
// builds a few minutes after GoReleaser): the caller tries again later. The update takes
// effect on the next start: the song playing is never interrupted.
//
// Builds without a release version (go run, go install, local builds) never
// update themselves.
package updater

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// Repo is the GitHub repository releases come from.
const Repo = "SRV332003/go_music"

// Every is how often to look for a new release.
const Every = 24 * time.Hour

// FreshFor is how long after its publication a release without this
// system's archive is taken to be still uploading it (Result.Retry).
const FreshFor = 6 * time.Hour

// API is the GitHub API's address (a test points it at a fake server).
var API = "https://api.github.com"

var client = &http.Client{Timeout: 2 * time.Minute}

// Version is a release version: major, minor, patch.
type Version [3]int

// ParseVersion reads "1.7.0" or "v1.7.0". A pre-release or build suffix
// ("1.7.0-rc1", "1.7.1-0.2026…") is not a release: ok is false.
func ParseVersion(s string) (v Version, ok bool) {
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(s), "v"), ".")
	if len(parts) != 3 {
		return v, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// Newer reports whether v comes after w.
func (v Version) Newer(w Version) bool {
	for i := range v {
		if v[i] != w[i] {
			return v[i] > w[i]
		}
	}
	return false
}

func (v Version) String() string { return fmt.Sprintf("v%d.%d.%d", v[0], v[1], v[2]) }

// Release is what GitHub says about a release.
type Release struct {
	Tag       string    `json:"tag_name"`
	Published time.Time `json:"published_at"`
	Assets    []Asset   `json:"assets"`
}

// Asset is a file attached to a release.
type Asset struct {
	Name string `json:"name"`
	URL  string `json:"browser_download_url"`
}

func (r Release) asset(name string) (Asset, bool) {
	for _, a := range r.Assets {
		if a.Name == name {
			return a, true
		}
	}
	return Asset{}, false
}

// Latest asks GitHub for the latest release.
func Latest(ctx context.Context) (Release, error) {
	var r Release
	req, err := http.NewRequestWithContext(ctx, "GET", API+"/repos/"+Repo+"/releases/latest", nil)
	if err != nil {
		return r, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "go_music-updater")
	resp, err := client.Do(req)
	if err != nil {
		return r, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return r, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&r)
	return r, err
}

// ArchiveName is the release archive for a system, as GoReleaser and the
// CI workflow (.github/workflows/build.yml) name it:
// go_music_Darwin_arm64.tar.gz, go_music_Windows_x86_64.zip.
func ArchiveName(goos, goarch string) string {
	arch := goarch
	switch goarch {
	case "amd64":
		arch = "x86_64"
	case "386":
		arch = "i386"
	}
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("go_music_%s%s_%s%s", strings.ToUpper(goos[:1]), goos[1:], arch, ext)
}

// Method is how this copy of the player was installed, so how it updates.
type Method int

const (
	Unmanaged Method = iota // cannot update itself: only say a new version is out
	Homebrew                // brew upgrade go_music
	Binary                  // replace the binary with the release's
)

// Detect says how the binary at exe (symlinks resolved) can be updated.
func Detect(exe string) Method {
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	slash := filepath.ToSlash(exe)
	if strings.Contains(slash, "/Caskroom/go_music/") || strings.Contains(slash, "/Cellar/go_music/") {
		return Homebrew
	}
	if runtime.GOOS == "windows" {
		if fi, err := os.Stat(filepath.Join(filepath.Dir(exe), "deps")); err == nil && fi.IsDir() {
			return Unmanaged // the MSI's layout: the MSI owns it
		}
	}
	if !writable(filepath.Dir(exe)) {
		return Unmanaged
	}
	return Binary
}

// writable reports whether files can be created in dir.
func writable(dir string) bool {
	f, err := os.CreateTemp(dir, ".go_music-update-*")
	if err != nil {
		return false
	}
	f.Close()
	os.Remove(f.Name())
	return true
}

// Result says what Update did.
type Result struct {
	Latest    Version
	Installed bool   // the new version is installed: it runs from the next start
	Retry     bool   // the release is still being published: look again soon
	Note      string // for the user: what happened or what to do
}

// Update installs the latest release when it is newer than current, the way
// the binary at exe was installed. logf gets the details. A Result with a
// zero Latest means there is nothing newer.
func Update(ctx context.Context, current Version, exe string, logf func(string, ...any)) (Result, error) {
	rel, err := Latest(ctx)
	if err != nil {
		return Result{}, fmt.Errorf("looking for a new version: %w", err)
	}
	latest, ok := ParseVersion(rel.Tag)
	if !ok || !latest.Newer(current) {
		logf("updater: %s is the latest version", current)
		return Result{}, nil
	}
	res := Result{Latest: latest}
	logf("updater: %s is out (this is %s)", latest, current)
	switch Detect(exe) {
	case Homebrew:
		if err := brewUpgrade(ctx, logf); err != nil {
			res.Note = fmt.Sprintf("%s is out, but brew upgrade failed (see the logs). Run: brew upgrade go_music", latest)
			return res, err
		}
	case Binary:
		archive := ArchiveName(runtime.GOOS, runtime.GOARCH)
		if _, ok := rel.asset(archive); !ok {
			if time.Since(rel.Published) < FreshFor {
				logf("updater: %s has no %s yet; it is probably still being uploaded", latest, archive)
				res.Retry = true
				res.Note = fmt.Sprintf("%s is out, but its build for this system is still being published. Try again in a few minutes.", latest)
				return res, nil
			}
			res.Note = fmt.Sprintf("%s is out: %s", latest, manualHint())
			return res, nil
		}
		if err := replaceBinary(ctx, rel, archive, exe, logf); err != nil {
			res.Note = fmt.Sprintf("%s is out, but it could not be installed (see the logs): %s", latest, manualHint())
			return res, err
		}
	default:
		res.Note = fmt.Sprintf("%s is out: %s", latest, manualHint())
		return res, nil
	}
	res.Installed = true
	res.Note = fmt.Sprintf("Updated to %s. Restart the player to use it.", latest)
	return res, nil
}

func manualHint() string {
	if runtime.GOOS == "darwin" {
		return "brew upgrade go_music, or get it from https://github.com/" + Repo + "/releases"
	}
	return "get it from https://github.com/" + Repo + "/releases"
}

// brewPath finds the brew command.
func brewPath() (string, error) {
	if p, err := exec.LookPath("brew"); err == nil {
		return p, nil
	}
	for _, p := range []string{"/opt/homebrew/bin/brew", "/usr/local/bin/brew", "/home/linuxbrew/.linuxbrew/bin/brew"} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", errors.New("brew not found")
}

// brewUpgrade runs brew update (so the tap knows the new version) and brew
// upgrade go_music, without the terminal: stdin is empty, output is logged.
func brewUpgrade(ctx context.Context, logf func(string, ...any)) error {
	brew, err := brewPath()
	if err != nil {
		return err
	}
	for _, args := range [][]string{{"update", "--quiet"}, {"upgrade", "go_music"}} {
		cmd := exec.CommandContext(ctx, brew, args...)
		cmd.Stdin = nil
		cmd.Env = append(os.Environ(), "NONINTERACTIVE=1", "HOMEBREW_NO_ENV_HINTS=1", "HOMEBREW_NO_AUTO_UPDATE=1")
		out, err := cmd.CombinedOutput()
		sc := bufio.NewScanner(strings.NewReader(string(out)))
		for sc.Scan() {
			if l := strings.TrimSpace(sc.Text()); l != "" {
				logf("brew: %s", l)
			}
		}
		if err != nil {
			return fmt.Errorf("brew %s: %w", strings.Join(args, " "), err)
		}
	}
	return nil
}

// replaceBinary downloads the release archive, checks it against
// checksums.txt, and renames its go_music over exe. The running player keeps
// the old file open; the new one runs from the next start.
func replaceBinary(ctx context.Context, rel Release, archive, exe string, logf func(string, ...any)) error {
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	sums, ok := rel.asset("checksums.txt")
	if !ok {
		return errors.New("the release has no checksums.txt")
	}
	a, _ := rel.asset(archive)
	sumText, err := download(ctx, sums.URL, 1<<20)
	if err != nil {
		return err
	}
	want, ok := checksumFor(string(sumText), archive)
	if !ok {
		return fmt.Errorf("checksums.txt has no line for %s", archive)
	}
	data, err := download(ctx, a.URL, 200<<20)
	if err != nil {
		return err
	}
	got := sha256.Sum256(data)
	if hex.EncodeToString(got[:]) != want {
		return fmt.Errorf("%s does not match its checksum", archive)
	}
	bin, err := extract(data, archive, binName())
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(exe), ".go_music-new-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // a no-op once renamed
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o755); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		// A running .exe cannot be replaced or deleted, but it can be
		// renamed: move it aside, then put the new one in its place.
		old := oldName(exe)
		if err := os.Rename(exe, old); err != nil {
			return err
		}
		if err := os.Rename(tmp.Name(), exe); err != nil {
			os.Rename(old, exe)
			return err
		}
		os.Remove(old) // works only when it is not running; else Cleanup does it
	} else if err := os.Rename(tmp.Name(), exe); err != nil {
		// A rename, not a write in place: macOS kills a process whose signed
		// binary changes under it, and the running player keeps the old file.
		return err
	}
	logf("updater: installed %s at %s", rel.Tag, exe)
	return nil
}

func download(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "go_music-updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("downloading %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = fmt.Errorf("%s is too big", url)
	}
	return b, err
}

// checksumFor finds name's sha256 in a checksums.txt ("<hex>  <name>" lines).
func checksumFor(sums, name string) (string, bool) {
	for _, line := range strings.Split(sums, "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[1] == name {
			return strings.ToLower(f[0]), true
		}
	}
	return "", false
}

// binName is the player's file name in the release archive.
func binName() string {
	if runtime.GOOS == "windows" {
		return "go_music.exe"
	}
	return "go_music"
}

// oldName is where the running Windows binary is moved during an update:
// exe.old, or exe.old-<time> when an older exe.old is still running and so
// cannot be removed.
func oldName(exe string) string {
	old := exe + ".old"
	if err := os.Remove(old); err == nil || os.IsNotExist(err) {
		return old
	}
	return fmt.Sprintf("%s.old-%d", exe, time.Now().UnixNano())
}

// Cleanup removes the binaries an earlier update on Windows moved aside
// (exe.old*), now that they are no longer running. It is harmless elsewhere.
func Cleanup(exe string) {
	if real, err := filepath.EvalSymlinks(exe); err == nil {
		exe = real
	}
	olds, _ := filepath.Glob(exe + ".old*")
	for _, f := range olds {
		os.Remove(f)
	}
}

// extract returns the file called name (at any depth) in the archive, a
// .zip or a .tar.gz (by archiveName).
func extract(archive []byte, archiveName, name string) ([]byte, error) {
	if strings.HasSuffix(archiveName, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, err
		}
		for _, f := range zr.File {
			if !f.FileInfo().IsDir() && filepath.Base(f.Name) == name {
				rc, err := f.Open()
				if err != nil {
					return nil, err
				}
				defer rc.Close()
				return io.ReadAll(io.LimitReader(rc, 200<<20))
			}
		}
		return nil, fmt.Errorf("the archive has no %s", name)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("the archive has no %s", name)
		}
		if err != nil {
			return nil, err
		}
		if h.Typeflag == tar.TypeReg && filepath.Base(h.Name) == name {
			return io.ReadAll(io.LimitReader(tr, 200<<20))
		}
	}
}
