package gsp

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// history makes a synthetic listening history: phases of life one after
// another, each with its own songs and habitual orders (chains), played
// imperfectly: a chain is followed with probability follow, otherwise a
// random song of the phase plays, and now and then a song from anywhere.
type history struct {
	rng    *rand.Rand
	now    time.Time
	events []Event
}

func newHistory(seed int64) *history {
	return &history{rng: rand.New(rand.NewSource(seed)), now: time.Date(2023, 1, 1, 20, 0, 0, 0, time.UTC)}
}

func song(phase, n int) string { return fmt.Sprintf("/music/p%d/s%02d.mp3", phase, n) }

func chains(phase int) [][]string {
	return [][]string{
		{song(phase, 0), song(phase, 1), song(phase, 2), song(phase, 3)},
		{song(phase, 4), song(phase, 5), song(phase, 6), song(phase, 7)},
	}
}

// play adds one play of s and moves the clock past it.
func (h *history) play(s, src string, skipped bool) {
	sec, by := 200.0, Finished
	if skipped {
		sec, by = 20, Next // a skip, but heard long enough to be recorded
	}
	end := h.now.Add(time.Duration(sec) * time.Second)
	h.events = append(h.events, Event{Start: h.now, End: end, Path: s, Source: src,
		Length: 200, At: sec, Listened: sec, EndedBy: by})
	h.now = end.Add(5 * time.Second)
}

// endSession leaves a gap long enough to start a new session.
func (h *history) endSession() { h.now = h.now.Add(20 * time.Hour) }

// session plays one session of phase: a chain, followed imperfectly.
func (h *history) session(phase int, follow float64, ordered bool) {
	c := chains(phase)[h.rng.Intn(2)]
	songs := append([]string(nil), c...)
	if !ordered {
		h.rng.Shuffle(len(songs), func(i, j int) { songs[i], songs[j] = songs[j], songs[i] })
	}
	for i, s := range songs {
		switch {
		case h.rng.Float64() < 0.05:
			s = song(1+h.rng.Intn(3), h.rng.Intn(12)) // noise from anywhere
		case h.rng.Float64() > follow:
			s = song(phase, h.rng.Intn(12))
		}
		src := Auto
		if i == 0 {
			src = User
		}
		h.play(s, src, false)
	}
	h.endSession()
}

// threePhases is a history of three phases of 40 sessions each, in order.
func threePhases(seed int64, ordered bool) *history {
	h := newHistory(seed)
	for phase := 1; phase <= 3; phase++ {
		for i := 0; i < 40; i++ {
			h.session(phase, 0.85, ordered)
		}
	}
	return h
}

func phaseOfPath(p string) string { return strings.Split(p, "/")[2] }

func TestMineFindsOrderedPatterns(t *testing.T) {
	seqs := [][]string{
		{"a", "b", "c"},
		{"a", "b", "c", "d"},
		{"x", "a", "y", "b"},
		{"c", "b", "a"},
	}
	got := map[string]int{}
	for _, p := range Mine(seqs, 3, 3, 2) {
		got[strings.Join(p.Items, ">")] = p.Support
	}
	// a>b is in three sessions (the third with a gap of 2); b>a in one.
	if got["a>b"] != 3 {
		t.Errorf("support of a>b = %d, want 3 (all: %v)", got["a>b"], got)
	}
	if _, ok := got["b>a"]; ok {
		t.Errorf("b>a is in one session, yet found: %v", got)
	}
	// a>b>c is in two sessions only, below the minimum support of 3.
	if _, ok := got["a>b>c"]; ok {
		t.Errorf("a>b>c found below min support: %v", got)
	}
	got = map[string]int{}
	for _, p := range Mine(seqs, 2, 3, 2) {
		got[strings.Join(p.Items, ">")] = p.Support
	}
	if got["a>b>c"] != 2 {
		t.Errorf("support of a>b>c = %d, want 2 (all: %v)", got["a>b>c"], got)
	}
}

func TestMineRespectsMaxGap(t *testing.T) {
	seqs := [][]string{{"a", "x", "y", "b"}, {"a", "p", "q", "b"}}
	for _, p := range Mine(seqs, 2, 2, 2) {
		if strings.Join(p.Items, ">") == "a>b" {
			t.Fatalf("a>b is 3 songs apart, more than the max gap of 2")
		}
	}
}

func TestSessionsSplitOnGapAndDropSkips(t *testing.T) {
	h := newHistory(1)
	h.play("a", User, false)
	h.play("b", Auto, true) // skipped
	h.play("c", Auto, false)
	h.endSession()
	h.play("d", User, false)
	s := Sessions(h.events)
	if len(s) != 2 {
		t.Fatalf("got %d sessions, want 2", len(s))
	}
	if got := strings.Join(s[0].Songs, ","); got != "a,c" {
		t.Errorf("first session songs = %s, want a,c", got)
	}
	if len(s[0].Skips) != 1 || s[0].Skips[0] != [2]string{"a", "b"} {
		t.Errorf("skips = %v, want [[a b]]", s[0].Skips)
	}
}

// Phases must never mix two periods of life (that would blend their
// songs). Splitting one period in two is tolerated: picks still come from
// that period, as the last song played decides the phase.
func TestFindsPhases(t *testing.T) {
	exact := 0
	const runs = 30
	for seed := int64(1); seed <= runs; seed++ {
		m := Build(threePhases(seed, true).events)
		if len(m.Phases) == 3 {
			exact++
		}
		for _, p := range m.Phases {
			src := map[string]int{}
			total := 0
			for _, sq := range p.seqs {
				for _, x := range sq {
					src[phaseOfPath(x)]++
					total++
				}
			}
			top := 0
			for _, n := range src {
				top = max(top, n)
			}
			if float64(top) < 0.9*float64(total) {
				t.Errorf("seed %d: phase %d mixes periods: %v", seed, p.ID, src)
			}
		}
		if len(m.Phases) < 3 {
			t.Errorf("seed %d: %d phases, fewer than the 3 periods", seed, len(m.Phases))
		}
	}
	t.Logf("3 periods found as exactly 3 phases in %d of %d histories (others split one in two)", exact, runs)
}

// The core claim: years later, playing an old song brings back that time.
func TestRevisitingAnOldPhase(t *testing.T) {
	h := threePhases(2, true)
	m := Build(h.events)
	rng := rand.New(rand.NewSource(3))
	none := func(string) bool { return false }

	// Today (phase 3), the user puts on a phase 1 song.
	const tries = 1000
	samePhase, habitual := 0, 0
	for i := 0; i < tries; i++ {
		next, r := m.Predict([]string{song(3, 4), song(3, 5), song(1, 0)}, none, rng)
		if phaseOfPath(next) == "p1" {
			samePhase++
		}
		if next == song(1, 1) && r.Pattern {
			habitual++
		}
	}
	t.Logf("after a phase 1 song: %.0f%% of picks from phase 1, %.0f%% the song that used to follow it",
		100*float64(samePhase)/tries, 100*float64(habitual)/tries)
	if samePhase < tries*9/10 {
		t.Errorf("only %d/%d picks from the revisited phase", samePhase, tries)
	}
	if habitual < tries/4 {
		t.Errorf("the habitual next song was picked %d/%d times", habitual, tries)
	}

	// With no context it stays in the present.
	present := 0
	for i := 0; i < tries; i++ {
		if next, _ := m.Predict(nil, none, rng); phaseOfPath(next) == "p3" {
			present++
		}
	}
	if present != tries {
		t.Errorf("with no context, %d/%d picks were from the current phase", present, tries)
	}
}

// A revisit joins the old phase instead of starting a new one, so the old
// phase grows rather than being forgotten.
func TestRevisitSessionJoinsOldPhase(t *testing.T) {
	h := threePhases(4, true)
	before := Build(h.events)
	h.session(1, 0.85, true)
	after := Build(h.events)
	if len(after.Phases) != len(before.Phases) {
		t.Fatalf("a revisit made a new phase: %d -> %d", len(before.Phases), len(after.Phases))
	}
	if after.Current.ID != before.Current.ID {
		t.Errorf("a revisit changed the current phase: %d -> %d", before.Current.ID, after.Current.ID)
	}
	grew := 0
	for i, p := range after.Phases {
		if p.Sessions == before.Phases[i].Sessions+1 && phaseOfPath(firstSong(p)) == "p1" {
			grew++
		}
	}
	if grew != 1 {
		t.Errorf("the revisit did not join a phase 1 phase")
	}
}

func firstSong(p *Phase) string { return p.seqs[0][0] }

// Prediction quality on sessions it has not seen, against random choice.
func TestBeatsRandomOnUnseenSessions(t *testing.T) {
	train := threePhases(5, true)
	test := newHistory(6)
	for phase := 1; phase <= 3; phase++ {
		for i := 0; i < 10; i++ {
			test.session(phase, 0.85, true)
		}
	}
	m := Build(train.events)
	rng := rand.New(rand.NewSource(7))
	none := func(string) bool { return false }

	hits, total := 0, 0
	for _, s := range Sessions(test.events) {
		for i := 1; i < len(s.Songs); i++ {
			if next, _ := m.Predict(s.Songs[:i], none, rng); next == s.Songs[i] {
				hits++
			}
			total++
		}
	}
	rate, random := float64(hits)/float64(total), 1.0/36 // 36 songs
	t.Logf("next song right %.0f%% of the time; random: %.1f%%", 100*rate, 100*random)
	if rate < 10*random {
		t.Errorf("hit rate %.3f is under 10x random (%.3f)", rate, random)
	}
}

// With no habitual order there are no patterns, but picks stay in the phase.
func TestNoOrderFallsBackToPhase(t *testing.T) {
	m := Build(threePhases(8, false).events)
	rng := rand.New(rand.NewSource(9))
	none := func(string) bool { return false }
	same := 0
	for i := 0; i < 500; i++ {
		if next, _ := m.Predict([]string{song(2, 3)}, none, rng); phaseOfPath(next) == "p2" {
			same++
		}
	}
	t.Logf("unordered history: %.0f%% of picks from the same phase", 100*float64(same)/500)
	if same < 450 {
		t.Errorf("only %d/500 picks from the same phase", same)
	}
}

func TestSkipsLowerASong(t *testing.T) {
	build := func(skips int) *Model {
		h := threePhases(10, true)
		for i := 0; i < skips; i++ {
			h.play(song(3, 0), User, false)
			h.play(song(3, 1), Auto, true)
			h.endSession()
		}
		return Build(h.events)
	}
	count := func(m *Model) int {
		rng := rand.New(rand.NewSource(11))
		n := 0
		for i := 0; i < 1000; i++ {
			if next, _ := m.Predict([]string{song(3, 0)}, func(string) bool { return false }, rng); next == song(3, 1) {
				n++
			}
		}
		return n
	}
	before, after := count(build(0)), count(build(15))
	t.Logf("song after s00 picked %d/1000 times; after 15 skips: %d/1000", before, after)
	if after >= before/2 {
		t.Errorf("skips barely changed it: %d -> %d", before, after)
	}
}

func TestPredictHonorsSkipFunc(t *testing.T) {
	m := Build(threePhases(12, true).events)
	rng := rand.New(rand.NewSource(13))
	banned := song(1, 1)
	for i := 0; i < 300; i++ {
		if next, _ := m.Predict([]string{song(1, 0)}, func(s string) bool { return s == banned }, rng); next == banned {
			t.Fatal("picked a song the skip func excludes")
		}
	}
}

func TestEmptyHistory(t *testing.T) {
	m := Build(nil)
	if next, _ := m.Predict([]string{"a"}, func(string) bool { return false }, rand.New(rand.NewSource(1))); next != "" {
		t.Errorf("empty history suggested %q", next)
	}
}

func TestEventRules(t *testing.T) {
	cases := []struct {
		e             Event
		skipped, kept bool
	}{
		{Event{Source: Auto, Length: 200, Listened: 190, EndedBy: Finished}, false, true},
		{Event{Source: Auto, Length: 200, Listened: 100, EndedBy: Quit}, false, false},        // half heard
		{Event{Source: Auto, Length: 200, Listened: 10, EndedBy: Next}, true, false},          // skipped
		{Event{Source: User, Length: 200, Listened: 10, EndedBy: Picked}, true, false},        // picked, then left
		{Event{Source: User, Length: 200, Listened: 60, EndedBy: Next}, false, true},          // picked and heard a while
		{Event{Source: Auto, Length: 200, Listened: 10, At: 195, EndedBy: Next}, true, false}, // seeked to the end
		{Event{Source: Auto, Length: 200, Listened: 210, Loops: 1, EndedBy: Next}, false, true},
	}
	for i, c := range cases {
		if c.e.Skipped() != c.skipped || c.e.Kept() != c.kept {
			t.Errorf("case %d: skipped=%v kept=%v, want %v %v", i, c.e.Skipped(), c.e.Kept(), c.skipped, c.kept)
		}
	}
}

// In mix mode half the songs are random picks, heard through. They must not
// blur the line between phases.
func TestRandomPlaysDoNotHidePhases(t *testing.T) {
	h := newHistory(14)
	for phase := 1; phase <= 3; phase++ {
		for i := 0; i < 40; i++ {
			for j, s := range chains(phase)[h.rng.Intn(2)] {
				src := Auto
				if j == 0 {
					src = User
				}
				h.play(s, src, false)
				if h.rng.Intn(2) == 0 { // a random pick from the whole library
					h.play(song(1+h.rng.Intn(3), h.rng.Intn(12)), Auto, false)
					h.events[len(h.events)-1].Via = ViaRandom
				}
			}
			h.endSession()
		}
	}
	m := Build(h.events)
	if len(m.Phases) < 3 {
		t.Fatalf("found %d phases, want 3", len(m.Phases))
	}
	for _, p := range m.Phases {
		src := map[string]bool{}
		for s := range p.Songs {
			src[phaseOfPath(s)] = true
		}
		if len(src) != 1 {
			t.Errorf("phase %d holds songs of %v", p.ID, src)
		}
	}
	t.Logf("with half the plays random: %d phases", len(m.Phases))
}

func TestShortPlaysAreIgnored(t *testing.T) {
	h := newHistory(1)
	h.play("a", User, false)
	h.events = append(h.events, Event{Start: h.now, End: h.now.Add(10 * time.Second), Path: "b",
		Source: Auto, Length: 200, At: 10, Listened: 10, EndedBy: Next}) // flicked past
	h.now = h.now.Add(15 * time.Second)
	h.play("c", Auto, false)
	s := Sessions(h.events)
	if len(s) != 1 || strings.Join(s[0].Songs, ",") != "a,c" || len(s[0].Skips) != 0 {
		t.Errorf("sessions = %+v, want one session a,c with no skips", s)
	}
	if (Event{Listened: MinPlaySeconds}).Counted() {
		t.Errorf("a play of exactly %ds counted; it must be more", MinPlaySeconds)
	}
}

func TestEventWeight(t *testing.T) {
	for _, c := range []struct {
		e    Event
		want float64
	}{
		{Event{Length: 200, Listened: 200}, 1},
		{Event{Length: 200, Listened: 50}, 50.0 / 180}, // 50/180 beats the ratio 0.25
		{Event{Length: 600, Listened: 180}, 1},         // long song: FullListenSeconds is enough
		{Event{Length: 200, Listened: 16}, MinWeight},  // 16/180 is under the floor
		{Event{Length: 120, Listened: 90}, 0.75},       // ratio beats 90/180
		{Event{Length: 200, Listened: 20, Loops: 1}, 1},
	} {
		if got := c.e.Weight(); math.Abs(got-c.want) > 1e-9 {
			t.Errorf("Weight(%+v) = %v, want %v", c.e, got, c.want)
		}
	}
}

// Two continuations of a song are equally frequent, but one is always heard
// through and the other left early: the heard one must be picked more.
func TestDurationRanksPatterns(t *testing.T) {
	h := newHistory(1)
	add := func(s string, heard float64) {
		end := h.now.Add(time.Duration(heard) * time.Second)
		h.events = append(h.events, Event{Start: h.now, End: end, Path: s, Source: User,
			Length: 200, At: heard, Listened: heard, EndedBy: Finished})
		h.now = end.Add(5 * time.Second)
	}
	for i := 0; i < 6; i++ {
		add("x", 200)
		add("full", 200)
		h.endSession()
		add("x", 200)
		add("brief", 40)
		h.endSession()
	}
	m := Build(h.events)
	rng := rand.New(rand.NewSource(3))
	n := map[string]int{}
	for i := 0; i < 2000; i++ {
		next, why := m.Predict([]string{"x"}, func(s string) bool { return s == "x" }, rng)
		if !why.Pattern {
			t.Fatalf("picked %q without a pattern", next)
		}
		n[next]++
	}
	t.Logf("after x: full %d, brief %d", n["full"], n["brief"])
	if n["full"] < 3*n["brief"] {
		t.Errorf("heard-through song not preferred enough: full %d, brief %d", n["full"], n["brief"])
	}
}

func TestMineWeightedSupport(t *testing.T) {
	seqs := [][]string{{"a", "b"}, {"a", "b"}}
	w := [][]float64{{1, 1}, {1, 0.2}}
	for _, p := range MineWeighted(seqs, w, 2, 2, 1) {
		if strings.Join(p.Items, ",") == "a,b" {
			if p.Support != 2 || math.Abs(p.Weight-1.2) > 1e-9 {
				t.Errorf("a,b: support %d weight %v, want 2 and 1.2", p.Support, p.Weight)
			}
			return
		}
	}
	t.Error("a,b not mined")
}
