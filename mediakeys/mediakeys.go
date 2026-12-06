// Package mediakeys connects the player to the system's media controls:
// the keyboard's play/pause, next and previous keys, headphone buttons and
// the system's media widget. Each backend follows what Chromium does for
// web media (components/system_media_controls):
//
//   - macOS: MPRemoteCommandCenter + MPNowPlayingInfoCenter (cgo).
//   - Linux: MPRIS on the D-Bus session bus, which desktops send the media
//     keys to (and playerctl talks to).
//   - Windows: System Media Transport Controls, on a hidden window.
//
// Anywhere else, or when the system has none of these (no session bus,
// CGO_ENABLED=0 on macOS), every function is a no-op.
package mediakeys

import (
	"sync"
	"time"
)

// Handlers are called when the user presses a media key. They run on an
// OS thread, not the UI goroutine, so they should hand the work over
// (tui.Post) and return at once. A nil handler leaves the command off.
type Handlers struct {
	Name   string // what the system calls the player
	Toggle func()
	Play   func()
	Pause  func()
	Next   func()
	Prev   func()
	Seek   func(time.Duration) // to an absolute position
}

// State is what the system shows as playing.
type State struct {
	Title    string // "" when nothing is playing
	Pos, Len time.Duration
	Paused   bool
}

var (
	mu       sync.Mutex
	handlers Handlers
)

// Start sets the handlers. Call it once, before the UI runs.
func Start(h Handlers) {
	mu.Lock()
	handlers = h
	mu.Unlock()
	enable(h)
}

func current() Handlers {
	mu.Lock()
	defer mu.Unlock()
	return handlers
}

// Command codes shared with the native side.
const (
	cmdToggle = iota + 1
	cmdPlay
	cmdPause
	cmdNext
	cmdPrev
)

// dispatch runs the handler for a command code.
func dispatch(cmd int) {
	h := current()
	var f func()
	switch cmd {
	case cmdToggle:
		f = h.Toggle
	case cmdPlay:
		f = h.Play
	case cmdPause:
		f = h.Pause
	case cmdNext:
		f = h.Next
	case cmdPrev:
		f = h.Prev
	}
	if f != nil {
		f()
	}
}

func dispatchSeek(sec float64) {
	if h := current(); h.Seek != nil {
		h.Seek(time.Duration(sec * float64(time.Second)))
	}
}

// Sync keeps the system's Now Playing info in step with now, which it
// polls every interval. It sends an update only when the song, the pause
// state or the position (beyond normal playback, i.e. a seek) changes; the
// system moves the elapsed time forward on its own. It never returns.
func Sync(now func() State, interval time.Duration) {
	var last State
	var lastAt time.Time
	for range time.Tick(interval) {
		st := now()
		expected := last.Pos
		if !last.Paused {
			expected += time.Since(lastAt)
		}
		drift := st.Pos - expected
		if drift < 0 {
			drift = -drift
		}
		seeked := st.Title != "" && st.Title == last.Title && drift > 1500*time.Millisecond
		if st.Title != last.Title || st.Paused != last.Paused || st.Len != last.Len || seeked {
			update(st, seeked)
		}
		last, lastAt = st, time.Now()
	}
}
