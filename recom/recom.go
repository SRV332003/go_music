// Package recom chooses the next song and keeps the listening history it
// learns from. The history is ~/.go_music/history.jsonl, one play per
// line (see gsp.Event); the mode is in ~/.go_music/next_mode.
package recom

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/SRV332003/go_music/tui"
	"io/fs"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/recom/gsp"
)

// Mode is how the next song is chosen.
type Mode string

const (
	Random Mode = "random" // any song of the library
	GSP    Mode = "gsp"    // from the listening history
	Mix    Mode = "mix"    // each song: GSP or random, 50/50
)

// DefaultMode keeps learned habits and new discoveries side by side.
const DefaultMode = Mix

// remineEvery is how many new plays trigger mining the history again.
const remineEvery = 10

// recentLen is how many of the session's latest plays are not picked again.
const recentLen = 10

var (
	mu      sync.Mutex
	mode    = DefaultMode
	events  []gsp.Event // the whole history, oldest first
	model   = gsp.Build(nil)
	mining  bool
	fresh   int      // plays since the model was built
	session []string // songs kept in this session, in order
	recent  []string // latest plays of this session, kept or not
	lastEnd time.Time
	rng     = rand.New(rand.NewSource(time.Now().UnixNano()))

	writes chan gsp.Event
	wrote  chan struct{}
)

func historyFile() string { return filepath.Join(filemanager.ConfigDir(), "history.jsonl") }
func modeFile() string    { return filepath.Join(filemanager.ConfigDir(), "next_mode") }

// Load reads the mode and the history, mines the history in the background
// and starts saving new plays. Call it once, before anything is played.
// Problems are printed; the player works without a history.
func Load() {
	if b, err := os.ReadFile(modeFile()); err == nil {
		if m := Mode(strings.TrimSpace(string(b))); valid(m) {
			mode = m
		}
	}

	evs, bad, err := readHistory(historyFile())
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		tui.Println("Could not read the listening history:", err)
	}
	if bad > 0 {
		tui.Println("Ignored", bad, "unreadable lines in", historyFile())
	}
	events = evs
	// A restart within a session carries on with it.
	if s := gsp.Sessions(evs); len(s) > 0 && time.Since(s[len(s)-1].End) <= gsp.SessionGap {
		last := s[len(s)-1]
		session = append(session, last.Songs...)
		recent = append(recent, last.Songs[max(0, len(last.Songs)-recentLen):]...)
		lastEnd = last.End
	}
	mining = true
	go remine(evs)

	writes, wrote = make(chan gsp.Event, 256), make(chan struct{})
	go writer(writes, wrote)
}

// readHistory reads the history file, skipping lines it cannot parse (a
// line cut short by a crash, say) and counting them.
func readHistory(path string) (evs []gsp.Event, bad int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var e gsp.Event
		if json.Unmarshal([]byte(line), &e) != nil || e.Path == "" {
			bad++
			continue
		}
		if !e.Counted() {
			continue // too short to learn from (older files may hold some)
		}
		evs = append(evs, e)
	}
	return evs, bad, sc.Err()
}

// writer appends plays to the history file until ch is closed.
func writer(ch <-chan gsp.Event, done chan<- struct{}) {
	defer close(done)
	var f *os.File
	failed := false
	for e := range ch {
		if f == nil && !failed {
			var err error
			if err = os.MkdirAll(filemanager.ConfigDir(), 0777); err == nil {
				f, err = os.OpenFile(historyFile(), os.O_APPEND|os.O_CREATE|os.O_RDWR, 0666)
			}
			if err == nil {
				err = endLine(f)
			}
			if err != nil {
				tui.Println("Could not save the listening history:", err)
				failed = true
			}
		}
		if f == nil {
			continue
		}
		b, _ := json.Marshal(e)
		if _, err := f.Write(append(b, '\n')); err != nil {
			tui.Println("Could not save the listening history:", err)
			f.Close()
			f, failed = nil, true
		}
	}
	if f != nil {
		f.Close()
	}
}

// endLine adds a newline if the file does not end in one (a line cut short
// by a crash), so the next play starts a line of its own.
func endLine(f *os.File) error {
	info, err := f.Stat()
	if err != nil || info.Size() == 0 {
		return err
	}
	last := make([]byte, 1)
	if _, err := f.ReadAt(last, info.Size()-1); err != nil {
		return err
	}
	if last[0] != '\n' {
		_, err = f.Write([]byte{'\n'})
	}
	return err
}

// remine builds a model from evs and makes it current.
// If enough plays came in meanwhile, it learns again.
func remine(evs []gsp.Event) {
	start := time.Now()
	m := gsp.Build(evs)
	log.Printf("recom: model built from %d plays, %d sessions in %s", len(evs), m.Sessions, time.Since(start).Round(time.Millisecond))
	mu.Lock()
	model, mining = m, false
	if fresh >= remineEvery {
		fresh, mining = 0, true
		evs = append([]gsp.Event(nil), events...)
		mu.Unlock()
		remine(evs)
		return
	}
	mu.Unlock()
}

// Record saves one finished play and learns from it. It is called from the
// speaker goroutine, so it never waits on the disk.
func Record(e gsp.Event) {
	if e.Path == "" {
		return
	}
	if !e.Counted() {
		// Too short to say anything: not saved or learned from. It still
		// keeps the song from being picked again right away.
		mu.Lock()
		recent = append(recent, e.Path)
		if len(recent) > recentLen {
			recent = recent[len(recent)-recentLen:]
		}
		mu.Unlock()
		log.Printf("recom: %s heard %.1fs, not recorded (need more than %ds)", filepath.Base(e.Path), e.Listened, gsp.MinPlaySeconds)
		return
	}
	mu.Lock()
	if e.Start.Sub(lastEnd) > gsp.SessionGap {
		session, recent = nil, nil
	}
	lastEnd = e.End
	if e.Kept() && (len(session) == 0 || session[len(session)-1] != e.Path) {
		session = append(session, e.Path)
	}
	recent = append(recent, e.Path)
	if len(recent) > recentLen {
		recent = recent[len(recent)-recentLen:]
	}
	events = append(events, e)
	if fresh++; fresh >= remineEvery && !mining {
		fresh, mining = 0, true
		go remine(append([]gsp.Event(nil), events...))
	}
	full := false
	if writes != nil { // nil before Load and after Close
		select {
		case writes <- e:
		default:
			full = true
		}
	}
	mu.Unlock()
	if full {
		tui.Println("Listening history is behind; a play was not saved.")
	}
}

// Unplayable keeps a song that could not be opened from being picked again
// in this session.
func Unplayable(path string) {
	mu.Lock()
	recent = append(recent, path)
	if len(recent) > recentLen {
		recent = recent[len(recent)-recentLen:]
	}
	mu.Unlock()
}

// Close saves the plays still waiting to be written. Plays recorded after
// it are not saved.
func Close() {
	mu.Lock()
	ch, done := writes, wrote
	writes = nil
	mu.Unlock()
	if ch == nil {
		return
	}
	close(ch)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

// Next chooses the song to play after current. via is how (gsp.ViaRandom,
// ViaHabit or ViaPhase) and label says it for the user, e.g. "habit, phase
// 2". It returns an empty Song when the library is empty. It is called from
// the speaker goroutine.
func Next(current filemanager.Song) (song filemanager.Song, via, label string) {
	mu.Lock()
	m, md := model, mode
	ctx := append([]string(nil), session...)
	avoid := map[string]bool{current.Path: true}
	for _, p := range recent {
		avoid[p] = true
	}
	useGSP := md == GSP || (md == Mix && rng.Intn(2) == 0)
	mu.Unlock()
	log.Printf("recom: next after %q, mode %s, habits=%v, context %d songs", filemanager.Title(current.Name), md, useGSP, len(ctx))

	if useGSP {
		skip := func(p string) bool {
			if avoid[p] {
				return true
			}
			_, ok := filemanager.SongByPath(p)
			return !ok
		}
		mu.Lock()
		path, why := m.Predict(ctx, skip, rng)
		mu.Unlock()
		if song, ok := filemanager.SongByPath(path); ok && path != "" {
			if why.Pattern {
				return song, gsp.ViaHabit, fmt.Sprintf("habit, phase %d", why.Phase)
			}
			return song, gsp.ViaPhase, fmt.Sprintf("phase %d", why.Phase)
		}
	}
	return randomSong(avoid), gsp.ViaRandom, "random"
}

// randomSong returns a random song, trying not to pick one in avoid.
func randomSong(avoid map[string]bool) filemanager.Song {
	song := filemanager.GetRandom()
	for i := 0; i < 5 && avoid[song.Path]; i++ {
		song = filemanager.GetRandom()
	}
	return song
}

func valid(m Mode) bool { return m == Random || m == GSP || m == Mix }

// SetMode chooses how the next song is picked and saves the choice.
func SetMode(m Mode) error {
	if !valid(m) {
		return fmt.Errorf("unknown mode %q: use random, gsp or mix", m)
	}
	mu.Lock()
	mode = m
	mu.Unlock()
	if err := os.MkdirAll(filemanager.ConfigDir(), 0777); err != nil {
		return err
	}
	return os.WriteFile(modeFile(), []byte(m), 0666)
}

// CurrentMode is how the next song is chosen now.
func CurrentMode() Mode {
	mu.Lock()
	defer mu.Unlock()
	return mode
}

// Status describes the mode and what has been learned.
func Status() string {
	mu.Lock()
	defer mu.Unlock()
	var b strings.Builder
	fmt.Fprintf(&b, "Next song mode: %s\n", mode)
	fmt.Fprintf(&b, "History: %d plays; learned from %d sessions", len(events), model.Sessions)
	if mining {
		b.WriteString(" (learning...)")
	} else if fresh > 0 {
		fmt.Fprintf(&b, " (%d newer plays are learned after %d more)", fresh, remineEvery-fresh)
	}
	b.WriteString("\n")
	if len(model.Phases) == 0 {
		b.WriteString("No phases yet: keep listening and they will appear.\n")
		return b.String()
	}
	for _, p := range model.Phases {
		cur := ""
		if p == model.Current {
			cur = "  <- now"
		}
		fmt.Fprintf(&b, "  phase %d: %s to %s, %d sessions, %d songs, %d habits%s\n",
			p.ID, p.First.Format("Jan 2006"), p.Last.Format("Jan 2006"), p.Sessions, len(p.Songs), p.Patterns, cur)
	}
	return b.String()
}
