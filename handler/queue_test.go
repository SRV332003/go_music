package handler

import (
	"strings"
	"testing"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/tui"
)

// The card lists the queue, and a right click on a queued song takes that
// song out (the one clicked, even when the queue moved since the draw).
func TestCardQueueRightClickRemoves(t *testing.T) {
	defer recom.ClearQueue()
	songs := []filemanager.Song{{Name: "One.mp3", Path: "/x/One.mp3"}, {Name: "Two.mp3", Path: "/x/Two.mp3"}, {Name: "Three.mp3", Path: "/x/Three.mp3"}, {Name: "Four.mp3", Path: "/x/Four.mp3"}}
	for _, s := range songs {
		recom.Enqueue(s)
	}
	lines := queueLines(80, 10, 9)
	if len(lines) != 2+queueMax {
		t.Fatalf("got %d lines, want %d: %q", len(lines), 2+queueMax, lines)
	}
	if !strings.Contains(lines[1], "4 queued") || !strings.Contains(lines[1], "+1 more") {
		t.Fatalf("header = %q", lines[1])
	}
	if bar.queueRow != 10 || !strings.Contains(lines[2], "One") || !strings.Contains(lines[2], "next") {
		t.Fatalf("queueRow = %d, first = %q", bar.queueRow, lines[2])
	}
	// The queue moves on before the click lands: "Two" is now first.
	recom.Unqueue(1)
	onClick(tui.Click{Area: tui.AreaPanel, Row: bar.queueRow + 1, Right: true}) // "Two" as drawn
	q, _ := recom.Queue()
	if len(q) != 2 || q[0].Path != "/x/Three.mp3" || q[1].Path != "/x/Four.mp3" {
		t.Fatalf("queue after the right click = %v", q)
	}
	if got := queueLines(80, 0, 9); got != nil {
		t.Fatalf("no room should give no lines, got %q", got)
	}
}
