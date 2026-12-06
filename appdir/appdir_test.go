package appdir

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMigrate(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	old := filepath.Join(home, ".config", "dhvani")
	os.MkdirAll(old, 0o777)
	os.WriteFile(filepath.Join(old, "history.jsonl"), []byte("{}\n"), 0o666)

	Migrate()
	if b, err := os.ReadFile(Path("history.jsonl")); err != nil || string(b) != "{}\n" {
		t.Fatalf("history not moved: %q %v", b, err)
	}
	if _, err := os.Stat(old); err == nil {
		t.Fatal("old folder still there")
	}

	// With both folders present, nothing moves.
	os.MkdirAll(old, 0o777)
	Migrate()
	if _, err := os.Stat(old); err != nil {
		t.Fatal("old folder moved over an existing ~/.go_music")
	}
}
