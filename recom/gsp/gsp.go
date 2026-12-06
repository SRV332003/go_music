// Package gsp picks the next song from the listening history with the GSP
// (Generalized Sequential Patterns) algorithm of Srikant and Agrawal (1996).
//
// The history is a list of plays. Plays close together in time form a
// session, the sequence GSP mines. Sessions that share songs form a phase: a
// period of life with its own songs. Each phase is mined on its own, so an
// old phase keeps its patterns however much newer history there is, and the
// songs just played decide which phase the next song comes from. Nothing is
// forgotten: playing a song from an old phase continues in that phase.
//
// The package does no I/O; package recom stores the history and calls it.
package gsp

import (
	"math"
	"math/rand"
	"sort"
	"strings"
	"time"
)

// Tunable rules. They are first estimates, not measured values.
const (
	// SessionGap ends a session: a pause longer than this between plays
	// starts a new one. It is also GSP's max-gap time constraint, as
	// patterns never cross sessions.
	SessionGap = 30 * time.Minute
	// AutoKeepRatio is how much of an auto-played song must be heard for
	// it to count as liked. Songs the user picked always count (unless
	// skipped).
	AutoKeepRatio = 0.7
	// PhaseJoin is the share of a session's songs that must already
	// belong to a phase for the session to join it.
	PhaseJoin = 0.5
	// NewPhaseSessions sessions that fit no phase start a new one, unless
	// StillCurrent sessions of the current phase come first: then they
	// were new songs of the current phase.
	NewPhaseSessions = 6
	StillCurrent     = 2
	// NewPhaseRepeat is the share of the waiting sessions' songs that must
	// recur in more than one of them for those sessions to be a new phase.
	// Scattered listening (random play) is not a phase: it joins the
	// current one.
	NewPhaseRepeat = 0.3
	// MaxPatternLen is the longest pattern mined: two songs of context
	// and the next one.
	MaxPatternLen = 3
	// MaxGap is how far apart, in songs, consecutive items of a pattern
	// may be within a session (1 means adjacent).
	MaxGap = 2
	// MinSupport and MinSupportFrac set a phase's minimum support: the
	// larger of MinSupport sessions and MinSupportFrac of its sessions.
	MinSupport     = 2
	MinSupportFrac = 0.05
	// ContextLen is how many of the songs just played decide the phase.
	// Each weighs twice the one before it, so the last song decides and
	// earlier ones only break ties between phases that hold it.
	ContextLen = 3
	// SkipPenalty is subtracted from a candidate's score once for each
	// time it was skipped right after the current song in that phase.
	SkipPenalty = 2.0
)

// Sources of a play: how it started.
const (
	User = "user" // picked by the user: play <id>, search, s, download
	Auto = "auto" // chosen by the player: next song, r
)

// How the player chose an Auto play.
const (
	ViaRandom = "random" // any song of the library
	ViaHabit  = "habit"  // a mined pattern
	ViaPhase  = "phase"  // a song of the phase, no pattern matched
)

// What ended a play.
const (
	Finished = "finished" // played to the end, the next song followed
	Next     = "next"     // the user pressed n
	Picked   = "picked"   // the user started another song
	Quit     = "quit"     // the player was closed
)

// SkipSeconds: a play the user ended (Next or Picked) before hearing this
// much is a skip.
const SkipSeconds = 30

// MinPlaySeconds: a play must be heard for more than this to count at all.
// Shorter ones (a quick flick past a song) are not saved to the history,
// and any already in it are ignored.
const MinPlaySeconds = 15

// FullListenSeconds: hearing this much of a song gives a play its full
// weight even if the song is longer, so long songs are not penalized for
// their length (see Event.Weight).
const FullListenSeconds = 180

// MinWeight is the least weight a kept play has, so a song picked and soon
// left still counts a little.
const MinWeight = 0.1

// Event is one play, as stored in the history file: the facts only, so the
// rules that read them (Skipped, Kept) can change without touching history.
type Event struct {
	Start    time.Time `json:"t"`               // when it started
	End      time.Time `json:"end"`             // when it changed
	Path     string    `json:"path"`            // the song file
	Source   string    `json:"src"`             // User or Auto
	Via      string    `json:"via,omitempty"`   // for Auto: ViaRandom, ViaHabit or ViaPhase
	Length   float64   `json:"len"`             // song length, seconds
	At       float64   `json:"at"`              // position when it changed, seconds
	Listened float64   `json:"heard"`           // seconds of audio heard: no pauses, no skipped-over parts
	EndedBy  string    `json:"ended_by"`        // Finished, Next, Picked or Quit
	Loops    int       `json:"loops,omitempty"` // times it started over (loop on)
}

// Ratio is the share of the song heard, at most 1.
func (e Event) Ratio() float64 {
	if e.Length <= 0 {
		return 0
	}
	return min(1, e.Listened/e.Length)
}

// Counted reports whether the play was heard long enough (more than
// MinPlaySeconds) to be saved and learned from.
func (e Event) Counted() bool { return e.Listened > MinPlaySeconds }

// Weight is how strongly the play says the user wanted the song, from how
// long it was heard: the share of the song heard, or of FullListenSeconds
// if that is more, between MinWeight and 1. A song that started over
// (loop on) weighs 1.
func (e Event) Weight() float64 {
	if e.Loops > 0 {
		return 1
	}
	return max(MinWeight, min(1, max(e.Ratio(), e.Listened/FullListenSeconds)))
}

// Skipped reports whether the user left the song early.
func (e Event) Skipped() bool {
	return (e.EndedBy == Next || e.EndedBy == Picked) && e.Loops == 0 && e.Listened < SkipSeconds
}

// Kept reports whether the play says the user wanted that song: not
// skipped, and either picked by the user or mostly heard.
func (e Event) Kept() bool {
	return !e.Skipped() && (e.Source == User || e.Ratio() >= AutoKeepRatio)
}

// Chosen reports whether the song was chosen for this listener (by the
// user or from their history) rather than at random. Only chosen songs say
// which phase a session belongs to: songs heard by chance would blur the
// line between phases.
func (e Event) Chosen() bool { return e.Via != ViaRandom }

// Session is a run of plays with no long pause.
type Session struct {
	Songs   []string    // kept songs, in order
	Weights []float64   // Weight of each of Songs
	Chosen  []string    // the kept songs that were Chosen: they decide the phase
	ChosenW []float64   // Weight of each of Chosen
	Skips   [][2]string // (song before, skipped song) pairs
	Start   time.Time
	End     time.Time
}

// Sessions splits events (in the order played) into sessions. Plays not
// Counted are ignored. Plays that were not kept are left out of the songs;
// skips are kept as pairs so the model can learn what not to play after a
// song.
func Sessions(events []Event) []Session {
	var out []Session
	var cur *Session
	for _, e := range events {
		if !e.Counted() {
			continue
		}
		if cur == nil || e.Start.Sub(cur.End) > SessionGap {
			out = append(out, Session{Start: e.Start, End: e.End})
			cur = &out[len(out)-1]
		}
		if e.End.After(cur.End) {
			cur.End = e.End
		}
		switch {
		case e.Kept():
			// A song repeated straight away (loop) says nothing new,
			// except that it was wanted: it keeps the larger weight.
			w := e.Weight()
			if n := len(cur.Songs); n == 0 || cur.Songs[n-1] != e.Path {
				cur.Songs = append(cur.Songs, e.Path)
				cur.Weights = append(cur.Weights, w)
				if e.Chosen() {
					cur.Chosen = append(cur.Chosen, e.Path)
					cur.ChosenW = append(cur.ChosenW, w)
				}
			} else {
				cur.Weights[n-1] = max(cur.Weights[n-1], w)
				if c := len(cur.Chosen); c > 0 && cur.Chosen[c-1] == e.Path {
					cur.ChosenW[c-1] = max(cur.ChosenW[c-1], w)
				}
			}
		case e.Skipped() && len(cur.Songs) > 0:
			cur.Skips = append(cur.Skips, [2]string{cur.Songs[len(cur.Songs)-1], e.Path})
		}
	}
	return out
}

// Pattern is a frequent sequence and the number of sessions it occurs in.
// Weight is its weighted support: over those sessions, the sum of the best
// occurrence's weight, the least Weight among its songs (a habit is as
// strong as its least-heard song). Support
// decides what is frequent; Weight only ranks what is.
type Pattern struct {
	Items   []string
	Support int
	Weight  float64
}

// key joins items into a map key. Paths cannot hold a NUL byte.
func key(items []string) string { return strings.Join(items, "\x00") }

// Mine runs GSP over seqs and returns every sequence of 1 to maxLen songs
// that occurs, with consecutive songs at most maxGap positions apart, in at
// least minSup sequences.
//
// Each element of a sequence here is a single song, so GSP's join and prune
// steps simplify: two frequent k-sequences p and q join when p without its
// first song equals q without its last, giving p followed by q's last song.
// Under a max-gap constraint GSP prunes only on contiguous subsequences, and
// for single-song elements those are exactly p and q, which are frequent.
func Mine(seqs [][]string, minSup, maxLen, maxGap int) []Pattern {
	return MineWeighted(seqs, nil, minSup, maxLen, maxGap)
}

// MineWeighted is Mine with a weight for each song of each sequence
// (weights[i][j] for seqs[i][j]; nil means all 1), giving each pattern its
// weighted support too.
//
// Frequency, and so GSP's pruning, stays on the plain session count:
// weighted-support measures in general are not anti-monotone, so pruning
// on them could drop patterns whose extensions qualify. The weights only
// rank the frequent patterns.
func MineWeighted(seqs [][]string, weights [][]float64, minSup, maxLen, maxGap int) []Pattern {
	var out []Pattern
	weight := func(i, j int) float64 {
		if weights == nil {
			return 1
		}
		return weights[i][j]
	}

	// Level 1: songs in at least minSup sequences.
	count := map[string]int{}
	wsum := map[string]float64{}
	for i, s := range seqs {
		best := map[string]float64{}
		for j, it := range s {
			if w, ok := best[it]; !ok || weight(i, j) > w {
				best[it] = weight(i, j)
			}
		}
		for it, w := range best {
			count[it]++
			wsum[it] += w
		}
	}
	level := map[string][]string{} // frequent sequences of the last level
	for it, c := range count {
		if c >= minSup {
			level[it] = []string{it}
			out = append(out, Pattern{[]string{it}, c, wsum[it]})
		}
	}
	frequent := []map[string][]string{nil, level} // frequent[k]: k-sequences

	for k := 2; k <= maxLen && len(level) > 0; k++ {
		// Candidates. Every pair of frequent songs is one at k=2, so they
		// are tested as needed instead of listed.
		var cands map[string]bool
		if k > 2 {
			cands = join(level)
			if len(cands) == 0 {
				break
			}
		}
		isCand := func(seq []string) bool {
			if k == 2 {
				return frequent[1][seq[0]] != nil && frequent[1][seq[1]] != nil
			}
			return cands[key(seq)]
		}

		// Count: each sequence supports a candidate once, however often
		// it occurs there. Occurrences are grown only from frequent
		// prefixes, as a candidate's prefix is always frequent.
		count := map[string]int{}
		wsum := map[string]float64{}
		items := map[string][]string{}
		for si, s := range seqs {
			best := map[string]float64{} // candidate -> best occurrence weight here
			var grow func(path []string, last int, w float64)
			grow = func(path []string, last int, w float64) {
				if len(path) == k {
					if isCand(path) {
						kk := key(path)
						if b, ok := best[kk]; !ok || w > b {
							best[kk] = w
						}
						if items[kk] == nil {
							items[kk] = append([]string(nil), path...)
						}
					}
					return
				}
				for j := last + 1; j < len(s) && j-last <= maxGap; j++ {
					next := append(path, s[j])
					if len(next) < k && frequent[len(next)][key(next)] == nil {
						continue
					}
					grow(next, j, min(w, weight(si, j)))
				}
			}
			for i := range s {
				if frequent[1][s[i]] != nil {
					grow([]string{s[i]}, i, weight(si, i))
				}
			}
			// Each sequence supports a candidate once.
			for kk, b := range best {
				count[kk]++
				wsum[kk] += b
			}
		}

		level = map[string][]string{}
		for kk, c := range count {
			if c >= minSup {
				level[kk] = items[kk]
				out = append(out, Pattern{items[kk], c, wsum[kk]})
			}
		}
		frequent = append(frequent, level)
	}
	return out
}

// join makes GSP's (k+1)-candidates from the frequent k-sequences.
func join(level map[string][]string) map[string]bool {
	byPrefix := map[string][][]string{} // first k-1 songs -> sequences
	for _, q := range level {
		p := key(q[:len(q)-1])
		byPrefix[p] = append(byPrefix[p], q)
	}
	cands := map[string]bool{}
	for _, p := range level {
		for _, q := range byPrefix[key(p[1:])] {
			cands[key(append(append([]string(nil), p...), q[len(q)-1]))] = true
		}
	}
	return cands
}

// Phase is a group of sessions that share songs, and what was mined from
// them.
type Phase struct {
	ID       int // 1-based, in order of first session
	Songs    map[string]int
	Sessions int
	First    time.Time
	Last     time.Time
	Patterns int

	seqs    [][]string
	weights [][]float64                   // Weight of each song of seqs
	heard   map[string]float64            // song -> sum of its Chosen plays' weights
	next    map[string]map[string]float64 // context key -> next song -> score
	penalty map[[2]string]int
}

// Model is the mined history.
type Model struct {
	Phases   []*Phase
	Current  *Phase // where the listening is now; nil with no history
	Sessions int

	songPhases map[string][]*Phase // song -> phases it was played in
}

// phasesOf returns the phases any of songs was played in, so a session is
// compared only with those, not with every phase.
func (m *Model) phasesOf(songs []string) []*Phase {
	seen := map[*Phase]bool{}
	var out []*Phase
	for _, s := range songs {
		for _, p := range m.songPhases[s] {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// Build groups the history into phases and mines each one.
//
// Sessions are taken in time order. One that mostly holds songs of a phase
// joins it: the current phase, or an older one it revisits (which does not
// make that phase current). Sessions that fit no phase wait, and later ones
// that mostly hold their songs join them. If NewPhaseSessions wait, they
// become a new current phase, if enough of their songs recur among them
// (NewPhaseRepeat); if StillCurrent sessions of the current phase come
// first, or the waiting ones are scattered, they join the current phase.
func Build(events []Event) *Model {
	m := &Model{songPhases: map[string][]*Phase{}}
	var skips [][][2]string // per phase
	add := func(p *Phase, s Session) {
		p.Sessions++
		if s.End.After(p.Last) {
			p.Last = s.End
		}
		p.seqs = append(p.seqs, s.Songs)
		p.weights = append(p.weights, s.Weights)
		for i, song := range s.Chosen {
			p.heard[song] += s.ChosenW[i]
			if p.Songs[song]++; p.Songs[song] == 1 {
				m.songPhases[song] = append(m.songPhases[song], p)
			}
		}
		skips[p.ID-1] = append(skips[p.ID-1], s.Skips...)
	}
	newPhase := func(first time.Time) *Phase {
		p := &Phase{ID: len(m.Phases) + 1, Songs: map[string]int{}, heard: map[string]float64{}, First: first}
		m.Phases = append(m.Phases, p)
		skips = append(skips, nil)
		return p
	}

	var pending []Session
	pendingSongs := map[string]int{}
	inPending := func(x string) bool { return pendingSongs[x] >= min(MinSupport, len(pending)) }
	stillCurrent := 0 // sessions of the current phase while some wait
	flush := func(p *Phase) {
		for _, s := range pending {
			add(p, s)
		}
		pending, pendingSongs, stillCurrent = nil, map[string]int{}, 0
	}

	for _, s := range Sessions(events) {
		if len(s.Songs) == 0 {
			continue
		}
		m.Sessions++
		if len(s.Chosen) == 0 {
			// Only songs heard by chance: learn their order, in the
			// current phase, but they say nothing about phases.
			if m.Current == nil {
				m.Current = newPhase(s.Start)
			}
			add(m.Current, s)
			continue
		}
		if m.Current == nil {
			m.Current = newPhase(s.Start)
			add(m.Current, s)
			continue
		}
		p, share := m.closest(s.Chosen)
		if len(pending) > 0 {
			if ps := shareIn(s.Chosen, inPending); ps >= PhaseJoin && ps > share {
				p = nil // it goes with the waiting sessions
			}
		}
		switch {
		case p == nil:
			pending = append(pending, s)
			for song := range distinct(s.Chosen) {
				pendingSongs[song]++
			}
			if len(pending) >= NewPhaseSessions {
				recur := 0
				for _, n := range pendingSongs {
					if n >= 2 {
						recur++
					}
				}
				if float64(recur) >= NewPhaseRepeat*float64(len(pendingSongs)) {
					m.Current = newPhase(pending[0].Start)
				}
				flush(m.Current)
			}
		case p == m.Current:
			add(p, s)
			if len(pending) > 0 {
				if stillCurrent++; stillCurrent >= StillCurrent {
					flush(p)
				}
			}
		default: // a revisit
			add(p, s)
		}
	}
	if m.Current != nil {
		flush(m.Current) // too few to be a phase yet
	}

	for i, p := range m.Phases {
		minSup := max(MinSupport, int(math.Ceil(MinSupportFrac*float64(len(p.seqs)))))
		p.next = map[string]map[string]float64{}
		// Mined twice: with gaps allowed, so a stray song in between does
		// not hide a habit, and back to back only, so songs that directly
		// follow weigh double.
		for gap := MaxGap; gap >= 1; gap-- {
			for _, pat := range MineWeighted(p.seqs, p.weights, minSup, MaxPatternLen, gap) {
				n := len(pat.Items)
				if n < 2 {
					continue
				}
				if gap == MaxGap {
					p.Patterns++
				}
				ctx := key(pat.Items[:n-1])
				if p.next[ctx] == nil {
					p.next[ctx] = map[string]float64{}
				}
				// Longer context is stronger evidence, and songs heard
				// through weigh more than ones left early.
				p.next[ctx][pat.Items[n-1]] += pat.Weight * float64(n-1)
			}
			if MaxGap == 1 {
				break
			}
		}
		p.penalty = map[[2]string]int{}
		for _, sk := range skips[i] {
			p.penalty[sk]++
		}
	}
	return m
}

// Has reports whether song belongs to the phase: played in it at least
// MinSupport times (once while the phase has one session), so a song heard
// there by chance does not tie it to the phase.
func (p *Phase) Has(song string) bool {
	return p.Songs[song] >= min(MinSupport, p.Sessions)
}

func distinct(songs []string) map[string]bool {
	d := map[string]bool{}
	for _, s := range songs {
		d[s] = true
	}
	return d
}

// shareIn is the share of the distinct songs for which in is true.
func shareIn(songs []string, in func(string) bool) float64 {
	d := distinct(songs)
	n := 0
	for s := range d {
		if in(s) {
			n++
		}
	}
	return float64(n) / float64(len(d))
}

// closest returns the phase holding the largest share of songs (the
// current one on a tie) and that share, or nil if no phase holds
// PhaseJoin of them.
func (m *Model) closest(songs []string) (*Phase, float64) {
	var best *Phase
	bestShare := 0.0
	for _, p := range m.phasesOf(songs) {
		share := shareIn(songs, p.Has)
		if share > bestShare || (share == bestShare && share > 0 && p == m.Current) {
			best, bestShare = p, share
		}
	}
	if bestShare < PhaseJoin {
		return nil, bestShare
	}
	return best, bestShare
}

// PhaseOf returns the phase the songs just played (oldest first) belong to:
// the one holding the most of the last ContextLen of them, each weighing
// twice the one before, so the last song decides and earlier ones break
// ties. With no match it is the current phase.
func (m *Model) PhaseOf(recent []string) *Phase {
	ctx := recent[max(0, len(recent)-ContextLen):]
	best, bestScore := m.Current, 0.0
	for _, p := range m.phasesOf(ctx) {
		score := 0.0
		for i, s := range ctx {
			if p.Has(s) {
				score += float64(int(1) << i)
			}
		}
		if score > bestScore || (score == bestScore && score > 0 && p == m.Current) {
			best, bestScore = p, score
		}
	}
	return best
}

// Reason says how a song was picked.
type Reason struct {
	Phase   int  // phase ID, 0 if none
	Pattern bool // from a mined pattern; otherwise from the phase's songs
}

// Predict picks the song to play after recent (the songs just played,
// oldest first), never one for which skip returns true. It first follows
// the phase's patterns that end the recent songs, then any song of the
// phase, each weighted by its score so the choice is never fixed. It
// returns "" when it has nothing to suggest.
func (m *Model) Predict(recent []string, skip func(string) bool, rng *rand.Rand) (string, Reason) {
	p := m.PhaseOf(recent)
	if p == nil {
		return "", Reason{}
	}

	score := map[string]float64{}
	for n := 1; n <= min(MaxPatternLen-1, len(recent)); n++ {
		for song, s := range p.next[key(recent[len(recent)-n:])] {
			score[song] += s
		}
	}
	if len(recent) > 0 {
		last := recent[len(recent)-1]
		for song := range score {
			score[song] -= SkipPenalty * float64(p.penalty[[2]string{last, song}])
		}
	}
	if song := pick(score, skip, rng); song != "" {
		return song, Reason{Phase: p.ID, Pattern: true}
	}

	songs := map[string]float64{}
	for song := range p.Songs {
		if p.Has(song) {
			songs[song] = p.heard[song] // how much it was heard, not just how often
		}
	}
	if song := pick(songs, skip, rng); song != "" {
		return song, Reason{Phase: p.ID}
	}
	return "", Reason{}
}

// pick returns a song with probability proportional to its score, among
// those scoring above zero that skip allows.
func pick(score map[string]float64, skip func(string) bool, rng *rand.Rand) string {
	songs := make([]string, 0, len(score))
	total := 0.0
	for song, s := range score {
		if s > 0 && !skip(song) {
			songs = append(songs, song)
			total += s
		}
	}
	if len(songs) == 0 {
		return ""
	}
	sort.Strings(songs) // map order is random; keep seeded runs repeatable
	r := rng.Float64() * total
	for _, song := range songs {
		if r -= score[song]; r < 0 {
			return song
		}
	}
	return songs[len(songs)-1]
}
