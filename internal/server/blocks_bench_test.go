package server

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

func BenchmarkTellSectionBlocks(b *testing.B) {
	w, err := world.NewWorld(b.TempDir(), world.NewFlatGenerator())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		if err := w.Close(); err != nil {
			b.Error(err)
		}
	})
	for x := range int32(2) {
		for z := range int32(2) {
			pos := world.ChunkPos{X: x, Z: z}
			w.Acquire(pos)
			b.Cleanup(func() { w.Release(pos) })
		}
	}
	w.FlushLighting()
	s := new(Server)
	changes := sectionBlockBenchChanges()

	b.ReportAllocs()
	for b.Loop() {
		s.tellSectionBlocks(w, changes)
	}
}

func BenchmarkUntrackedSectionChanges(b *testing.B) {
	s, w := newBlockBenchServer(b, 0)
	for x := range int32(2) {
		for z := range int32(2) {
			pos := world.ChunkPos{X: x, Z: z}
			w.Acquire(pos)
			b.Cleanup(func() { w.Release(pos) })
		}
	}
	w.FlushLighting()
	addDistantBlockBenchPlayer(b, s, w)
	changes := sectionBlockBenchChanges()

	b.ReportAllocs()
	for b.Loop() {
		s.tellSectionBlocks(w, changes)
	}
}

func BenchmarkFlushMarkedSections(b *testing.B) {
	for _, name := range []string{"unwatched", "watched"} {
		b.Run(name, func(b *testing.B) {
			s, w := newBlockBenchServer(b, 1)
			if name == "watched" {
				addBlockBenchPlayers(b, s, w, 1, 0, 1)
			} else {
				addDistantBlockBenchPlayer(b, s, w)
			}
			changes := sectionBlockBenchChanges()
			for _, ch := range changes {
				w.SetBlock(ch.X, ch.Y, ch.Z, ch.State)
			}
			w.FlushLighting()

			b.ReportAllocs()
			for b.Loop() {
				w.MarkBlocksChanged(changes)
				s.flushBlockChanges(w)
			}
		})
	}
}

func addDistantBlockBenchPlayer(b *testing.B, s *Server, w *world.World) {
	addBlockBenchPlayers(b, s, w, 1, 0, 0)
	pos := world.ChunkPos{X: 50}
	for _, c := range s.clients {
		c.sentView = newChunkSet(pos, 1)
		c.sentView.add(pos)
	}
}

func sectionBlockBenchChanges() []world.BlockChange {
	states := [2]uint16{registry.BlockStone.DefaultState(), registry.BlockRedstoneWire.DefaultState()}
	changes := make([]world.BlockChange, 256)
	for i := range changes {
		section, cell := int32(i%8), int32(i/8)
		changes[i] = world.BlockChange{
			X:     (section&1)*16 + cell%16,
			Y:     64 + (section>>2)*16,
			Z:     ((section>>1)&1)*16 + cell/16,
			State: states[cell%2],
		}
	}

	return changes
}
