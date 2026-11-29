package world

import (
	"cmp"
	"math/rand/v2"
	"slices"
	"testing"
)

func randomChunkPositions(n int) []ChunkPos {
	r := rand.New(rand.NewPCG(1, 2))
	out := make([]ChunkPos, n)
	for i := range out {
		out[i] = ChunkPos{X: int32(r.IntN(200) - 100), Z: int32(r.IntN(200) - 100)}
	}
	return out
}

func TestSortChunkPositionsMatchesCompare(t *testing.T) {
	got := randomChunkPositions(5000)
	got = append(got, ChunkPos{X: -1 << 31, Z: 1<<31 - 1}, ChunkPos{X: 1<<31 - 1, Z: -1 << 31})
	want := slices.Clone(got)
	slices.SortFunc(want, func(a, b ChunkPos) int {
		return cmp.Or(cmp.Compare(a.X, b.X), cmp.Compare(a.Z, b.Z))
	})
	SortChunkPositions(got)
	if !slices.Equal(got, want) {
		t.Fatal("order differs from X, Z compare")
	}
}

func BenchmarkSortChunkPositions(b *testing.B) {
	src := randomChunkPositions(5000)
	buf := make([]ChunkPos, len(src))
	b.ReportAllocs()
	for b.Loop() {
		copy(buf, src)
		SortChunkPositions(buf)
	}
}
