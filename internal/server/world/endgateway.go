package world

import (
	"maps"

	"github.com/golem-mc/golem/nbt"
)

func (w *World) TickEndGateways(beamInterval int64) [][3]int32 {
	return w.TickEndGatewaysIn(beamInterval, w.AppendTickingChunks(nil))
}

// TickEndGatewaysIn ages the end gateways of the given chunks and returns those whose beam fires.
func (w *World) TickEndGatewaysIn(beamInterval int64, chunks []ChunkPos) [][3]int32 {
	if len(chunks) == 0 {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var beams [][3]int32
	for _, pos := range chunks {
		loaded, ok := w.chunks[pos]
		if !ok {
			continue
		}
		for _, e := range loaded.chunk.ticking {
			if e.kind != tickingEndGateway {
				continue
			}
			at, _ := nbt.CompoundView(loaded.chunk.carriedBlockEntities.Items[e.i])
			age, _ := nbt.LongValue(at["Age"])
			age++
			entry := maps.Clone(at)
			entry["Age"] = nbt.Long(age)
			loaded.chunk.carriedBlockEntities.Items[e.i] = entry
			loaded.chunk.entityGen++
			loaded.markDirty()
			if age%beamInterval == 0 {
				beams = append(beams, [3]int32{e.x, e.y, e.z})
			}
		}
	}
	return beams
}
