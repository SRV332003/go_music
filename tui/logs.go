package tui

import (
	"os"
	"regexp"
	"strings"
)

// home is the home folder, written as ~ in the logs.
var home = func() string {
	h, err := os.UserHomeDir()
	if err != nil || len(h) < 2 {
		return ""
	}
	return h
}()

// tidyLog prepares log text for the logs box: no color escapes of its own,
// no invisible characters, and the home folder written as ~ (paths are most
// of what wraps).
func tidyLog(s string) string {
	s = Clean(ansi.ReplaceAllString(s, ""))
	if home != "" {
		s = strings.ReplaceAll(s, home, "~")
	}
	return s
}

var problem = regexp.MustCompile(`(?i)\b(error|errors|failed|fail|could not|cannot|can't|unable|denied|not permitted|panic)\b`)

// isProblem reports whether a log line tells of something that went wrong.
func isProblem(line string) bool { return problem.MatchString(line) }

var logHead = regexp.MustCompile(`^(\d\d:\d\d:\d\d )?([A-Za-z][\w.-]{1,15}:)?(.*)$`)

// sourceColors are the colors of the usual log sources; others get one by
// name.
var sourceColors = map[string]RGB{
	"yt-dlp": {110, 160, 255},
	"player": {100, 220, 150},
	"stream": {90, 200, 230},
	"recom":  {200, 140, 250},
	"art":    {240, 170, 200},
}

// colorLog colors a log line: the time dim, the source ("yt-dlp:") in its
// color, the rest muted, or red when it tells of a problem.
func colorLog(line string) string {
	m := logHead.FindStringSubmatch(line)
	if m == nil || Colors() == ColorsNone {
		return line
	}
	ts, src, rest := m[1], m[2], m[3]
	var b strings.Builder
	b.WriteString(Dim.Sprint(ts))
	if src != "" {
		name := strings.TrimSuffix(src, ":")
		c, ok := sourceColors[name]
		if !ok {
			c = SongColor(name)
		}
		if theme.Name == "mono" {
			c = theme.Muted
		}
		b.WriteString(c.Paint(src))
	}
	if isProblem(line) {
		b.WriteString(Red.Sprint(rest))
	} else {
		b.WriteString(Muted.Sprint(rest))
	}
	return b.String()
}

// LogAlert reports whether a problem was logged while the logs box was
// hidden (cleared when it is shown).
func LogAlert() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.logAlert
}
