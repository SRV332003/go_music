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

	writes chan op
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

	writes, wrote = make(chan op, 256), make(chan struct{})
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
		evs = append(evs, e)
	}
	return evs, bad, sc.Err()
}

// writer appends plays to the history file until ch is closed.
func writer(ch <-chan op, done chan<- struct{}) {
	defer close(done)
	var f *os.File
	failed := false
	for o := range ch {
		if o.from != "" {
			// The file is written again: close it, and open it again for
			// the next play.
			if f != nil {
				f.Close()
				f = nil
			}
			if err := movePaths(historyFile(), o.from, o.to); err != nil {
				tui.Println("Could not update the listening history:", err)
			}
			continue
		}
		e := o.e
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
		case writes <- op{e: e}:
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

// Pick is a song chosen to play next.
type Pick struct {
	Song  filemanager.Song
	Src   string // gsp.User for a song the user queued, else gsp.Auto
	Via   string // gsp.ViaRandom, ViaHabit, ViaPhase, or ViaQueue
	Label string // how it was chosen, for the user: "queued", "habit, phase 2"...
}

// ViaQueue marks a song the user queued (it is recorded as their pick).
const ViaQueue = "queue"

// aheadLen is how many songs are chosen ahead, so the UI can show what
// comes next and it is what then plays.
const aheadLen = 3

var (
	queue      []filemanager.Song // songs the user queued, in order; played ones stay
	qpos       = -1               // index in queue of the song played last from it; -1 none
	ahead      []Pick             // songs chosen to follow aheadAfter
	aheadAfter string             // the song ahead follows
)

// Next chooses the song to play after current: the queue's next song
// (the queue keeps it: a place marks how far it has played), else the first
// song chosen ahead (UpNext shows them), else a new choice. It returns an
// empty Song when the library is empty. It is called from the speaker
// goroutine.
func Next(current filemanager.Song) Pick {
	mu.Lock()
	defer mu.Unlock()
	for qpos+1 < len(queue) {
		qpos++
		if song, ok := filemanager.SongByPath(queue[qpos].Path); ok {
			if aheadAfter == current.Path {
				aheadAfter = song.Path // what was chosen ahead still follows
			}
			log.Printf("recom: next %q from the queue (%d of %d)", filemanager.Title(song.Name), qpos+1, len(queue))
			return Pick{Song: song, Src: gsp.User, Via: ViaQueue, Label: "queued"}
		}
	}
	fillAhead(current)
	for len(ahead) > 0 {
		p := ahead[0]
		ahead = ahead[1:]
		aheadAfter = p.Song.Path
		if song, ok := filemanager.SongByPath(p.Song.Path); ok {
			p.Song = song
			log.Printf("recom: next %q (%s, mode %s, context %d songs)", filemanager.Title(song.Name), p.Label, mode, len(session))
			return p
		}
	}
	return Pick{Src: gsp.Auto, Via: gsp.ViaRandom, Label: "random"}
}

// UpNext is what plays after current: the queued songs, then up to n
// chosen ahead (which Next then plays, unless the user picks another song).
// It is called from the UI goroutine.
func UpNext(current filemanager.Song, n int) []Pick {
	mu.Lock()
	defer mu.Unlock()
	var out []Pick
	for _, s := range upcoming() {
		out = append(out, Pick{Song: s, Src: gsp.User, Via: ViaQueue, Label: "queued"})
	}
	if current.Path != "" {
		fillAhead(current)
		out = append(out, ahead...)
	}
	return out[:min(n, len(out))]
}

// recCache keeps the last Recommend answer: the card asks on every tick.
var recCache struct {
	key  string
	recs []Pick
}

// Recommend is up to n songs the listening history suggests after
// current, best first: GSP only, never random, and never the song
// playing or a queued one. Songs played lately come last. They are only
// suggestions: Next does not play them (unless chosen ahead anyway). It
// is called from the UI goroutine.
func Recommend(current filemanager.Song, n int) []Pick {
	if current.Path == "" || n <= 0 {
		return nil
	}
	mu.Lock()
	defer mu.Unlock()
	ctx := append([]string(nil), session...)
	if len(ctx) == 0 || ctx[len(ctx)-1] != current.Path {
		ctx = append(ctx, current.Path)
	}
	taken := map[string]bool{current.Path: true}
	var qk strings.Builder
	for _, s := range upcoming() {
		taken[s.Path] = true
		qk.WriteString(s.Path + "\x00")
	}
	key := fmt.Sprintf("%s\x01%p\x01%d\x01%d\x01%s", current.Path, model, len(events), n, qk.String())
	if recCache.key == key {
		return recCache.recs
	}
	lately := map[string]bool{}
	for _, p := range recent {
		lately[p] = true
	}
	missing := func(p string) bool {
		_, ok := filemanager.SongByPath(p)
		return !ok
	}
	// Songs not played lately first; then, if the list is short, those.
	recs := model.Recommend(ctx, n, func(p string) bool { return taken[p] || lately[p] || missing(p) })
	if len(recs) < n {
		for _, r := range recs {
			taken[r.Song] = true
		}
		recs = append(recs, model.Recommend(ctx, n-len(recs), func(p string) bool { return taken[p] || missing(p) })...)
	}
	var out []Pick
	for _, r := range recs {
		song, _ := filemanager.SongByPath(r.Song)
		if r.Pattern {
			out = append(out, Pick{Song: song, Src: gsp.User, Via: gsp.ViaHabit, Label: fmt.Sprintf("habit, phase %d", r.Phase)})
		} else {
			out = append(out, Pick{Song: song, Src: gsp.User, Via: gsp.ViaPhase, Label: fmt.Sprintf("phase %d", r.Phase)})
		}
	}
	recCache.key, recCache.recs = key, out
	return out
}

// fillAhead makes ahead the songs to follow current: kept when it was
// chosen for it, else chosen again. Call with mu held.
func fillAhead(current filemanager.Song) {
	if current.Path == "" {
		return
	}
	if aheadAfter != current.Path {
		ahead, aheadAfter = nil, current.Path
	}
	// Each choice follows the ones before it: they join the context and
	// are not chosen twice.
	// taken (playing, queued, up next) is never chosen; recent songs are
	// avoided while there are others.
	ctx := append([]string(nil), session...)
	taken := map[string]bool{current.Path: true}
	for _, s := range upcoming() {
		taken[s.Path] = true
		ctx = append(ctx, s.Path)
	}
	for _, p := range ahead {
		taken[p.Song.Path] = true
		ctx = append(ctx, p.Song.Path)
	}
	for len(ahead) < aheadLen {
		avoid := map[string]bool{}
		for p := range taken {
			avoid[p] = true
		}
		for _, p := range recent {
			avoid[p] = true
		}
		p := choose(current, ctx, avoid, taken)
		if p.Song.Path == "" || taken[p.Song.Path] {
			return // a library too small to fill the list
		}
		ahead = append(ahead, p)
		taken[p.Song.Path] = true
		ctx = append(ctx, p.Song.Path)
	}
}

// choose picks one song after the songs in ctx, none of avoid. Call with
// mu held.
func choose(current filemanager.Song, ctx []string, avoid, taken map[string]bool) Pick {
	useGSP := mode == GSP || (mode == Mix && rng.Intn(2) == 0)
	if useGSP {
		skip := func(p string) bool {
			if avoid[p] {
				return true
			}
			_, ok := filemanager.SongByPath(p)
			return !ok
		}
		path, why := model.Predict(ctx, skip, rng)
		if song, ok := filemanager.SongByPath(path); ok && path != "" {
			if why.Pattern {
				return Pick{Song: song, Src: gsp.Auto, Via: gsp.ViaHabit, Label: fmt.Sprintf("habit, phase %d", why.Phase)}
			}
			return Pick{Song: song, Src: gsp.Auto, Via: gsp.ViaPhase, Label: fmt.Sprintf("phase %d", why.Phase)}
		}
	}
	return Pick{Song: randomSong(avoid, taken), Src: gsp.Auto, Via: gsp.ViaRandom, Label: "random"}
}

// upcoming is the queued songs still to play. Call with mu held.
func upcoming() []filemanager.Song {
	return queue[qpos+1:]
}

// Enqueue adds song to the end of the queue and returns its place
// (1-based). A song still to play is not added twice: it keeps its place,
// which is returned with added false. A song the queue already played
// moves to the end, to play again.
func Enqueue(song filemanager.Song) (pos int, added bool) {
	mu.Lock()
	defer mu.Unlock()
	for i, s := range queue {
		if s.Path != song.Path {
			continue
		}
		if i > qpos {
			return i + 1, false
		}
		removeAt(i)
		break
	}
	queue = append(queue, song)
	// A song chosen ahead now plays from the queue: it is not chosen twice.
	for i, p := range ahead {
		if p.Song.Path == song.Path {
			ahead = append(ahead[:i:i], ahead[i+1:]...)
			break
		}
	}
	return len(queue), true
}

// removeAt takes queue[i] out, keeping the place: the song after the one
// played last still plays next. Call with mu held.
func removeAt(i int) {
	queue = append(queue[:i:i], queue[i+1:]...)
	if i <= qpos {
		qpos--
	}
}

// QueuedAt is the place (1-based) of the song at path in the queue when it
// is still to play, else 0.
func QueuedAt(path string) int {
	mu.Lock()
	defer mu.Unlock()
	for i, s := range upcoming() {
		if s.Path == path {
			return qpos + 2 + i
		}
	}
	return 0
}

// Queue is the songs queued, in order, and the place (1-based) of the
// song played last from it: 0 when none has played. The songs after it
// are still to play.
func Queue() ([]filemanager.Song, int) {
	mu.Lock()
	defer mu.Unlock()
	return append([]filemanager.Song(nil), queue...), qpos + 1
}

// PlayQueued makes the i-th (1-based) queued song the one playing from the
// queue: the songs after it follow. It returns the song for the caller to
// play.
func PlayQueued(i int) (filemanager.Song, bool) {
	mu.Lock()
	defer mu.Unlock()
	if i < 1 || i > len(queue) {
		return filemanager.Song{}, false
	}
	qpos = i - 1
	return queue[qpos], true
}

// Unqueue removes the i-th (1-based) queued song and returns it.
func Unqueue(i int) (filemanager.Song, bool) {
	mu.Lock()
	defer mu.Unlock()
	if i < 1 || i > len(queue) {
		return filemanager.Song{}, false
	}
	s := queue[i-1]
	removeAt(i - 1)
	return s, true
}

// MoveQueued moves the i-th (1-based) queued song to place to (clamped to
// the queue) and returns where it went; 0 when there is no i-th song. The
// song played last stays the one played last, wherever it goes.
func MoveQueued(i, to int) int {
	mu.Lock()
	defer mu.Unlock()
	if i < 1 || i > len(queue) {
		return 0
	}
	to = max(1, min(len(queue), to))
	last := ""
	if qpos >= 0 {
		last = queue[qpos].Path
	}
	s := queue[i-1]
	queue = append(queue[:i-1:i-1], queue[i:]...)
	queue = append(queue[:to-1:to-1], append([]filemanager.Song{s}, queue[to-1:]...)...)
	for j, q := range queue {
		if q.Path == last {
			qpos = j
		}
	}
	return to
}

// ClearQueue empties the queue and returns how many songs it held.
func ClearQueue() int {
	mu.Lock()
	defer mu.Unlock()
	n := len(queue)
	queue, qpos = nil, -1
	return n
}

// ClearPlayed removes the songs the queue has played, except the last
// one, and returns how many it removed.
func ClearPlayed() int {
	mu.Lock()
	defer mu.Unlock()
	if qpos <= 0 {
		return 0
	}
	n := qpos
	queue, qpos = queue[qpos:], 0
	return n
}

// Reshuffle drops the songs chosen ahead, so they are chosen again.
func Reshuffle() {
	mu.Lock()
	ahead, aheadAfter = nil, ""
	mu.Unlock()
}

// History is a copy of the listening history, oldest first.
func History() []gsp.Event {
	mu.Lock()
	defer mu.Unlock()
	return append([]gsp.Event(nil), events...)
}

// Phase describes the phase the listening is in now, or "" with none.
func Phase() string {
	mu.Lock()
	defer mu.Unlock()
	p := model.Current
	if p == nil {
		return ""
	}
	return fmt.Sprintf("phase %d of %d · since %s · %d songs, %d habits",
		p.ID, len(model.Phases), p.First.Format("Jan 2006"), len(p.Songs), p.Patterns)
}

// randomSong returns a random song not in avoid; when every song is (a
// small library), one not in must, else any song.
func randomSong(avoid, must map[string]bool) filemanager.Song {
	song := filemanager.GetRandom()
	for i := 0; i < 5 && avoid[song.Path]; i++ {
		song = filemanager.GetRandom()
	}
	if !avoid[song.Path] {
		return song
	}
	for _, skip := range []map[string]bool{avoid, must} {
		var free []filemanager.Song
		for _, s := range filemanager.Songs() {
			if !skip[s.Path] {
				free = append(free, s)
			}
		}
		if len(free) > 0 {
			return free[rng.Intn(len(free))]
		}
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
	ahead, aheadAfter = nil, "" // chosen in the old mode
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
