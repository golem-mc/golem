package server

import (
	"fmt"
	"testing"

	"github.com/golem-mc/golem/internal/server/advancement"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

// autoSaveBenchPlayers is how many players with statistics and advancements
// BenchmarkAutoSaveSnapshotPlayers adds beside the tracker server's eight.
const autoSaveBenchPlayers = 100

// BenchmarkAutoSaveSnapshotPlayers times the tick's share of an auto-save
// with 108 players online; the files written beside the tick are untimed.
func BenchmarkAutoSaveSnapshotPlayers(b *testing.B) {
	s, _ := newTrackerBenchServer(b)
	dim := s.allDims()[0]
	s.mu.Lock()
	for i := range autoSaveBenchPlayers {
		p := &player.Player{UUID: uuid.New(), Name: fmt.Sprintf("p%d", i), EntityID: s.nextEntity()}
		c := &client{srv: s, player: p}
		c.dim.Store(dim)
		c.stats.Store(player.NewStats())
		c.advancements.Store(advancement.NewProgress(advancement.Current()))
		s.assignPlayerSlot(c)
		s.clients[p.UUID] = c
	}
	s.mu.Unlock()
	b.ResetTimer()
	for b.Loop() {
		s.savingMu.Lock()
		flush := s.autoSaveSnapshot(false)
		b.StopTimer()
		flush()
		s.savingMu.Unlock()
		b.StartTimer()
	}
}

// BenchmarkSaveAllDirty times the tick's share of a plain /save-all over the
// 441 chunks around the origin, each changed since the last save; the writes
// beside the tick are untimed.
func BenchmarkSaveAllDirty(b *testing.B) {
	s, w := newCommandBenchServer(b, 0)
	const radius int32 = 10
	for x := -radius; x <= radius; x++ {
		for z := -radius; z <= radius; z++ {
			w.Acquire(world.ChunkPos{X: x, Z: z})
		}
	}
	w.FlushLighting()
	b.ResetTimer()
	for i := 0; b.Loop(); i++ {
		b.StopTimer()
		state := registry.BlockStone.DefaultState()
		if i%2 == 1 {
			state = registry.BlockDirt.DefaultState() // a different block each time, so the chunk is dirty
		}
		for x := -radius; x <= radius; x++ {
			for z := -radius; z <= radius; z++ {
				w.SetBlock(x*16, world.GroundLevel+5, z*16, state)
			}
		}
		b.StartTimer()
		s.SaveAll(false)
		b.StopTimer()
		s.bgSave.Wait()
		b.StartTimer()
	}
}
