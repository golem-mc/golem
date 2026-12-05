package server

import (
	"slices"
	"sync"
	"testing"

	"github.com/golem-mc/golem/internal/server/world"
)

func TestSortedLoadedPositionsFollowsLoadsAndUnloads(t *testing.T) {
	w, err := world.NewWorld(t.TempDir(), world.NewFlatGenerator())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	dim := &dimension{w: w}
	at := func(x, z int32) world.ChunkPos { return world.ChunkPos{X: x, Z: z} }
	load := func(ps ...world.ChunkPos) {
		for _, p := range ps {
			w.Acquire(p)
		}
	}
	unload := func(ps ...world.ChunkPos) {
		var done sync.WaitGroup
		for _, p := range ps {
			w.ReleaseWait(p, &done)
		}
		done.Wait()
	}
	var many []world.ChunkPos
	for i := range int32(100) {
		many = append(many, at(i%10-5, i/10-5))
	}
	steps := []struct {
		name string
		do   func()
	}{
		{"first build", func() { load(at(0, 0), at(3, -2), at(-4, 5)) }},
		{"one in", func() { load(at(1, 1)) }},
		{"one out", func() { unload(at(3, -2)) }},
		{"out and back in", func() { unload(at(0, 0)); load(at(0, 0)) }},
		{"in and out", func() { load(at(9, 9)); unload(at(9, 9)) }},
		{"past the log bound", func() { load(many...) }},
		{"bulk unload", func() { unload(many[:60]...) }},
	}
	for _, s := range steps {
		s.do()
		got := slices.Clone(dim.sortedLoadedPositions())
		want := w.AppendLoadedChunkPositions(nil)
		world.SortChunkPositions(want)
		if !slices.Equal(got, want) {
			t.Fatalf("%s: got %v, want %v", s.name, got, want)
		}
	}
}

func BenchmarkSortedLoadedPositions(b *testing.B) {
	w, err := world.NewWorld(b.TempDir(), world.NewFlatGenerator())
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = w.Close() })
	dim := &dimension{w: w}
	for i := range int32(5000) {
		w.Acquire(world.ChunkPos{X: i % 71, Z: i / 71})
	}
	dim.sortedLoadedPositions()
	b.ResetTimer()
	for i := range b.N {
		p := world.ChunkPos{X: 100 + int32(i%4), Z: 100}
		w.Acquire(p)
		dim.sortedLoadedPositions()
		var done sync.WaitGroup
		w.ReleaseWait(p, &done)
		done.Wait()
		dim.sortedLoadedPositions()
	}
}
