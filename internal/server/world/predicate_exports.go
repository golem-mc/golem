package world

import (
	"errors"
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
)

func DirIndex(face string) int { return dirIndex(face) }

func FluidName(state uint16) string { return fluidName(state) }

func PlacementSurvives(w BlockReader, state uint16, x, y, z int32) bool {
	return placementSurvives(w, state, x, y, z)
}

// Safe for concurrent use.
type StateProviderPicker func(w *World, x, y, z int32) uint16

func NewStateProviderPicker(raw any, seed int64) (pick StateProviderPicker, err error) {
	defer func() {
		if r := recover(); r != nil {
			if msg, ok := r.(unported); ok {
				err = errors.New(string(msg))
				return
			}
			panic(r)
		}
	}()
	provider := compileState(raw)
	region := &decorRegion{rng: levelgen.NewWorldgenRandom(seed)}
	var mu sync.Mutex
	return func(w *World, x, y, z int32) uint16 {
		mu.Lock()
		defer mu.Unlock()
		region.live, region.minY, region.height = w, w.MinY(), w.Height()
		return provider(region, [3]int32{x, y, z})
	}, nil
}

func FindSpawnCalls() int64 { return findSpawnCalls.Load() }
