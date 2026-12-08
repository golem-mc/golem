package entity

import (
	"iter"
	"maps"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/google/uuid"
)

type Filing struct {
	ix    filer
	chunk world.ChunkPos
	slot  int32
	id    uuid.UUID
}

type filer interface {
	refile(f *Filing, to world.ChunkPos)
	remove(f *Filing)
}

func (f *Filing) Refile(to world.ChunkPos) {
	if f.ix != nil && f.chunk != to {
		f.ix.refile(f, to)
	}
}

// Unfile a body before changing its world: detach reads the current world.
func (f *Filing) Unfile() {
	if f.ix != nil {
		f.ix.remove(f)
	}
}

type Place struct {
	X, Y, Z float64
	Filing
}

// Move filed bodies through SetPos so they stay in the right chunk.
func (p *Place) SetPos(x, y, z float64) {
	p.X, p.Y, p.Z = x, y, z
	p.Refile(ChunkAt(x, z))
}

func (p *Place) InChunk(pos world.ChunkPos) bool { return ChunkAt(p.X, p.Z) == pos }

func ChunkAt(x, z float64) world.ChunkPos {
	return world.ChunkPos{X: world.ChunkOf(x), Z: world.ChunkOf(z)}
}

type ChunkIndex[T any] struct {
	count       atomic.Int64
	cells       map[world.ChunkPos][]chunkEntry[T]
	byID        map[uuid.UUID]*Filing
	regions     map[world.ChunkPos]int
	worldOf     func(T) *world.World
	worldChunks map[worldChunk]int
}

type worldChunk struct {
	w   *world.World
	pos world.ChunkPos
}

func NewRegionalChunkIndex[T any]() ChunkIndex[T] {
	return ChunkIndex[T]{regions: make(map[world.ChunkPos]int)}
}

const regionChunkShift = 5

func regionOf(pos world.ChunkPos) world.ChunkPos {
	return world.ChunkPos{X: pos.X >> regionChunkShift, Z: pos.Z >> regionChunkShift}
}

type chunkEntry[T any] struct {
	body T
	f    *Filing
}

func (ix *ChunkIndex[T]) Add(body T, f *Filing, pos world.ChunkPos, id uuid.UUID) {
	if f.ix != nil {
		if f.id == id && ix.Contains(f) {
			f.Refile(pos)
			return
		}
		f.Unfile()
	}
	ix.insert(body, f, pos, id)
}

func (ix *ChunkIndex[T]) AddInWorld(body T, f *Filing, pos world.ChunkPos, id uuid.UUID, worldOf func(T) *world.World) {
	if ix.worldOf == nil {
		ix.worldOf = worldOf
		ix.worldChunks = make(map[worldChunk]int)
	}
	ix.Add(body, f, pos, id)
}

func (ix *ChunkIndex[T]) Contains(f *Filing) bool {
	return f.ix == filer(ix) && ix.owns(f)
}

func (ix *ChunkIndex[T]) insert(body T, f *Filing, pos world.ChunkPos, id uuid.UUID) {
	if ix.cells == nil {
		ix.cells = make(map[world.ChunkPos][]chunkEntry[T])
		ix.byID = make(map[uuid.UUID]*Filing)
	}
	f.ix, f.id = ix, id
	ix.byID[id] = f
	ix.place(body, f, pos)
	ix.count.Add(1)
}

func (ix *ChunkIndex[T]) place(body T, f *Filing, pos world.ChunkPos) {
	cell := ix.cells[pos]
	if ix.worldOf != nil {
		ix.worldChunks[worldChunk{ix.worldOf(body), pos}]++
	}
	if ix.regions != nil && len(cell) == 0 {
		ix.regions[regionOf(pos)]++
	}
	f.chunk, f.slot = pos, int32(len(cell))
	ix.cells[pos] = append(cell, chunkEntry[T]{body, f})
}

func (ix *ChunkIndex[T]) owns(f *Filing) bool {
	cell := ix.cells[f.chunk]
	return f.slot >= 0 && int(f.slot) < len(cell) && cell[f.slot].f == f
}

func (ix *ChunkIndex[T]) refile(f *Filing, to world.ChunkPos) {
	if !ix.owns(f) {
		*f = Filing{}
		return
	}
	body := ix.detach(f)
	ix.place(body, f, to)
}

func (ix *ChunkIndex[T]) remove(f *Filing) {
	if !ix.owns(f) {
		*f = Filing{}
		return
	}
	if ix.byID[f.id] == f {
		delete(ix.byID, f.id)
	}
	ix.detach(f)
	ix.count.Add(-1)
	*f = Filing{}
}

func (ix *ChunkIndex[T]) detach(f *Filing) T {
	cell := ix.cells[f.chunk]
	body := cell[f.slot].body
	if ix.worldOf != nil {
		key := worldChunk{ix.worldOf(body), f.chunk}
		if n := ix.worldChunks[key]; n > 1 {
			ix.worldChunks[key] = n - 1
		} else {
			delete(ix.worldChunks, key)
		}
	}
	last := len(cell) - 1
	moved := cell[last]
	cell[f.slot] = moved
	moved.f.slot = f.slot
	cell[last] = chunkEntry[T]{}
	if last == 0 {
		delete(ix.cells, f.chunk)
		if ix.regions != nil {
			region := regionOf(f.chunk)
			if n := ix.regions[region]; n > 1 {
				ix.regions[region] = n - 1
			} else {
				delete(ix.regions, region)
			}
		}
	} else {
		ix.cells[f.chunk] = cell[:last]
	}
	return body
}

func (ix *ChunkIndex[T]) ByUUID(id uuid.UUID) (T, bool) {
	if f := ix.byID[id]; f != nil && ix.owns(f) {
		return ix.cells[f.chunk][f.slot].body, true
	}
	var zero T
	return zero, false
}

// Hold the bodies' lock through the iteration and leave the visited cell unchanged: a removal swaps the last entry into a visited slot.
func (ix *ChunkIndex[T]) In(pos world.ChunkPos) iter.Seq[T] {
	return func(yield func(T) bool) {
		ix.Visit(pos, yield)
	}
}

// Same obligations as In.
func (ix *ChunkIndex[T]) Visit(pos world.ChunkPos, yield func(T) bool) bool {
	for _, e := range ix.cells[pos] {
		if !yield(e.body) {
			return false
		}
	}
	return true
}

func (ix *ChunkIndex[T]) AnyBody(pred func(pos world.ChunkPos, body T) bool) bool {
	for pos, cell := range ix.cells {
		for _, e := range cell {
			if pred(pos, e.body) {
				return true
			}
		}
	}
	return false
}

func (ix *ChunkIndex[T]) AnyUnloaded() bool {
	for key := range ix.worldChunks {
		if !key.w.ChunkLoaded(key.pos) {
			return true
		}
	}
	return false
}

func (ix *ChunkIndex[T]) Occupied() iter.Seq[world.ChunkPos] {
	return maps.Keys(ix.cells)
}

func (ix *ChunkIndex[T]) ChunksIn(from, to world.ChunkPos) iter.Seq[world.ChunkPos] {
	return func(yield func(world.ChunkPos) bool) {
		first, last := regionOf(from), regionOf(to)
		for rx := first.X; rx <= last.X; rx++ {
			for rz := first.Z; rz <= last.Z; rz++ {
				if ix.regions != nil && ix.regions[world.ChunkPos{X: rx, Z: rz}] == 0 {
					continue
				}
				x0, x1 := max(from.X, rx<<regionChunkShift), min(to.X, ((rx+1)<<regionChunkShift)-1)
				z0, z1 := max(from.Z, rz<<regionChunkShift), min(to.Z, ((rz+1)<<regionChunkShift)-1)
				for x := x0; x <= x1; x++ {
					for z := z0; z <= z1; z++ {
						if !yield(world.ChunkPos{X: x, Z: z}) {
							return
						}
					}
				}
			}
		}
	}
}

func (ix *ChunkIndex[T]) Has(pos world.ChunkPos) bool { return len(ix.cells[pos]) != 0 }

func (ix *ChunkIndex[T]) Len() int { return int(ix.count.Load()) }

func (ix *ChunkIndex[T]) Holds(f *Filing, pos world.ChunkPos) bool {
	return f.ix == filer(ix) && f.chunk == pos && ix.owns(f)
}
