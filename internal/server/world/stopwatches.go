package world

import (
	"errors"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/golem-mc/golem/nbt"
)

const stopwatchesFile = "data/minecraft/stopwatches.dat"

var stopwatchEpoch = time.Now()

func stopwatchMillis() int64 { return time.Since(stopwatchEpoch).Milliseconds() }

type stopwatchState struct {
	startedAt int64
	elapsed   int64
}

func (s stopwatchState) elapsedMilliseconds(now int64) int64 {
	return s.elapsed + now - s.startedAt
}

type Stopwatches struct {
	root string

	mu      sync.Mutex
	entries map[string]stopwatchState
	dirty   bool
}

func NewStopwatches(root string) *Stopwatches {
	s := &Stopwatches{root: root, entries: map[string]stopwatchState{}}
	s.load()
	return s
}

func (s *Stopwatches) Create(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entries[id]; ok {
		return false
	}
	s.entries[id] = stopwatchState{startedAt: stopwatchMillis()}
	s.dirty = true
	return true
}

func (s *Stopwatches) ElapsedSeconds(id string) (float64, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w, ok := s.entries[id]
	if !ok {
		return 0, false
	}
	return float64(w.elapsedMilliseconds(stopwatchMillis())) / 1000, true
}

func (s *Stopwatches) Restart(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entries[id]; !ok {
		return false
	}
	s.entries[id] = stopwatchState{startedAt: stopwatchMillis()}
	s.dirty = true
	return true
}

func (s *Stopwatches) Remove(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.entries[id]; !ok {
		return false
	}
	delete(s.entries, id)
	s.dirty = true
	return true
}

func (s *Stopwatches) IDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.entries))
	for id := range s.entries {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (s *Stopwatches) Save() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.dirty && len(s.entries) == 0 {
		return
	}
	now := stopwatchMillis()
	stored := make(nbt.Compound, len(s.entries))
	for id, w := range s.entries {
		stored[id] = nbt.Long(w.elapsedMilliseconds(now))
	}
	if err := writeSavedData(s.root, stopwatchesFile, nbt.Compound{"stopwatches": stored}); err != nil {
		slog.Error("could not save the stopwatches", "error", err)
		return
	}
	s.dirty = false
}

// load seeds each entry with its saved elapsed time, running from now. No lock:
func (s *Stopwatches) load() {
	data, err := readSavedData(s.root, stopwatchesFile)
	if errors.Is(err, errNoSavedData) {
		return
	} else if err != nil {
		slog.Warn("could not read stopwatches.dat, using none", "error", err)
		return
	}
	stored, ok := nbt.Get[nbt.Compound](data, "stopwatches")
	if !ok {
		return
	}
	now := stopwatchMillis()
	for id, tag := range stored {
		ms, ok := nbt.LongValue(tag)
		if !ok {
			continue
		}
		s.entries[id] = stopwatchState{startedAt: now, elapsed: ms}
	}
}
