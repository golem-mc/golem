package world

import (
	"slices"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type DebugBox struct {
	MinX, MinY, MinZ int32
	MaxX, MaxY, MaxZ int32
}

type DebugStructurePiece struct {
	Box     DebugBox
	IsStart bool
}

type DebugStructure struct {
	Box    DebugBox
	Pieces []DebugStructurePiece
}

type DebugPOI struct {
	X, Y, Z int32
	Type    string
}

func (p *Physics) SetDebugNeighborListener(fn func(x, y, z int32)) {
	if fn == nil {
		p.debugNeighbor.Store(nil)
		return
	}
	p.debugNeighbor.Store(&fn)
}

func (p *Physics) SetDebugWireListener(fn func(x, y, z int32, orientation int32)) {
	if fn == nil {
		p.debugWire.Store(nil)
		return
	}
	p.debugWire.Store(&fn)
}

func (w *World) ChunkDebugStructures(pos ChunkPos) []DebugStructure {
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.loadedAt(pos)
	if !ok {
		return nil
	}
	structures, _ := nbt.Get[nbt.Compound](loaded.chunk.carriedRoot, "structures")
	starts, _ := nbt.Get[nbt.Compound](structures, "starts")
	if len(starts) == 0 {
		return nil
	}
	keys := make([]string, 0, len(starts))
	for id := range starts {
		keys = append(keys, id)
	}
	slices.Sort(keys)
	var out []DebugStructure
	for _, id := range keys {
		start, ok := nbt.CompoundView(starts[id])
		if !ok {
			continue
		}
		if cx, _ := nbt.IntField(start, "ChunkX"); cx != pos.X {
			continue
		}
		if cz, _ := nbt.IntField(start, "ChunkZ"); cz != pos.Z {
			continue
		}
		children, ok := nbt.Get[nbt.List](start, "Children")
		if !ok || len(children.Items) == 0 {
			continue
		}
		var pieces []DebugStructurePiece
		var union DebugBox
		for i, item := range children.Items {
			child, ok := nbt.CompoundView(item)
			if !ok {
				continue
			}
			bb, ok := nbt.Get[nbt.IntArray](child, "BB")
			if !ok || len(bb) < 6 {
				continue
			}
			box := DebugBox{bb[0], bb[1], bb[2], bb[3], bb[4], bb[5]}
			if len(pieces) == 0 {
				union = box
			} else {
				union.MinX = min(union.MinX, box.MinX)
				union.MinY = min(union.MinY, box.MinY)
				union.MinZ = min(union.MinZ, box.MinZ)
				union.MaxX = max(union.MaxX, box.MaxX)
				union.MaxY = max(union.MaxY, box.MaxY)
				union.MaxZ = max(union.MaxZ, box.MaxZ)
			}
			pieces = append(pieces, DebugStructurePiece{Box: box, IsStart: i == 0})
		}
		if len(pieces) > 0 {
			out = append(out, DebugStructure{Box: union, Pieces: pieces})
		}
	}
	return out
}

func (w *World) ChunkPOIs(pos ChunkPos) []DebugPOI {
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.loadedAt(pos)
	if !ok {
		return nil
	}
	c := loaded.chunk
	baseX, baseZ := pos.X<<4, pos.Z<<4
	var out []DebugPOI
	for secIdx := range c.sections {
		sec := &c.sections[secIdx]
		if sec.pois == 0 {
			continue
		}
		baseY := worldMinY + int32(secIdx)*16
		for ly := range int32(16) {
			for lz := range int32(16) {
				for lx := range int32(16) {
					state := sec.at(blockIndex(lx, ly, lz))
					if typ := registry.POITypeOf(state); typ != "" {
						out = append(out, DebugPOI{
							X:    baseX + lx,
							Y:    baseY + ly,
							Z:    baseZ + lz,
							Type: typ,
						})
					}
				}
			}
		}
	}
	return out
}
