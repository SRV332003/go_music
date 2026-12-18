package updater

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestParseVersion(t *testing.T) {
	for s, want := range map[string]bool{
		"1.7.0": true, "v1.7.0": true, " v10.0.12 ": true,
		"": false, "dev": false, "v1.7": false, "v1.7.1-dev": false,
		"v1.6.1-0.20261212-abc": false, "1.7.0-rc1": false, "v1.x.0": false,
	} {
		if _, ok := ParseVersion(s); ok != want {
			t.Errorf("ParseVersion(%q) ok = %v, want %v", s, ok, want)
		}
	}
	v := func(s string) Version { x, _ := ParseVersion(s); return x }
	for _, c := range []struct {
		a, b  string
		newer bool
	}{
		{"1.7.1", "1.7.0", true}, {"1.10.0", "1.9.9", true}, {"2.0.0", "1.99.99", true},
		{"1.7.0", "1.7.0", false}, {"1.6.9", "1.7.0", false},
	} {
		if got := v(c.a).Newer(v(c.b)); got != c.newer {
			t.Errorf("%s newer than %s = %v", c.a, c.b, got)
		}
	}
}

func TestArchiveName(t *testing.T) {
	for _, c := range [][3]string{
		{"darwin", "arm64", "go_music_Darwin_arm64.tar.gz"},
		{"linux", "amd64", "go_music_Linux_x86_64.tar.gz"},
		{"linux", "arm64", "go_music_Linux_arm64.tar.gz"},
		{"windows", "amd64", "go_music_Windows_x86_64.zip"},
	} {
		if got := ArchiveName(c[0], c[1]); got != c[2] {
			t.Errorf("ArchiveName(%s, %s) = %s, want %s", c[0], c[1], got, c[2])
		}
	}
}

func TestDetect(t *testing.T) {
	dir := t.TempDir()
	cask := filepath.Join(dir, "Caskroom", "go_music", "1.7.0", "go_music")
	os.MkdirAll(filepath.Dir(cask), 0o777)
	os.WriteFile(cask, nil, 0o755)
	link := filepath.Join(dir, "bin", "go_music")
	os.MkdirAll(filepath.Dir(link), 0o777)
	if err := os.Symlink(cask, link); err != nil {
		t.Skip("no symlinks:", err)
	}
	if m := Detect(link); m != Homebrew {
		t.Errorf("Detect(brew link) = %v, want Homebrew", m)
	}
	if runtime.GOOS == "windows" {
		// The MSI's layout (deps next to the exe) belongs to the MSI.
		msi := filepath.Join(dir, "msi", "go_music.exe")
		os.MkdirAll(filepath.Join(dir, "msi", "deps"), 0o777)
		os.WriteFile(msi, nil, 0o755)
		if m := Detect(msi); m != Unmanaged {
			t.Errorf("Detect(MSI install) = %v, want Unmanaged", m)
		}
	}
	plain := filepath.Join(dir, "local", "dhvani")
	os.MkdirAll(filepath.Dir(plain), 0o777)
	os.WriteFile(plain, nil, 0o755)
	if m := Detect(plain); m != Binary {
		t.Errorf("Detect(writable copy) = %v, want Binary", m)
	}
}

// tarGz makes an archive holding files (name → content).
func tarGz(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// zipArchive makes a .zip holding files (name → content).
func zipArchive(t *testing.T, files map[string]string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	zw.Close()
	return buf.Bytes()
}

// releaseArchive is this system's release archive holding the player
// (with content bin) and a readme.
func releaseArchive(t *testing.T, bin string) []byte {
	if runtime.GOOS == "windows" {
		return zipArchive(t, map[string]string{"Readme.md": "readme", "go_music.exe": bin})
	}
	return tarGz(t, map[string]string{"README.md": "readme", "go_music": bin})
}

// fakeGitHub serves a latest release with this system's archive (none when
// archive is nil), published at published.
func fakeGitHub(t *testing.T, tag string, archive []byte, sum string, published time.Time) {
	name := ArchiveName(runtime.GOOS, runtime.GOARCH)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + Repo + "/releases/latest":
			assets := []Asset{{Name: "checksums.txt", URL: srv.URL + "/dl/checksums.txt"}}
			if archive != nil {
				assets = append(assets, Asset{Name: name, URL: srv.URL + "/dl/" + name})
			}
			json.NewEncoder(w).Encode(Release{Tag: tag, Published: published, Assets: assets})
		case "/dl/" + name:
			w.Write(archive)
		case "/dl/checksums.txt":
			fmt.Fprintf(w, "%s  %s.sbom.json\n%s  %s\n", "00", name, sum, name)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	old := API
	API = srv.URL
	t.Cleanup(func() { API = old })
}

func TestUpdateReplacesBinary(t *testing.T) {
	archive := releaseArchive(t, "NEW BINARY")
	sum := sha256.Sum256(archive)
	fakeGitHub(t, "v1.8.0", archive, hex.EncodeToString(sum[:]), time.Now().Add(-48*time.Hour))
	exe := filepath.Join(t.TempDir(), "dhvani")
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	os.WriteFile(exe, []byte("OLD BINARY"), 0o755)
	cur, _ := ParseVersion("1.7.0")

	res, err := Update(context.Background(), cur, exe, t.Logf)
	if err != nil || !res.Installed || res.Latest.String() != "v1.8.0" {
		t.Fatalf("Update = %+v, %v", res, err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "NEW BINARY" {
		t.Fatalf("binary = %q", b)
	}
	if fi, _ := os.Stat(exe); runtime.GOOS != "windows" && fi.Mode().Perm()&0o100 == 0 { // no exec bit on Windows
		t.Fatalf("the new binary is not executable: %v", fi.Mode())
	}
	entries, _ := os.ReadDir(filepath.Dir(exe))
	if len(entries) != 1 {
		t.Fatalf("left files behind: %v", entries)
	}

	// Already the latest: nothing to do.
	latest, _ := ParseVersion("1.8.0")
	res, err = Update(context.Background(), latest, exe, t.Logf)
	if err != nil || res.Installed || res.Latest != (Version{}) {
		t.Fatalf("Update when current = %+v, %v", res, err)
	}
}

func TestUpdateRefusesBadChecksum(t *testing.T) {
	archive := releaseArchive(t, "EVIL")
	fakeGitHub(t, "v1.8.0", archive, hex.EncodeToString(make([]byte, 32)), time.Now().Add(-48*time.Hour))
	exe := filepath.Join(t.TempDir(), "go_music")
	os.WriteFile(exe, []byte("OLD BINARY"), 0o755)
	cur, _ := ParseVersion("1.7.0")
	res, err := Update(context.Background(), cur, exe, t.Logf)
	if err == nil || res.Installed {
		t.Fatalf("Update with a bad checksum = %+v, %v", res, err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "OLD BINARY" {
		t.Fatalf("binary changed: %q", b)
	}
}

// A new release without this system's archive: retry soon while it is
// young (CI is still attaching it), else just say it is out.
func TestUpdateWaitsForArchive(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "go_music")
	os.WriteFile(exe, []byte("OLD BINARY"), 0o755)
	cur, _ := ParseVersion("1.7.0")

	fakeGitHub(t, "v1.8.0", nil, "", time.Now().Add(-2*time.Minute))
	res, err := Update(context.Background(), cur, exe, t.Logf)
	if err != nil || !res.Retry || res.Installed {
		t.Fatalf("Update of a fresh release = %+v, %v; want Retry", res, err)
	}

	fakeGitHub(t, "v1.8.0", nil, "", time.Now().Add(-48*time.Hour))
	res, err = Update(context.Background(), cur, exe, t.Logf)
	if err != nil || res.Retry || res.Installed || res.Note == "" {
		t.Fatalf("Update of an old release without an archive = %+v, %v; want a note", res, err)
	}
}

func TestCleanup(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "go_music.exe")
	for _, f := range []string{exe, exe + ".old", exe + ".old-123", filepath.Join(dir, "yt-dlp.exe")} {
		os.WriteFile(f, nil, 0o755)
	}
	Cleanup(exe)
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Fatalf("after Cleanup: %v, want go_music.exe and yt-dlp.exe", entries)
	}
}
