package handler

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/SRV332003/go_music/art"
	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/player"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/recom/gsp"
	"github.com/SRV332003/go_music/tui"
	"github.com/SRV332003/go_music/viz"
)

// The card's settings (/viz, /recs), saved in ~/.go_music.
var (
	vizOn  = true
	recsOn = true
)

// Sizes of the card.
const (
	artCols  = 8 // the cover is scaled this small only to find its color
	artRows  = 4
	vizRows  = 3
	recsN    = 3
	cardFull = 8 // rows of the card with the spectrum (and the cover)
)

// analyzer and samples belong to the UI goroutine (panel runs there).
var (
	analyzer = viz.New()
	samples  = make([]float64, viz.Size)
)

// bar is where the card's (or the status line's) progress bar was drawn
// last, so a click on it seeks. Only the UI goroutine uses it.
var bar struct {
	panelRow int // the card row holding the bar, -1 when none
	x0, w    int // its columns
	statusX0 int // the status line's bar, w 0 when none
	statusW  int
	recsRow  int // the first recommendation row, -1 when none
	recs     []recom.Pick
	queueRow int // the first queued song's row, -1 when none
	queue    []filemanager.Song
}

// panel is the top of the main box: the now-playing card and the
// recommendations, fitted into w×h.
func panel(w, h int) []string {
	bar.panelRow, bar.recsRow, bar.recs, bar.queueRow, bar.queue = -1, -1, nil, -1, nil
	st := player.Now()
	if st.Song.Path == "" {
		tui.SetTint(nil)
		stopVideo()
		return idleCard(w, h)
	}
	cardH := cardFull
	switch {
	case h >= cardFull:
	case h >= 5:
		cardH = 5 // no spectrum
	case h >= 3:
		cardH = 3 // title, bar, tags
	default:
		return nil
	}
	lines := card(st, w, cardH)
	// The video goes under the card, in what the queue and the
	// recommendations leave.
	reserve := 0
	if all, at := recom.Queue(); len(all) > at {
		reserve += 2 + min(queueMax, len(all)-at)
	}
	if recsOn {
		if n := len(recom.Recommend(st.Song, recsN)); n > 0 {
			reserve += 2 + n
		}
	}
	slot = nil
	if v := videoLines(st, w, h-len(lines)-1-reserve, len(lines)+1); len(v) > 0 {
		lines = append(append(lines, ""), v...)
	}
	if h >= len(lines)+3 {
		lines = append(lines, queueLines(w, h-len(lines)-2, len(lines)+1)...)
	}
	if recsOn && h >= len(lines)+3 {
		n := min(recsN, h-len(lines)-2)
		lines = append(lines, recLines(st, w, n, len(lines)+1)...)
	}
	return lines
}

// songColor is the color of the song playing: its cover's, else one for
// its name, or the theme's accent when song colors are off.
func songColor(st player.State, cover *art.Cover) tui.RGB {
	th := tui.CurrentTheme()
	if !th.SongColors {
		return th.Accent
	}
	if cover != nil && cover.Has && cover.Accent != (tui.RGB{}) {
		return cover.Accent
	}
	return tui.SongColor(filemanager.Title(st.Song.Name))
}

// card draws the song playing in h rows (8, 5 or 3) of w columns.
func card(st player.State, w, h int) []string {
	th := tui.CurrentTheme()
	title := filemanager.Title(st.Song.Name)

	// The cover is not drawn, but its main color tints the card.
	var cover *art.Cover
	if tui.Colors() != tui.ColorsNone {
		cover = art.Get(st.Song.Path, artCols, artRows, nil)
	}
	color := songColor(st, cover)
	if tui.CurrentTheme().SongColors {
		tui.SetTint(&color) // the rest of the main box takes it too
	} else {
		tui.SetTint(nil)
	}
	rw := w

	// The icon pulses gently while playing.
	icon := color.Paint("❚❚")
	if !st.Paused {
		t := float64(time.Now().UnixMilli()%1600) / 1600
		icon = color.Mix(tui.RGB{R: 255, G: 255, B: 255}, 0.35*(0.5+0.5*math.Sin(2*math.Pi*t))).PaintB("▶")
	}
	titleRow := icon + " " + color.PaintB(tui.Truncate(title, max(1, rw-2)))
	whyRow := "  " + tui.Muted.Sprint(tui.Truncate(st.Why, rw-2))

	// The progress bar and the times.
	length := clock(st.Len)
	times := tui.Muted.Sprintf("%*s / %s", len(length), clock(st.Pos), length)
	barW := max(4, rw-2-tui.Width(times)-2)
	frac := 0.0
	if st.Len > 0 {
		frac = float64(st.Pos) / float64(st.Len)
	}
	progress := "  " + smoothBar(frac, barW, color, th.Track) + "  " + times

	loop := "off"
	if st.Loop {
		loop = "on"
	}
	tags := fmt.Sprintf("vol %d%% · loop %s · next: %s", st.Volume, loop, recom.CurrentMode())
	if st.Paused {
		tags = "paused · " + tags
	}
	tagsRow := "  " + tui.Dim.Sprint(tui.Truncate(tags, rw-2))

	var text []string
	switch h {
	case 3:
		text = []string{tui.Truncate(icon+" "+color.PaintB(title), rw), progress, tagsRow}
		bar.panelRow = 1
	case 5:
		text = []string{titleRow, whyRow, "", progress, tagsRow}
		bar.panelRow = 3
	default:
		// The spectrum stands on the progress bar, which is drawn short
		// (smoothBar), so a slim gap parts them.
		text = []string{titleRow, whyRow, ""}
		for _, r := range spectrum(color, rw-2, vizOn) {
			text = append(text, "  "+r)
		}
		text = append(text, progress, tagsRow)
		bar.panelRow = 6
	}
	bar.x0, bar.w = 2, barW

	out := make([]string, len(text))
	for i, t := range text {
		out[i] = tui.Pad(t, rw)
	}
	return out
}

// spectrum is the visualizer's rows (vizRows of them, w columns), with a
// blank row padding them when it is off or nothing is heard.
func spectrum(color tui.RGB, w int, on bool) []string {
	if !on || tui.Colors() == tui.ColorsNone || w < 8 {
		return make([]string, vizRows)
	}
	rate, live := player.Samples(samples)
	if player.Now().Paused {
		live = false
	}
	levels := analyzer.Update(samples, rate, w, live)
	// The song's own color, a little deeper at the bottom and lighter at
	// the top (not faded toward the grey track, which looks muddy).
	low := color.Mix(tui.RGB{}, 0.18)
	high := color.Mix(tui.RGB{R: 255, G: 255, B: 255}, 0.3)
	return viz.Render(levels, analyzer.Peaks(), vizRows, low, high)
}

// smoothBar is a progress bar of w cells filled to f (0-1). It is drawn
// with "▇" (5/8 of a cell high), so the empty top of its row parts it from
// the spectrum above. The cell where it ends takes a color between the bar
// and the track, so it still moves smoothly within a cell.
func smoothBar(f float64, w int, c, track tui.RGB) string {
	if tui.Colors() == tui.ColorsNone {
		return tui.Bar(f, w)
	}
	f = max(0, min(1, f))
	pos := f * float64(w)
	full := int(pos)
	var b strings.Builder
	b.WriteString(c.Fg())
	b.WriteString(strings.Repeat("▇", full))
	rest := w - full
	if part := pos - float64(full); rest > 0 && part > 0.05 {
		b.WriteString(track.Mix(c, part).Fg() + "▇")
		rest--
	}
	b.WriteString(track.Fg())
	b.WriteString(strings.Repeat("▇", max(0, rest)))
	b.WriteString("\x1b[0m")
	return b.String()
}

// spread puts right at the right edge of a w-column row that starts with
// left (cutting left short if needed).
func spread(left, right string, w int) string {
	rw := tui.Width(right)
	if rw == 0 || tui.Width(left)+rw+2 > w {
		return tui.Truncate(left, w)
	}
	return left + strings.Repeat(" ", w-tui.Width(left)-rw) + right
}

// recLines lists the songs the listening history suggests after this
// one (GSP, never random): a header and up to n songs. They are not what
// plays next; a click plays one. row is the panel row the header goes on.
func recLines(st player.State, w, n, row int) []string {
	picks := recom.Recommend(st.Song, n)
	if len(picks) == 0 {
		return nil
	}
	lines := []string{"", spread(tui.Muted.Sprint("RECOMMENDED"), tui.Dim.Sprint("click plays · right-click queues"), w)}
	bar.recsRow, bar.recs = row+1, picks
	for i, p := range picks {
		mark := map[string]string{gsp.ViaHabit: "◆", gsp.ViaPhase: "◇"}[p.Via]
		// Names are cut to half the row, so long ones don't fill it.
		name := tui.Truncate(filemanager.Title(p.Song.Name), max(8, w/2))
		s := tui.Dim.Sprintf("%d ", i+1) + tui.Accent.Sprint(mark) + " " + name
		lines = append(lines, spread(s, tui.Dim.Sprint(p.Label), w))
	}
	return lines
}

// queueMax is how many queued songs the card lists.
const queueMax = 3

// queueLines lists the songs queued (what plays next, in order): a header
// and up to n of the songs still to play; nothing when none are. A click plays one now,
// a right click takes it out. row is the panel row the header goes on.
func queueLines(w, n, row int) []string {
	all, at := recom.Queue()
	q := all[at:] // still to play
	if len(q) == 0 || n <= 0 {
		return nil
	}
	shown := min(n, queueMax, len(q))
	right := "click plays · right-click removes · /queue edits"
	if more := len(q) - shown; more > 0 {
		right = fmt.Sprintf("+%d more · /queue to see all", more)
	}
	if tui.Width(right)+12 > w {
		right = "/queue"
	}
	count := fmt.Sprintf("  %d of %d in the queue", len(q), len(all))
	if len(q) == len(all) {
		count = fmt.Sprintf("  %d queued", len(q))
	}
	lines := []string{"", spread(tui.Muted.Sprint("UP NEXT")+tui.Dim.Sprint(count), tui.Dim.Sprint(right), w)}
	bar.queueRow, bar.queue = row+1, q[:shown]
	for i, s := range q[:shown] {
		name := tui.Truncate(filemanager.Title(s.Name), max(8, w-12))
		label := ""
		if i == 0 {
			label = "next"
		}
		lines = append(lines, spread(tui.Dim.Sprintf("%d ", at+i+1)+tui.Accent.Sprint("≡")+" "+name, tui.Dim.Sprint(label), w))
	}
	return lines
}

// idleCard is the panel with nothing playing: the card's shape, with the
// spectrum at rest and an empty bar, so nothing moves when a song starts.
func idleCard(w, h int) []string {
	if h < 3 {
		return nil
	}
	th := tui.CurrentTheme()
	title := th.Accent.PaintB("♪") + " " + tui.Bold.Sprint("Nothing playing")
	hint := "  " + tui.Muted.Sprint(tui.Truncate("type a song name · /ls browse the library · /random for a surprise · /stats", w-2))
	times := tui.Dim.Sprint("0:00 / 0:00")
	barW := max(4, w-2-tui.Width(times)-2)
	progress := "  " + smoothBar(0, barW, th.Accent, th.Track) + "  " + times
	tags := "  " + tui.Dim.Sprint(tui.Truncate(fmt.Sprintf("%d songs · next song: %s", filemanager.LenFiles(), recom.CurrentMode()), w-2))
	switch {
	case h >= cardFull:
		lines := []string{title, hint, ""}
		for _, r := range restingSpectrum(w - 2) {
			lines = append(lines, "  "+r)
		}
		return append(lines, progress, tags)
	case h >= 5:
		return []string{title, hint, "", progress, tags}
	}
	return []string{title, progress, tags}
}

// restingSpectrum is the spectrum with no sound: blank rows over a dim
// baseline where the bars stand. Bars still falling after a song stops
// settle into it.
func restingSpectrum(w int) []string {
	if !vizOn || tui.Colors() == tui.ColorsNone || w < 8 {
		return make([]string, vizRows)
	}
	levels := analyzer.Update(nil, 0, w, false)
	busy := false
	for _, l := range levels {
		if l > 0.01 {
			busy = true
			break
		}
	}
	th := tui.CurrentTheme()
	if busy { // the last song's bars, still coming down
		return viz.Render(levels, analyzer.Peaks(), vizRows, th.Accent.Mix(tui.RGB{}, 0.18), th.Accent)
	}
	rows := make([]string, vizRows)
	rows[vizRows-1] = th.Track.Mix(th.Dim, 0.5).Paint(strings.Repeat("▁", w))
	return rows
}

// onClick seeks when the progress bar is clicked, plays a queued or
// recommended song when one is clicked, and on a right click takes a queued
// song out or queues a recommended one.
func onClick(c tui.Click) {
	switch c.Area {
	case tui.AreaPanel:
		if !c.Right && c.Row == bar.panelRow && bar.w > 0 && c.Col >= bar.x0 && c.Col < bar.x0+bar.w {
			player.SeekFraction((float64(c.Col-bar.x0) + 0.5) / float64(bar.w))
			return
		}
		if i := c.Row - bar.queueRow; bar.queueRow >= 0 && i >= 0 && i < len(bar.queue) {
			// The queue may have moved on since the card was drawn: act on
			// the song clicked, wherever it is now.
			at := recom.QueuedAt(bar.queue[i].Path)
			if at == 0 {
				return
			}
			if c.Right {
				s, _ := recom.Unqueue(at)
				tui.Flash("removed " + tui.Truncate(filemanager.Title(s.Name), 30))
			} else if s, ok := recom.PlayQueued(at); ok {
				player.PlayWhy(s, "from the queue")
			}
			return
		}
		if i := c.Row - bar.recsRow; bar.recsRow >= 0 && i >= 0 && i < len(bar.recs) {
			if c.Right {
				n, added := recom.Enqueue(bar.recs[i].Song)
				if added {
					tui.Flash(fmt.Sprintf("queued #%d", n))
				} else {
					tui.Flash(fmt.Sprintf("already queued #%d", n))
				}
				return
			}
			player.Play(bar.recs[i].Song)
		}
	case tui.AreaStatus:
		if bar.statusW > 0 && c.Col >= bar.statusX0 && c.Col < bar.statusX0+bar.statusW {
			player.SeekFraction((float64(c.Col-bar.statusX0) + 0.5) / float64(bar.statusW))
		}
	}
}
