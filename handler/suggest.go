package handler

import (
	"context"
	"log"
	"strings"
	"time"

	"github.com/SRV332003/go_music/downloader"
	"github.com/SRV332003/go_music/tui"
)

// YouTube's search suggestions, shown under the "Search YouTube" row while
// typing. Each query is asked for once the typing pauses (suggestDelay),
// answers are cached, and until a query's answer arrives the cached answer
// of its longest prefix fills in (filtered to what still fits), so the rows
// don't flicker while typing. Everything here but the fetch itself runs on
// the UI goroutine.

const (
	suggestDelay = 180 * time.Millisecond
	suggestRows  = 8
	suggestCache = 300 // answers kept; the cache is emptied past this
)

var (
	suggestOn = true // /suggest; loaded in loadLook

	suggestAnswers = map[string][]string{}
	suggestWant    string             // the query the typing stopped at
	suggestTimer   *time.Timer        // waits suggestDelay for that
	suggestCancel  context.CancelFunc // the fetch in flight
	suggestLastErr string             // logged once until it changes
)

// suggestKey is how a query is cached: case and spacing don't matter.
func suggestKey(q string) string {
	return strings.ToLower(strings.Join(strings.Fields(q), " "))
}

// suggestions gives the suggestions known for q now, and, when they are not
// q's own, asks for them (an answer redraws the list with tui.Refresh).
func suggestions(q string) []string {
	if !suggestOn {
		return nil
	}
	key := suggestKey(q)
	if key == "" {
		return nil
	}
	if s, ok := suggestAnswers[key]; ok {
		return s
	}
	ask(key)
	return fromPrefix(key)
}

// fromPrefix is the cached answer of key's longest prefix, keeping the
// suggestions that still start with key.
func fromPrefix(key string) []string {
	for n := len(key) - 1; n > 0; n-- {
		s, ok := suggestAnswers[key[:n]]
		if !ok {
			continue
		}
		var out []string
		for _, v := range s {
			if k := suggestKey(v); strings.HasPrefix(k, key) && k != key {
				out = append(out, v)
			}
		}
		return out
	}
	return nil
}

// ask fetches key's suggestions once typing has paused on it.
func ask(key string) {
	if key == suggestWant && (suggestTimer != nil || suggestCancel != nil) {
		return // already waiting or fetching
	}
	suggestWant = key
	if suggestTimer != nil {
		suggestTimer.Stop()
	}
	suggestTimer = time.AfterFunc(suggestDelay, func() {
		tui.Post(func() {
			if suggestWant != key {
				return
			}
			suggestTimer = nil
			fetchSuggestions(key)
		})
	})
}

func fetchSuggestions(key string) {
	if suggestCancel != nil {
		suggestCancel() // the answer to an older query is not needed now
	}
	ctx, cancel := context.WithCancel(context.Background())
	suggestCancel = cancel
	go func() {
		res, err := downloader.Suggest(ctx, key, suggestRows)
		tui.Post(func() {
			if ctx.Err() == nil { // not replaced meanwhile
				cancel()
				suggestCancel = nil
			}
			if err != nil {
				if err != downloader.ErrCanceled && err.Error() != suggestLastErr {
					suggestLastErr = err.Error()
					log.Println("YouTube suggestions:", err)
				}
				return
			}
			suggestLastErr = ""
			if len(suggestAnswers) >= suggestCache {
				suggestAnswers = map[string][]string{}
			}
			suggestAnswers[key] = res
			if key == suggestWant {
				tui.Refresh()
			}
		})
	}()
}

// suggestRow is a suggestion as a row: Tab puts it in the input to refine
// it, Enter searches YouTube for it.
func suggestRow(s string) tui.Row {
	return tui.Row{
		Name: tui.Red.Sprint("⌕ ") + s, Desc: "YouTube",
		Line: s, Run: "/yt " + s, Echo: "search YouTube: " + s,
	}
}
