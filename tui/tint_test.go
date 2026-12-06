package tui

import (
	"strings"
	"testing"

	"github.com/fatih/color"
)

func TestTintRewritesAccent(t *testing.T) {
	old := color.NoColor
	color.NoColor = false
	t.Setenv("COLORTERM", "truecolor")
	defer func() { color.NoColor = old; SetTint(nil) }()

	line := AccentB.Sprint("dhvani") + " " + Accent.Sprint("◇") + " " + Muted.Sprint("x")
	SetTint(nil)
	if tinter() != nil {
		t.Fatal("no tint should leave the accent alone")
	}
	pink := RGB{230, 120, 220}
	SetTint(&pink)
	got := tinter().Replace(line)
	if strings.Contains(got, seqOf(Accent)) || strings.Contains(got, seqOf(AccentB)) {
		t.Fatalf("accent escapes left: %q", got)
	}
	if !strings.Contains(got, "\x1b[1m"+pink.Fg()+"dhvani") || !strings.Contains(got, pink.Fg()+"◇") {
		t.Fatalf("tint not applied: %q", got)
	}
	if !strings.Contains(got, Muted.Sprint("x")) {
		t.Fatalf("other colors changed: %q", got)
	}
}
