package player

import "testing"

// fakeSong is a seekable stream of n silent samples.
type fakeSong struct{ pos, n int }

func (f *fakeSong) Stream(s [][2]float64) (int, bool) {
	k := min(len(s), f.n-f.pos)
	f.pos += k
	return k, k > 0
}
func (f *fakeSong) Err() error       { return nil }
func (f *fakeSong) Len() int         { return f.n }
func (f *fakeSong) Position() int    { return f.pos }
func (f *fakeSong) Seek(p int) error { f.pos = p; return nil }
func (f *fakeSong) Close() error     { return nil }

// Listened time must leave out the parts skipped over: the counter sees
// only the samples that are played.
func TestHeardExcludesSkippedPart(t *testing.T) {
	song := &fakeSong{n: 1000}
	c := &counter{s: song}
	buf := make([][2]float64, 100)
	c.Stream(buf)  // hear 0-100
	c.Stream(buf)  // hear 100-200
	song.Seek(700) // skip 200-700
	c.Stream(buf)  // hear 700-800
	if c.n != 300 {
		t.Errorf("heard %d samples, want 300 (the 500 skipped must not count)", c.n)
	}
	song.Seek(song.Len()) // next: skip the rest
	c.Stream(buf)
	if c.n != 300 {
		t.Errorf("after next: heard %d samples, want 300", c.n)
	}
}
