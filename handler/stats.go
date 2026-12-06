package handler

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/SRV332003/go_music/filemanager"
	"github.com/SRV332003/go_music/recom"
	"github.com/SRV332003/go_music/recom/gsp"
	"github.com/SRV332003/go_music/tui"
)

// statsCmd prints what the listening history says: the top songs and
// artists of the week, when you listen, how often you skip, the phase.
func statsCmd(string) {
	tui.Print(stats(recom.History(), time.Now(), tui.ContentWidth(), recom.Phase()))
}

// stats lays out the listening statistics of evs in w columns.
func stats(all []gsp.Event, now time.Time, w int, phase string) string {
	if len(all) == 0 {
		return "No listening history yet: play some songs and come back.\n"
	}
	period := "This week"
	var evs []gsp.Event
	for _, e := range all {
		if now.Sub(e.Start) <= 7*24*time.Hour {
			evs = append(evs, e)
		}
	}
	if len(evs) == 0 {
		period, evs = "All time", all
	}

	type tally struct {
		name  string
		plays int
		secs  float64
	}
	songs := map[string]*tally{}
	var hours [24]float64
	var listened float64
	skips := 0
	for _, e := range evs {
		listened += e.Listened
		if e.Skipped() {
			skips++
		}
		name := filepath.Base(e.Path)
		if s, ok := filemanager.SongByPath(e.Path); ok {
			name = s.Name
		}
		t := songs[e.Path]
		if t == nil {
			t = &tally{name: filemanager.Title(name)}
			songs[e.Path] = t
		}
		t.plays++
		t.secs += e.Listened
		// Spread the listening over the hours it covered.
		at, left := e.Start, e.Listened
		for left > 0 {
			next := at.Truncate(time.Hour).Add(time.Hour)
			chunk := minf(left, next.Sub(at).Seconds())
			hours[at.Hour()] += chunk
			left -= chunk
			at = next
		}
	}
	top := func(m map[string]*tally, n int) []*tally {
		var l []*tally
		for _, t := range m {
			l = append(l, t)
		}
		sort.Slice(l, func(i, j int) bool {
			if l[i].secs != l[j].secs {
				return l[i].secs > l[j].secs
			}
			return l[i].name < l[j].name
		})
		return l[:min(n, len(l))]
	}

	var b strings.Builder
	head := func(s string) { b.WriteString("\n" + tui.AccentB.Sprint(s) + "\n") }
	b.WriteString(tui.AccentB.Sprint(period) + tui.Muted.Sprintf("  ·  %s listened  ·  %d plays  ·  %d%% skipped",
		duration(listened), len(evs), 100*skips/len(evs)))
	if d := streak(all, now); d > 1 {
		b.WriteString(tui.Muted.Sprintf("  ·  %d-day streak", d))
	}
	b.WriteString("\n")

	head("Top songs")
	for i, t := range top(songs, 5) {
		right := fmt.Sprintf("%d× · %s", t.plays, duration(t.secs))
		b.WriteString(row(fmt.Sprintf("%d  ", i+1), t.name, right, w) + "\n")
	}
	head("When you listen")
	most := 0.0
	for _, h := range hours {
		most = max(most, h)
	}
	shades := []string{"·", "░", "▒", "▓", "█"}
	var strip strings.Builder
	for _, h := range hours {
		i := 0
		if most > 0 && h > 0 {
			i = 1 + int(h/most*3.999)
		}
		strip.WriteString(strings.Repeat(shades[i], 2))
	}
	b.WriteString(tui.Accent.Sprint(strip.String()) + "\n")
	axis := []byte(strings.Repeat(" ", 48)) // two columns an hour
	for _, h := range []int{0, 6, 12, 18} {
		copy(axis[h*2:], fmt.Sprint(h))
	}
	copy(axis[46:], "23")
	b.WriteString(tui.Dim.Sprint(string(axis)) + tui.Muted.Sprintf("   busiest: %02d:00", busiest(hours)) + "\n")

	if phase != "" {
		head("Your phase")
		b.WriteString(tui.Muted.Sprint(phase) + "\n")
	}
	return b.String()
}

// row is "n  name ...... right" in w columns.
func row(n, name, right string, w int) string {
	right = tui.Muted.Sprint(right)
	left := tui.Muted.Sprint(n) + tui.Truncate(name, max(4, w-tui.Width(n)-tui.Width(right)-2))
	return left + strings.Repeat(" ", max(1, w-tui.Width(left)-tui.Width(right))) + right
}

// streak is how many days in a row, up to today (or yesterday), had plays.
func streak(evs []gsp.Event, now time.Time) int {
	days := map[string]bool{}
	for _, e := range evs {
		days[e.Start.Format("2006-01-02")] = true
	}
	d := now
	if !days[d.Format("2006-01-02")] {
		d = d.AddDate(0, 0, -1)
	}
	n := 0
	for days[d.Format("2006-01-02")] {
		n++
		d = d.AddDate(0, 0, -1)
	}
	return n
}

func busiest(h [24]float64) int {
	best := 0
	for i := range h {
		if h[i] > h[best] {
			best = i
		}
	}
	return best
}

// duration writes seconds as "3h 12m", "41m" or "50s".
func duration(secs float64) string {
	s := int(secs)
	switch {
	case s >= 3600:
		return fmt.Sprintf("%dh %dm", s/3600, s/60%60)
	case s >= 60:
		return fmt.Sprintf("%dm", s/60)
	}
	return fmt.Sprintf("%ds", s)
}

func minf(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
