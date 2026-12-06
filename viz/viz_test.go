package viz

import (
	"math"
	"testing"

	"github.com/SRV332003/go_music/tui"
)

// A pure tone lights the band holding its frequency more than any other.
func TestToneLightsItsBand(t *testing.T) {
	const rate, n = 48000, 32
	s := make([]float64, Size)
	for i := range s {
		s[i] = 0.5 * math.Sin(2*math.Pi*1000*float64(i)/rate)
	}
	a := New()
	var lv []float64
	for i := 0; i < 5; i++ {
		lv = a.Update(s, rate, n, true)
	}
	best := 0
	for i := range lv {
		if lv[i] > lv[best] {
			best = i
		}
	}
	// The band holding 1 kHz on a 40 Hz-16 kHz log scale.
	want := int(float64(n) * math.Log(1000.0/40) / math.Log(16000.0/40))
	if best < want-1 || best > want+1 {
		t.Errorf("loudest band %d, want about %d (levels %.2f)", best, want, lv)
	}
}

func TestSilenceFalls(t *testing.T) {
	a := New()
	s := make([]float64, Size)
	for i := range s {
		s[i] = math.Sin(float64(i))
	}
	a.Update(s, 48000, 8, true)
	for i := 0; i < 60; i++ {
		a.Update(nil, 48000, 8, false)
	}
	for _, l := range a.levels {
		if l != 0 {
			t.Fatalf("levels after silence: %v", a.levels)
		}
	}
}

func TestRenderSize(t *testing.T) {
	rows := Render([]float64{0, 0.5, 1}, nil, 3, rgb(), rgb())
	if len(rows) != 3 {
		t.Fatalf("%d rows", len(rows))
	}
}

func rgb() tui.RGB { return tui.RGB{} }
