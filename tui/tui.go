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
}

// Sizes of the boxes. Together they take the width percent of the
// terminal's width (DefaultWidth unless set; MinWidth to MaxWidth), but
// never fewer than MinCols columns when the terminal has them, and its whole
// height but a line above and below. The logs box takes LogsPercent of that
// when it is at least LogsMinTotal columns.
const (
	DefaultWidth = 80
	MinWidth     = 20
	MaxWidth     = 100
	MinCols      = 40
	LogsPercent  = 35
	LogsMinTotal = 90
)

const (
	maxRows    = 7
	maxHistory = 200
	maxOut     = 5000 // lines of output kept
	maxLogs    = 3000 // lines of logs kept
)

var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

type ui struct {
	mu     sync.Mutex
	cfg    Config
	active bool // raw mode, full screen
	plain  bool // no terminal: plain lines
	raw    *term.State

	out, logs           []string  // output and log lines
	partial, logPartial string    // text not yet ended by a newline
	scroll, logScroll   int       // rows scrolled up from the newest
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

var u = &ui{posts: make(chan func(), 256)}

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
	u.mu.Unlock()
	for _, l := range cfg.Banner {
		Println(l)
	}

	keys := make(chan key, 256)
	go readKeys(keys)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()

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
	u.mu.Lock()
	defer u.mu.Unlock()
	if !u.active {
		os.Stdout.WriteString(s)
		return
	}
	var added []string
	u.partial, added = appendLines(&u.out, u.partial, s, maxOut)
	if u.scroll > 0 { // keep the scrolled view where it is
		u.scroll += wrappedRows(added, u.mainContentWidth())
	}
	u.redrawLocked()
}

func writeLog(s string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	var added []string
	u.logPartial, added = appendLines(&u.logs, u.logPartial, s, maxLogs)
	if u.logScroll > 0 {
		u.logScroll += wrappedRows(added, u.logsContentWidth())
	}
	if u.active && u.showLogs {
		u.redrawLocked()
	}
}

func wrappedRows(lines []string, w int) int {
	n := 0
	for _, l := range lines {
		n += len(Wrap(expandTabs(l), max(1, w)))
	}
	return n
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
	u.scroll, u.logScroll = 0, 0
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
	return u.mainContentWidth()
}

// refreshStatus redraws when the status line changed, a spinner or job is
// showing, or the terminal was resized.
func (u *ui) refreshStatus() {
	u.mu.Lock()
	cw := u.mainContentWidth()
	u.mu.Unlock()
	st := u.cfg.Status(cw)
	u.mu.Lock()
	sz := termSize()
	noteDone := !u.widthNoteUntil.IsZero() && time.Now().After(u.widthNoteUntil)
	if st != u.status || u.busy != nil || len(u.jobs) > 0 || sz.w != u.lastW || sz.h != u.lastH || noteDone {
		u.status = st
		if noteDone {
			u.widthNoteUntil = time.Time{}
		}
		u.redrawLocked()
	}
	u.mu.Unlock()
}

func (u *ui) redraw() {
	u.mu.Lock()
	u.redrawLocked()
	u.mu.Unlock()
}

// scrollBy scrolls the output (logs=false) or the logs by pages.
func (u *ui) scrollBy(pages int, logs bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	page := max(1, u.histRows-2)
	if logs {
		u.logScroll = max(0, u.logScroll+pages*page)
	} else {
		u.scroll = max(0, u.scroll+pages*page)
	}
	u.redrawLocked() // the renderer clamps the scroll to the content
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
