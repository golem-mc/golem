package world

import (
	"maps"
	"slices"

	"github.com/golem-mc/golem/nbt"
)

func (w *World) TickEndGateways(beamInterval int64) [][3]int32 {
	return w.TickEndGatewaysIn(beamInterval, nil)
}

func (w *World) TickEndGatewaysIn(beamInterval int64, ticks func(ChunkPos) bool) [][3]int32 {
	// ticks takes w.mu itself, so it runs before the write lock: a nested RLock deadlocks behind a queued writer.
	var skipped []ChunkPos
	if ticks != nil {
		w.mu.RLock()
		for pos := range w.tickingChunks {
			if slices.ContainsFunc(w.chunks[pos].chunk.ticking, func(e tickingEntry) bool { return e.kind == tickingEndGateway }) {
				skipped = append(skipped, pos)
			}
		}
		w.mu.RUnlock()
		skipped = slices.DeleteFunc(skipped, ticks)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	var beams [][3]int32
	for pos := range w.tickingChunks {
		if slices.Contains(skipped, pos) {
			continue
		}
		loaded := w.chunks[pos]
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
