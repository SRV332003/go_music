package filemanager

import (
	"sort"
	"strings"
)

// Matches returns up to limit songs whose name holds every word of q (case
// ignored), best first: names that start with q, then names that hold q as
// typed, then the rest; shorter names first within each. It is used for the
// hints shown while typing, so it only reads names.
func Matches(q string, limit int) []Song {
	q = strings.ToLower(strings.TrimSpace(q))
	words := strings.Fields(q)
	if len(words) == 0 || limit <= 0 {
		return nil
	}
	mutex.Lock()
	defer mutex.Unlock()

	type hit struct {
		song Song
		rank int
		n    int // name length
	}
	var hits []hit
	for _, song := range files {
		name := strings.ToLower(song.Name)
		ok := true
		for _, w := range words {
			if !strings.Contains(name, w) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		rank := 2
		if strings.HasPrefix(name, q) {
			rank = 0
		} else if strings.Contains(name, q) {
			rank = 1
		}
		hits = append(hits, hit{song, rank, len(song.Name)})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].rank != hits[j].rank {
			return hits[i].rank < hits[j].rank
		}
		return hits[i].n < hits[j].n
	})
	out := make([]Song, 0, min(limit, len(hits)))
	for _, h := range hits[:min(limit, len(hits))] {
		out = append(out, h.song)
	}
	return out
}
