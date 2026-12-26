package composer

import (
	"sort"
	"sync"
)

// MaxFrecencyEntries is the most entries frecency.json keeps (Requirement 22.73).
const MaxFrecencyEntries = 1000

const msPerDay = 86400000.0

// FrecencyScore is the Frecency_Score of a path used `frequency` times, last at
// lastOpenMs (Unix milliseconds), at nowMs: frequency / (1 + days since last
// use). It matches the reference TUI. A last use after now counts as now.
func FrecencyScore(frequency float64, lastOpenMs, nowMs int64) float64 {
	if frequency <= 0 {
		return 0
	}
	elapsed := float64(nowMs - lastOpenMs)
	if elapsed < 0 {
		elapsed = 0
	}
	return frequency / (1 + elapsed/msPerDay)
}

// RankByFrecency orders the Core paths by 1/(position+1) * (1 + score(path)),
// highest first. The sort is stable, so paths with equal products keep the Core
// order and paths without a score keep it relative to each other. It returns
// exactly the input paths: none is added, lost or repeated (Requirement 22.74).
func RankByFrecency(paths []string, score func(path string) float64) []string {
	out := append([]string(nil), paths...)
	if score == nil || len(out) < 2 {
		return out
	}
	type scored struct {
		path string
		prod float64
	}
	s := make([]scored, len(out))
	for i, p := range out {
		sc := score(p)
		if sc < 0 {
			sc = 0
		}
		s[i] = scored{p, (1 + sc) / float64(i+1)}
	}
	sort.SliceStable(s, func(a, b int) bool { return s[a].prod > s[b].prod })
	for i := range s {
		out[i] = s[i].path
	}
	return out
}

// FrecencySource ranks and records the files of the completions and the search
// Dialog. The path is relative to the session folder, as the Core returns it.
type FrecencySource interface {
	Score(path string) float64
	Record(path string)
}

var frec = struct {
	mu  sync.RWMutex
	src FrecencySource
}{}

// SetFrecency installs the source used by RankPaths, RecordPath and the accept
// of a file completion. nil removes it.
func SetFrecency(s FrecencySource) {
	frec.mu.Lock()
	frec.src = s
	frec.mu.Unlock()
}

func frecency() FrecencySource {
	frec.mu.RLock()
	defer frec.mu.RUnlock()
	return frec.src
}

// RankPaths orders Core paths by frecency; without a source it returns them
// unchanged.
func RankPaths(paths []string) []string {
	s := frecency()
	if s == nil {
		return append([]string(nil), paths...)
	}
	return RankByFrecency(paths, s.Score)
}

// RecordPath records the use of a file (accepted completion or opened result).
func RecordPath(path string) {
	if s := frecency(); s != nil && path != "" {
		s.Record(path)
	}
}
