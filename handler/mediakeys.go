package handler

import (
	"log"
	"time"

	"github.com/SRV332003/go_music/cmdname"
	"github.com/SRV332003/go_music/mediakeys"
	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/tui"
)

// startMediaKeys connects the keyboard's media keys, headphone buttons and
// the system's Now Playing widget to the player. Their callbacks come on an
// OS thread, so each one is posted to the UI goroutine, which owns the
// player like a typed key does.
func startMediaKeys() {
	post := func(name string, f func()) func() {
		return func() {
			tui.Post(func() {
				log.Printf("media key: %s", name)
				f()
			})
		}
	}
	mediakeys.Start(mediakeys.Handlers{
		Name:   cmdname.Name(),
		Toggle: post("play/pause", player.PausePlay),
		Play: post("play", func() {
			if player.Now().Paused {
				player.PausePlay()
			}
		}),
		Pause: post("pause", func() {
			if st := player.Now(); st.Title != "" && !st.Paused {
				player.PausePlay()
			}
		}),
		Next: post("next", player.Next),
		// There is no song history to go back to yet, so previous starts
		// the song again.
		Prev: post("previous", func() { player.SeekTo(0) }),
		Seek: func(d time.Duration) {
			tui.Post(func() { player.SeekTo(d) })
		},
	})
	go mediakeys.Sync(func() mediakeys.State {
		st := player.Now()
		return mediakeys.State{Title: st.Title, Pos: st.Pos, Len: st.Len, Paused: st.Paused}
	}, 500*time.Millisecond)
}
