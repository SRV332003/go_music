// Package tui is the player's full-screen terminal interface. The screen
// holds a centered, bordered main box and, beside it, a box of raw logs:
//
//   - the main box shows the output (scrollable with PgUp/PgDn) and, at its
//     bottom, a status line, the input box (always focused) and under it the
//     suggestions for what is typed, or a line of key hints;
//   - the logs box shows system logs (config, yt-dlp, the next-song model),
//     everything written with Log/Logf/LogWriter.
//
// The boxes take a share of the terminal's width (Config.Width, changed
// with SetWidth), centered on screen.
//
// The whole screen is redrawn from state, so everything printed while the UI
// runs must go through Print/Println/Printf/Writer (output) or Log/Logf/
// LogWriter (logs). One goroutine (the one that calls Run) owns the UI: it
// reads keys and runs submitted lines and Post'ed functions. Other goroutines
// may call Print, Log, Post, Busy, StartJob and Pin.
package tui

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"golang.org/x/term"
)

// Key is a key that acts right away when the input is empty.
type Key int

const (
	KeySpace Key = iota + 1
	KeyLeft
	KeyRight
	KeyUp
	KeyDown
	KeyShiftLeft  // Shift+Left: narrower boxes (any input)
	KeyShiftRight // Shift+Right: wider boxes (any input)
)

// Row is one suggestion under the input box.
type Row struct {
	Name, Desc, Meta string
	Line             string // the input after Tab; "" keeps the input
	Run              string // what Enter runs; "" means Line
	Echo             string // shown as "› Echo" in the output when run; "" means Run
	NeedsMore        bool   // Enter completes to Line instead of running
	Red              bool   // draw Name in red (the YouTube row)
	Alt              string // what Ctrl+Q (or Alt+Enter) runs (e.g. queue the song); "" for nothing
	AltEcho          string // shown as "› AltEcho" when Alt runs; "" means Alt
	Ref              int    // the app's own reference for the row (a browser's Remove and Move get it)
}

// Area is a part of the main box a mouse click can land on.
type Area int

const (
	AreaPanel  Area = iota + 1 // the panel at the top (Config.Panel)
	AreaStatus                 // the status line
)

// Click is a mouse click the app may act on: Row and Col are 0-based within
// the area, W is the area's width.
type Click struct {
	Area     Area
	Row, Col int
	W        int
	Right    bool // the right button
}

// Config connects the UI to the app.
type Config struct {
	// Complete returns the suggestions for the input, and a hint shown when
	// there are none. It runs after every key, so it must be fast.
	Complete func(input string) (rows []Row, hint string)
	Status   func(width int) string // the status line above the input box
	Submit   func(line string)      // runs a line (on the UI goroutine)
	Key      func(k Key)            // a key pressed while the input is empty
	Quit     func()                 // Ctrl+C or Ctrl+D on an empty input
	Hint     string                 // key hints shown under an empty input
	Prompt   string                 // placeholder of the empty input
	Title    string                 // the app's name, on the main box's border
	Banner   []string               // lines printed when the UI starts
	Width    int                    // percent of the terminal's width the boxes take; 0 means DefaultWidth
	Logs     bool                   // start with the logs box shown
	Mouse    bool                   // start with mouse support on (SetMouse)
	// Panel returns the lines shown at the top of the main box (at most h
	// of them, each at most w columns), or nil for none. When it shows, the
	// status line does not (the panel says what is playing). It is called
	// on every tick (about 12 times a second) outside the UI's lock, so it
	// may lock the app's own state.
	Panel    func(w, h int) []string
	SongList func(w, h int) []Row // rows shown in the center when the right side is visible
	Click    func(c Click)        // a click on the panel or the status line
	// Picture returns the picture to draw over the panel (nil: none), in
	// terminals that show pictures (Graphics). It is called pictureEvery
	// on the UI goroutine, outside the lock.
	Picture func() *Picture
}

// pictureEvery is how often the picture is asked for (25 a second).
const pictureEvery = 40 * time.Millisecond

// Sizes of the boxes. The boxes take the width percent of the terminal's
// width (DefaultWidth unless set; MinWidth to MaxWidth), but never fewer than
// MinCols columns. When the logs strip is shown it appears below the main box,
// taking LogsHeightPercent of the usable terminal height (at least LogsMinHeight
// rows), with the main box getting the rest.
const (
	DefaultWidth  = 80
	MinWidth      = 20
	MaxWidth      = 100
	MinCols       = 40
	SidePercent   = 35 // right column takes this % of the total box width
	SideMinTotal  = 90 // minimum total box columns to show the right column
	SideMinHeight = 5  // minimum rows for each of the two right-column boxes
)

const (
	maxRows    = 7
	maxHistory = 200
	maxOut     = 5000 // lines of output kept
	maxLogs    = 3000 // lines of logs kept
	minHist    = 4    // output rows kept under the panel
	tickEvery  = 80 * time.Millisecond
)

// Sep splits a line of output or logs in two: the part after it is drawn
// at the right edge of the box (a time, say), the part before it cut short
// to leave room. Such a line never wraps.
const Sep = "\x1f"

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type ui struct {
	mu     sync.Mutex
	cfg    Config
	active bool // raw mode, full screen
	plain  bool // no terminal: plain lines
	raw    *term.State

	out, logs           []string // output and log lines
	outBase, logBase    int      // the absolute index of out[0] and logs[0] (for Line)
	partial, logPartial string   // text not yet ended by a newline
	echo                *Line    // the "› …" line of the line being submitted (TakeEcho)
	logAlert            bool     // a problem was logged while the logs box was hidden
	flash               string   // a short note on the main box's bottom border
	flashUntil          time.Time
	panel               []string // the panel's lines, from Config.Panel at the last tick
	songList            []Row    // the song list rows, from Config.SongList at the last tick
	hoverSong           int      // absolute index of the hovered song row; -1 = none
	mouse               bool
	hit                 hitMap // where things were drawn, for mouse clicks
	pic                 picState
	picDirty            bool // the screen was repainted: place the picture again
	browse              *browser
	scroll, logScroll   int       // rows scrolled up from the newest
	songScroll          int       // rows scrolled down in the song list (0 = top/most-recent)
	widthPct            int       // the width set with SetWidth
	previewPct          int       // a width shown instead until cleared (PreviewWidth); 0 means none
	widthNoteUntil      time.Time // show the width on the main box's border until then
	showLogs            bool
	lastRows            []string // the rows on screen, to write only those that change
	lastCursor          cursor
	lastW, lastH        int
	histRows            int // rows of output the main box showed last

	// input and suggestions; written by the UI goroutine under mu
	buf         []rune
	pos         int
	rows        []Row
	hint        string
	sel, top    int
	rowLimit    int   // list rows that fit when last drawn (at most maxRows)
	statusAt    int   // the status line's index in the last frame, -1 if none
	listAt      int   // the first suggestion row's index in the last frame
	listN       int   // suggestion rows in the last frame
	listTop     int   // the index (in rows) of the first one shown
	hidden      bool  // Esc closed the list until the next edit
	pinned      []Row // rows set by Pin, kept while the input is pinnedInput
	pinnedInput string
	status      string

	busy *busy
	jobs []*Job
	spin int

	history []string
	histIdx int
	draft   string

	posts chan func()
}

type busy struct {
	label  string
	start  time.Time
	cancel func()
}

var u = &ui{posts: make(chan func(), 256), hoverSong: -1}

// Job is a long task shown as a line above the status line.
type Job struct {
	label    string
	progress string
	cancel   func()
}

// Run starts the UI and runs it until the program exits.
func Run(cfg Config) {
	u.cfg = cfg
	fd := int(os.Stdin.Fd())
	if !enableVT() || !term.IsTerminal(fd) || !term.IsTerminal(int(os.Stdout.Fd())) {
		runPlain()
		return
	}
	raw, err := term.MakeRaw(fd)
	if err != nil {
		runPlain()
		return
	}
	u.mu.Lock()
	u.raw, u.active, u.widthPct, u.showLogs = raw, true, clampWidth(cfg.Width), cfg.Logs
	os.Stdout.WriteString("\x1b[?1049h\x1b[H\x1b[2J") // the alternate screen
	if cfg.Picture != nil {
		os.Stdout.WriteString(queryGraphics())
	}
	u.mouse = cfg.Mouse
	if u.mouse {
		os.Stdout.WriteString(mouseOn)
	}
	u.mu.Unlock()
	for _, l := range cfg.Banner {
		Println(l)
	}

	keys := make(chan key, 256)
	go readKeys(keys)
	tick := time.NewTicker(tickEvery)
	defer tick.Stop()
	pics := time.NewTicker(pictureEvery)
	defer pics.Stop()

	u.refresh()
	u.refreshStatus()
	for {
		select {
		case k, ok := <-keys:
			if !ok {
				u.cfg.Quit()
				return
			}
			u.handle(k)
		case fn := <-u.posts:
			fn()
			u.redraw()
		case <-tick.C:
			u.spin++
			u.refreshStatus()
		case <-pics.C:
			if u.cfg.Picture != nil && Graphics() {
				p := u.cfg.Picture()
				u.mu.Lock()
				u.drawPicture(p)
				u.mu.Unlock()
			}
		}
	}
}

// runPlain reads lines without a screen, for when stdin or stdout is not a
// terminal (or a Windows console without ANSI support).
func runPlain() {
	u.plain = true
	for _, l := range u.cfg.Banner {
		fmt.Println(l)
	}
	lines := make(chan string)
	go func() {
		sc := bufio.NewScanner(os.Stdin)
		for sc.Scan() {
			lines <- sc.Text()
		}
		close(lines)
	}()
	fmt.Print("> ")
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				u.cfg.Quit()
				return
			}
			if line = strings.TrimSpace(line); line != "" {
				u.cfg.Submit(line)
			}
			fmt.Print("> ")
		case fn := <-u.posts:
			fn()
		}
	}
}

// Post runs fn on the UI goroutine (which then redraws).
func Post(fn func()) { u.posts <- fn }

// Print, Println and Printf add to the output.
func Print(a ...any)                 { write(fmt.Sprint(a...)) }
func Println(a ...any)               { write(fmt.Sprintln(a...)) }
func Printf(format string, a ...any) { write(fmt.Sprintf(format, a...)) }

// Writer adds to the output.
func Writer() io.Writer { return writerFunc(write) }

// Log and Logf add to the logs box. Logs are kept from the start of the
// program, also before Run.
func Log(a ...any)                 { writeLog(fmt.Sprintln(a...)) }
func Logf(format string, a ...any) { writeLog(fmt.Sprintf(format, a...)) }

// LogWriter adds to the logs box, for log.SetOutput.
func LogWriter() io.Writer { return writerFunc(writeLog) }

type writerFunc func(string)

func (f writerFunc) Write(p []byte) (int, error) { f(string(p)); return len(p), nil }

// appendLines adds the complete lines of partial+s to *lines and returns
// the rest, and how many lines were added.
func appendLines(lines *[]string, partial, s string, keep int) (string, []string) {
	s = partial + s
	i := strings.LastIndexByte(s, '\n')
	if i < 0 {
		return s, nil
	}
	added := strings.Split(strings.ReplaceAll(s[:i], "\r", ""), "\n")
	*lines = append(*lines, added...)
	if len(*lines) > keep {
		*lines = append([]string(nil), (*lines)[len(*lines)-keep:]...)
	}
	return s[i+1:], added
}

func write(s string) {
	s = Clean(s)
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.active {
		os.Stdout.WriteString(strings.ReplaceAll(s, Sep, "  "))
		return
	}
	var added []string
	n := len(u.out)
	u.partial, added = appendLines(&u.out, u.partial, s, maxOut)
	u.outBase += n + len(added) - len(u.out) // lines dropped from the front
	if u.scroll > 0 {                        // keep the scrolled view where it is
		u.scroll += wrappedRows(added, u.outContentWidth())
	}
	u.redrawLocked()
}

func writeLog(s string) {
	s = tidyLog(s)
	u.mu.Lock()
	defer u.mu.Unlock()
	var added []string
	n := len(u.logs)
	u.logPartial, added = appendLines(&u.logs, u.logPartial, s, maxLogs)
	u.logBase += n + len(added) - len(u.logs)
	start := len(u.logs) - len(added)
	for i, l := range added {
		if !u.showLogs && isProblem(l) {
			u.logAlert = true
		}
		u.logs[start+i] = colorLog(l)
	}
	if u.logScroll > 0 {
		u.logScroll += wrappedRows(added, u.logsContentWidth())
	}
	if u.active && (u.showLogs || u.logAlert) {
		u.redrawLocked()
	}
}

func wrappedRows(lines []string, w int) int {
	n := 0
	for _, l := range lines {
		if strings.Contains(l, Sep) {
			n++
			continue
		}
		n += len(Wrap(expandTabs(l), max(1, w)))
	}
	return n
}

// Line is a line of the output (AddLine) or of the logs (AddLogLine) that
// can be changed after it was added, e.g. to show progress in place.
type Line struct {
	abs  int // index in the output or logs since the start
	logs bool
}

// AddLine adds text (one line, no newline) to the output and returns it, so
// it can be changed later.
func AddLine(text string) *Line {
	flushPartial()
	u.mu.Lock()
	abs := u.outBase + len(u.out)
	u.mu.Unlock()
	write(strings.ReplaceAll(text, "\n", " ") + "\n")
	return &Line{abs: abs}
}

// AddLogLine adds text (one line) to the logs and returns it.
func AddLogLine(text string) *Line {
	u.mu.Lock()
	abs := u.logBase + len(u.logs)
	if u.logPartial != "" {
		abs++
	}
	u.mu.Unlock()
	writeLog(strings.ReplaceAll(text, "\n", " ") + "\n")
	return &Line{abs: abs, logs: true}
}

// Set replaces the line's text. A line dropped from the output (cleared or
// scrolled out of what is kept) is not shown again.
func (l *Line) Set(text string) {
	if l == nil {
		return
	}
	text = strings.ReplaceAll(text, "\n", " ")
	u.mu.Lock()
	defer u.mu.Unlock()
	if l.logs {
		text = tidyLog(text)
		if i := l.abs - u.logBase; i >= 0 && i < len(u.logs) {
			u.logs[i] = colorLog(text)
			if u.active && u.showLogs {
				u.redrawLocked()
			}
		}
		return
	}
	text = Clean(text)
	if !u.active {
		if u.plain {
			fmt.Println(strings.ReplaceAll(text, Sep, "  "))
		}
		return
	}
	if i := l.abs - u.outBase; i >= 0 && i < len(u.out) {
		u.out[i] = text
		u.redrawLocked()
	}
}

// TakeEcho returns the "› …" line printed for the line being submitted, so
// the command can turn it into its result (one line instead of two), or nil
// when there is none or it was taken already. Call it on the UI goroutine.
func TakeEcho() *Line {
	l := u.echo
	u.echo = nil
	return l
}

// WithEcho runs fn (on the UI goroutine) with l as the line TakeEcho
// returns, e.g. to let a finished download's line show the song it plays.
func WithEcho(l *Line, fn func()) {
	old := u.echo
	u.echo = l
	fn()
	u.echo = old
}

// Flash shows note on the main box's bottom border for a few seconds.
func Flash(note string) {
	u.mu.Lock()
	u.flash, u.flashUntil = Clean(note), time.Now().Add(2500*time.Millisecond)
	u.redrawLocked()
	u.mu.Unlock()
}

// flushPartial ends a line left open by Print.
func flushPartial() {
	u.mu.Lock()
	p := u.partial
	u.mu.Unlock()
	if p != "" {
		write("\n")
	}
}

// Clear empties the output.
func Clear() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.outBase += len(u.out)
	u.out, u.partial, u.scroll = nil, "", 0
	u.redrawLocked()
}

// Stop leaves the full screen and gives the terminal back. Call it before
// exiting.
func Stop() {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.active {
		return
	}
	if u.mouse {
		os.Stdout.WriteString(mouseOff)
	}
	if Graphics() {
		os.Stdout.WriteString(clearPictures())
		removeTempPictures()
	}
	os.Stdout.WriteString("\x1b[?2026l\x1b[?25h\x1b[?1049l")
	term.Restore(int(os.Stdin.Fd()), u.raw)
	u.active = false
}

// Pin shows rows (results of a search for input) under the input until it
// is edited or Esc is pressed, and sets the input to input.
func Pin(input string, rows []Row) {
	Post(func() {
		if u.plain {
			for _, r := range rows {
				fmt.Printf("  %-40s %s  %s\n", r.Run, r.Name, r.Desc)
			}
			return
		}
		u.mu.Lock()
		u.buf, u.pos = []rune(input), len([]rune(input))
		u.pinned, u.pinnedInput = rows, input
		u.mu.Unlock()
		u.refresh()
	})
}

// Busy shows a spinner with label in place of the suggestions until done is
// called. Ctrl+C on an empty input calls cancel.
func Busy(label string, cancel func()) (done func()) {
	b := &busy{label: label, start: time.Now(), cancel: cancel}
	u.mu.Lock()
	u.busy = b
	if u.active {
		u.redrawLocked()
	} else if u.plain {
		fmt.Println(label)
	}
	u.mu.Unlock()
	return func() {
		u.mu.Lock()
		if u.busy == b {
			u.busy = nil
			u.redrawLocked()
		}
		u.mu.Unlock()
	}
}

// StartJob shows a job line above the status line. Ctrl+C on an empty input
// cancels the newest job.
func StartJob(label string, cancel func()) *Job {
	j := &Job{label: label, cancel: cancel}
	u.mu.Lock()
	u.jobs = append(u.jobs, j)
	u.redrawLocked()
	u.mu.Unlock()
	return j
}

// Progress sets the text after the job's label (a bar, a percentage...).
func (j *Job) Progress(text string) {
	u.mu.Lock()
	j.progress = text
	u.redrawLocked()
	u.mu.Unlock()
}

// Done removes the job line.
func (j *Job) Done() {
	u.mu.Lock()
	for i, x := range u.jobs {
		if x == j {
			u.jobs = append(u.jobs[:i], u.jobs[i+1:]...)
			break
		}
	}
	u.redrawLocked()
	u.mu.Unlock()
}

// SetWidth sets the percent of the terminal's width the boxes take
// (clamped to MinWidth-MaxWidth; 0 means DefaultWidth).
func SetWidth(percent int) {
	u.mu.Lock()
	u.widthPct = clampWidth(percent)
	u.scroll, u.logScroll, u.songScroll = 0, 0, 0
	u.widthNoteUntil = time.Now().Add(1500 * time.Millisecond)
	u.redrawLocked()
	u.mu.Unlock()
}

// WidthPercent is the percent of the terminal's width the boxes take.
func WidthPercent() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return clampWidth(u.widthPct)
}

// PreviewWidth shows the boxes at percent (clamped like SetWidth) without
// changing the width set with SetWidth, until it is called with 0. It takes
// effect at the next redraw, so it may be called from Config.Complete.
func PreviewWidth(percent int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if percent == 0 {
		u.previewPct = 0
	} else {
		u.previewPct = clampWidth(percent)
	}
}

// shownWidth is the percent the boxes are drawn at. Call with u.mu held.
func (u *ui) shownWidth() int {
	if u.previewPct != 0 {
		return u.previewPct
	}
	return clampWidth(u.widthPct)
}

// WidthRange is the range of width percents that change the layout on this
// terminal: below lo the boxes stay MinCols columns wide.
func WidthRange() (lo, hi int) {
	return widthFloor(termSize().w), MaxWidth
}

func clampWidth(p int) int {
	if p == 0 {
		return DefaultWidth
	}
	return max(MinWidth, min(MaxWidth, p))
}

// SetLogs shows or hides the logs box.
func SetLogs(on bool) {
	u.mu.Lock()
	u.showLogs = on
	if on {
		u.logAlert = false
	}
	u.logScroll = 0
	u.redrawLocked()
	u.mu.Unlock()
}

// LogsShown reports whether the logs box is chosen (it shows when there is
// room for it).
func LogsShown() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.showLogs
}

// ContentWidth is the number of columns an output line may use without
// wrapping.
func ContentWidth() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.active {
		return termSize().w
	}
	return u.outContentWidth()
}

// refreshStatus asks the app for the status line, the panel and the song list,
// and redraws when they changed, a spinner or job is showing, or the terminal
// was resized. The app is called without the lock held.
func (u *ui) refreshStatus() {
	u.mu.Lock()
	cw := u.mainContentWidth()
	ph := u.panelRoom()
	slH := u.songListRoom()
	u.mu.Unlock()
	st := Clean(u.cfg.Status(cw))
	var panel []string
	if u.cfg.Panel != nil && ph > 0 {
		panel = u.cfg.Panel(cw, ph)
		if len(panel) > ph {
			panel = panel[:ph]
		}
		for i := range panel {
			panel[i] = Clean(panel[i])
		}
	}
	var songList []Row
	if u.cfg.SongList != nil && slH > 0 {
		songList = u.cfg.SongList(cw, slH)
	}
	u.mu.Lock()
	sz := termSize()
	now := time.Now()
	noteDone := !u.widthNoteUntil.IsZero() && now.After(u.widthNoteUntil)
	flashDone := u.flash != "" && now.After(u.flashUntil)
	panelChanged := strings.Join(panel, "\n") != strings.Join(u.panel, "\n")
	songListChanged := slKey(songList) != slKey(u.songList)
	if st != u.status || panelChanged || songListChanged || u.busy != nil || len(u.jobs) > 0 || sz.w != u.lastW || sz.h != u.lastH || noteDone || flashDone {
		u.status, u.panel, u.songList = st, panel, songList
		if noteDone {
			u.widthNoteUntil = time.Time{}
		}
		if flashDone {
			u.flash = ""
		}
		u.redrawLocked()
	}
	u.mu.Unlock()
}

// panelRoom is how many rows the panel may take: what the main box has
// left once the input block (without its status line, which the panel
// replaces), a blank row and minHist rows of output are placed. 0 means
// there is no room for one. Call with u.mu held.
func (u *ui) panelRoom() int {
	if !u.active || u.cfg.Panel == nil {
		return 0
	}
	g := u.geometry()
	inner := g.h - 2
	lines, _, _ := u.frame(g.mainW-4, inner)
	used := len(lines)
	if u.statusAt >= 0 {
		used--
	}
	room := inner - used - 1 - minHist - 1 // the panel is followed by a blank row
	if room < 3 {
		return 0
	}
	return room
}

// songListRoom is how many rows of song list the center can hold when the right
// side is visible. 0 means no room or no right side. Call with u.mu held.
func (u *ui) songListRoom() int {
	if !u.active || u.cfg.SongList == nil {
		return 0
	}
	g := u.geometry()
	if g.sideW == 0 {
		return 0
	}
	inner := g.h - 2
	lines, _, _ := u.frame(g.mainW-4, inner)
	blank := 0
	if inner > len(lines) {
		blank = 1
	}
	return max(0, inner-len(lines)-blank)
}

// slKey is a cheap fingerprint of song list rows for change detection.
func slKey(rows []Row) string {
	var sb strings.Builder
	for _, r := range rows {
		sb.WriteString(r.Name)
		sb.WriteByte('\x1f')
		sb.WriteString(r.Meta)
		sb.WriteByte('\n')
	}
	return sb.String()
}

func (u *ui) redraw() {
	u.mu.Lock()
	u.redrawLocked()
	u.mu.Unlock()
}

// scrollBy scrolls the output (logs=false) or the logs by pages.
func (u *ui) scrollBy(pages int, logs bool) {
	u.mu.Lock()
	page := max(1, u.histRows-2)
	u.mu.Unlock()
	u.scrollRows(pages*page, logs)
}

// scrollRows scrolls the output or the logs by n rows (up when positive).
func (u *ui) scrollRows(n int, logs bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if logs {
		u.logScroll = max(0, u.logScroll+n)
	} else {
		u.scroll = max(0, u.scroll+n)
	}
	u.redrawLocked() // the renderer clamps the scroll to the content
}

// scrollSong scrolls the song list box by n rows (positive = further down).
func (u *ui) scrollSong(n int) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.songScroll = max(0, u.songScroll+n)
	u.redrawLocked()
}

func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for _, part := range strings.SplitAfter(s, "\t") {
		if strings.HasSuffix(part, "\t") {
			part = part[:len(part)-1]
			b.WriteString(part)
			col += Width(part)
			n := 8 - col%8
			b.WriteString(strings.Repeat(" ", n))
			col += n
		} else {
			b.WriteString(part)
		}
	}
	return b.String()
}
