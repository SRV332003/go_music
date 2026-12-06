package mediakeys

import (
	"os"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

// TestMPRIS exports the player on the session bus and drives it as a
// desktop would. It needs a session bus (run it under dbus-run-session).
func TestMPRIS(t *testing.T) {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		t.Skip("no D-Bus session bus")
	}
	var mu sync.Mutex
	var got []string
	var seekTo time.Duration
	rec := func(s string) func() {
		return func() { mu.Lock(); got = append(got, s); mu.Unlock() }
	}
	Start(Handlers{
		Name: "dhvani-test", Toggle: rec("toggle"), Play: rec("play"), Pause: rec("pause"),
		Next: rec("next"), Prev: rec("prev"),
		Seek: func(d time.Duration) { mu.Lock(); seekTo = d; mu.Unlock() },
	})
	update(State{Title: "Song A", Pos: 30 * time.Second, Len: 3 * time.Minute}, false)

	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	obj := conn.Object("org.mpris.MediaPlayer2.dhvani", mprisPath)

	for _, m := range []string{"PlayPause", "Play", "Pause", "Next", "Previous"} {
		if err := obj.Call(mprisPlayer+"."+m, 0).Err; err != nil {
			t.Fatalf("%s: %v", m, err)
		}
	}
	mu.Lock()
	want := []string{"toggle", "play", "pause", "next", "prev"}
	if len(got) != len(want) {
		t.Fatalf("handlers ran %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("handlers ran %v, want %v", got, want)
		}
	}
	mu.Unlock()

	if err := obj.Call(mprisPlayer+".SetPosition", 0, dbus.ObjectPath("/x"), int64(90_000_000)).Err; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if seekTo != 90*time.Second {
		t.Fatalf("SetPosition seeked to %v, want 1m30s", seekTo)
	}
	mu.Unlock()
	if err := obj.Call(mprisPlayer+".Seek", 0, int64(10_000_000)).Err; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if seekTo < 40*time.Second || seekTo > 42*time.Second { // 30s + 10s + the time since update
		t.Fatalf("Seek(+10s) seeked to %v, want about 40s", seekTo)
	}
	mu.Unlock()

	var status string
	if err := obj.StoreProperty(mprisPlayer+".PlaybackStatus", &status); err != nil || status != "Playing" {
		t.Fatalf("PlaybackStatus = %q (%v), want Playing", status, err)
	}
	var meta map[string]dbus.Variant
	if err := obj.StoreProperty(mprisPlayer+".Metadata", &meta); err != nil {
		t.Fatal(err)
	}
	if meta["xesam:title"].Value() != "Song A" || meta["mpris:length"].Value() != int64(180_000_000) {
		t.Fatalf("Metadata = %v", meta)
	}
	var ident string
	if err := obj.StoreProperty(mprisRoot+".Identity", &ident); err != nil || ident != "dhvani-test" {
		t.Fatalf("Identity = %q (%v)", ident, err)
	}

	update(State{Title: "Song A", Pos: 31 * time.Second, Len: 3 * time.Minute, Paused: true}, false)
	if err := obj.StoreProperty(mprisPlayer+".PlaybackStatus", &status); err != nil || status != "Paused" {
		t.Fatalf("PlaybackStatus = %q (%v), want Paused", status, err)
	}
	var intro string
	if err := obj.Call("org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&intro); err != nil {
		t.Fatal(err)
	}
	t.Logf("introspection has %d bytes", len(intro))
}
