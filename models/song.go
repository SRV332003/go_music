package models

import (
	"fmt"
	"time"
)

// Truncate returns s cut to at most n characters (runes, not bytes, so a
// multi-byte character is never split).
func Truncate(s string, n int) string {
	r := []rune(s)
	return string(r[:min(n, len(r))])
}

type Song struct {
	ID         int
	Name       string
	Path       string
	LastPlayed time.Time // when its last play that lasted 30 s heard started; zero if never
}

func (s Song) String() string {
	return fmt.Sprintf("%3d. %30s...", s.ID+1, Truncate(s.Name, 30))
}
