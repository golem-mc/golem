package world

import (
	"sync"
	"testing"
	"time"

	"github.com/golem-mc/golem/registry"
)

// glowstoneState is a block light source, lighting 15.
var glowstoneState = registry.BlockStates["minecraft:glowstone"]

// TestChunksLoadedTogetherLightAsOneByOne acquires a square of chunks from
// many goroutines at once, their joins racing each other's inserts, and
// holds the light equal to the same square acquired one by one.
func TestChunksLoadedTogetherLightAsOneByOne(t *testing.T) {
	t.Parallel()
	together := newTestWorld(t, testTerrain(11, false))
	alone := newTestWorld(t, testTerrain(11, false))
	var positions []ChunkPos
	for cx := int32(-3); cx <= 3; cx++ {
		for cz := int32(-3); cz <= 3; cz++ {
			positions = append(positions, ChunkPos{cx, cz})
		}
	}
	var wg sync.WaitGroup
	for _, pos := range positions {
		wg.Go(func() { together.Acquire(pos) })
		alone.Acquire(pos)
	}
	wg.Wait()
	compareLight(t, 11, together, alone, positions)
}

// TestAPanicInALightJoinReleasesTheWorldLock panics an insert's join under
// the read lock and under the write lock: either way a later SetBlock gets
// the world lock.
func TestAPanicInALightJoinReleasesTheWorldLock(t *testing.T) {
	t.Parallel()
	for _, under := range []string{"read", "write"} {
		t.Run(under, func(t *testing.T) {
			t.Parallel()
			w := newTestWorld(t, NewFlatGenerator())
			pos, east := ChunkPos{X: 0, Z: 0}, ChunkPos{X: 1, Z: 0}
			w.Acquire(east)
			loaded := w.chunks[east]
			real := loaded.chunk
			// The join reads the neighbour's chunk: stamping it under the read
			// lock, checking it is current under the write lock.
			breakJoin := func(ChunkPos) { loaded.chunk = nil }
			if under == "read" {
				breakJoin(pos)
			} else {
				w.joinComputed = breakJoin
			}
			c, motion, fresh := w.readyChunk(pos)
			func() {
				defer func() {
					if recover() == nil {
						t.Fatal("the broken join did not panic")
					}
				}()
				w.insertChunk(pos, c, motion, fresh)
			}()
			w.joinComputed = nil
			loaded.chunk = real

			set := make(chan struct{})
			go func() { w.SetBlock(20, 70, 3, stoneState); close(set) }()
			select {
			case <-set:
			case <-time.After(2 * time.Second):
				t.Fatalf("SetBlock after a join panicked under the %s lock blocked on the world lock", under)
			}
		})
	}
}
