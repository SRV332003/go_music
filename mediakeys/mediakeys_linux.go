package mediakeys

// MPRIS (https://specifications.freedesktop.org/mpris-spec/latest/) on the
// session bus, modeled on Chromium's system_media_controls_linux: GNOME,
// KDE and other desktops send the media keys to MPRIS players, and their
// media widgets and playerctl show and control them. Position is never
// announced with PropertiesChanged; a seek sends the Seeked signal.

import (
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	mprisPath   = dbus.ObjectPath("/org/mpris/MediaPlayer2")
	mprisRoot   = "org.mpris.MediaPlayer2"
	mprisPlayer = "org.mpris.MediaPlayer2.Player"
	noTrack     = dbus.ObjectPath("/org/mpris/MediaPlayer2/TrackList/NoTrack")
)

// RunMain runs f. Only macOS needs the main thread.
func RunMain(f func()) { f() }

var lnx struct {
	sync.Mutex
	conn  *dbus.Conn
	props *prop.Properties
	st    State     // the last update
	at    time.Time // when it came
	track int       // counts songs, for mpris:trackid
}

// position is where playback is now, from the last update.
func position() time.Duration {
	lnx.Lock()
	defer lnx.Unlock()
	return positionLocked()
}

func positionLocked() time.Duration {
	p := lnx.st.Pos
	if lnx.st.Title != "" && !lnx.st.Paused {
		p += time.Since(lnx.at)
	}
	return min(p, lnx.st.Len)
}

func us(d time.Duration) int64 { return d.Microseconds() }

// root is org.mpris.MediaPlayer2; the player can neither be raised nor
// quit from outside (it lives in a terminal).
type root struct{}

func (root) Raise() *dbus.Error { return nil }
func (root) Quit() *dbus.Error  { return nil }

// player is org.mpris.MediaPlayer2.Player.
type player struct{}

func (player) Next() *dbus.Error      { dispatch(cmdNext); return nil }
func (player) Previous() *dbus.Error  { dispatch(cmdPrev); return nil }
func (player) Pause() *dbus.Error     { dispatch(cmdPause); return nil }
func (player) PlayPause() *dbus.Error { dispatch(cmdToggle); return nil }
func (player) Stop() *dbus.Error      { dispatch(cmdPause); return nil }
func (player) Play() *dbus.Error      { dispatch(cmdPlay); return nil }

// SeekBy is MPRIS's Seek (renamed on export, see busNames): it moves by
// offset microseconds.
func (player) SeekBy(offset int64) *dbus.Error {
	to := position() + time.Duration(offset)*time.Microsecond
	dispatchSeek(max(0, to).Seconds())
	return nil
}

// SetPosition moves to pos microseconds. Like Chromium, it does not check
// the track id.
func (player) SetPosition(_ dbus.ObjectPath, pos int64) *dbus.Error {
	if pos >= 0 {
		dispatchSeek((time.Duration(pos) * time.Microsecond).Seconds())
	}
	return nil
}

func (player) OpenUri(string) *dbus.Error { return nil }

// busNames maps Go method names to their D-Bus names where they differ (a
// Go method called Seek would have to look like io.Seeker's).
var busNames = map[string]string{"SeekBy": "Seek"}

// playerMethods is the player's methods as introspection shows them.
func playerMethods() []introspect.Method {
	m := introspect.Methods(player{})
	for i := range m {
		if n, ok := busNames[m[i].Name]; ok {
			m[i].Name = n
		}
	}
	return m
}

func enable(h Handlers) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		log.Printf("media keys: no D-Bus session bus (%v); media keys are off", err)
		return
	}
	name := h.Name
	if name == "" {
		name = "dhvani"
	}
	ro := func(v any) *prop.Prop { return &prop.Prop{Value: v, Emit: prop.EmitConst} }
	rw := func(v any) *prop.Prop { return &prop.Prop{Value: v, Emit: prop.EmitTrue} }
	props, err := prop.Export(conn, mprisPath, prop.Map{
		mprisRoot: {
			"CanQuit":             ro(false),
			"CanRaise":            ro(false),
			"HasTrackList":        ro(false),
			"Identity":            ro(name),
			"SupportedUriSchemes": ro([]string{}),
			"SupportedMimeTypes":  ro([]string{}),
		},
		mprisPlayer: {
			"PlaybackStatus": rw("Stopped"),
			"Rate":           ro(1.0),
			"Metadata":       rw(map[string]dbus.Variant{"mpris:trackid": dbus.MakeVariant(noTrack)}),
			"Volume":         ro(1.0),
			"Position":       {Value: int64(0), Emit: prop.EmitFalse},
			"MinimumRate":    ro(1.0),
			"MaximumRate":    ro(1.0),
			"CanGoNext":      ro(h.Next != nil),
			"CanGoPrevious":  ro(h.Prev != nil),
			"CanPlay":        ro(h.Play != nil || h.Toggle != nil),
			"CanPause":       ro(h.Pause != nil || h.Toggle != nil),
			"CanSeek":        ro(h.Seek != nil),
			"CanControl":     ro(true),
		},
	})
	if err != nil {
		log.Printf("media keys: %v", err)
		conn.Close()
		return
	}
	for _, e := range []struct {
		v     any
		iface string
	}{{root{}, mprisRoot}, {player{}, mprisPlayer}} {
		if err := conn.ExportWithMap(e.v, busNames, mprisPath, e.iface); err != nil {
			log.Printf("media keys: %v", err)
			conn.Close()
			return
		}
	}
	node := &introspect.Node{
		Name: string(mprisPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{Name: mprisRoot, Methods: introspect.Methods(root{}), Properties: props.Introspection(mprisRoot)},
			{Name: mprisPlayer, Methods: playerMethods(), Properties: props.Introspection(mprisPlayer),
				Signals: []introspect.Signal{{Name: "Seeked", Args: []introspect.Arg{{Name: "Position", Type: "x"}}}}},
		},
	}
	if err := conn.Export(introspect.NewIntrospectable(node), mprisPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		log.Printf("media keys: %v", err)
	}

	// The plain name when it is free; a second player gets its own.
	bus := mprisRoot + ".dhvani"
	reply, err := conn.RequestName(bus, dbus.NameFlagDoNotQueue)
	if err == nil && reply != dbus.RequestNameReplyPrimaryOwner {
		bus = fmt.Sprintf("%s.dhvani.instance%d", mprisRoot, os.Getpid())
		reply, err = conn.RequestName(bus, dbus.NameFlagDoNotQueue)
	}
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		log.Printf("media keys: could not take the D-Bus name %s (%v)", bus, err)
		conn.Close()
		return
	}
	lnx.Lock()
	lnx.conn, lnx.props = conn, props
	lnx.Unlock()
	log.Printf("media keys: on (MPRIS %s)", bus)

	// Position is read by clients when they want it; keep it current.
	go func() {
		for range time.Tick(time.Second) {
			props.SetMust(mprisPlayer, "Position", us(position()))
		}
	}()
}

func update(st State, seeked bool) {
	lnx.Lock()
	defer lnx.Unlock()
	if st.Title != lnx.st.Title {
		lnx.track++
	}
	lnx.st, lnx.at = st, time.Now()
	if lnx.props == nil {
		return
	}
	status := "Playing"
	meta := map[string]dbus.Variant{"mpris:trackid": dbus.MakeVariant(noTrack)}
	switch {
	case st.Title == "":
		status = "Stopped"
	default:
		if st.Paused {
			status = "Paused"
		}
		meta = map[string]dbus.Variant{
			"mpris:trackid": dbus.MakeVariant(dbus.ObjectPath(fmt.Sprintf("/org/dhvani/MediaPlayer2/Track/%d", lnx.track))),
			"xesam:title":   dbus.MakeVariant(st.Title),
			"mpris:length":  dbus.MakeVariant(us(st.Len)),
		}
	}
	lnx.props.SetMust(mprisPlayer, "Position", us(st.Pos))
	lnx.props.SetMust(mprisPlayer, "Metadata", meta)
	lnx.props.SetMust(mprisPlayer, "PlaybackStatus", status)
	if seeked {
		if err := lnx.conn.Emit(mprisPath, mprisPlayer+".Seeked", us(st.Pos)); err != nil {
			log.Printf("media keys: %v", err)
		}
	}
}
