package world

import (
	"testing"

	"github.com/golem-mc/golem/nbt"
)

// TestLoadedTicksDrainInPerChunkSubTickOrder checks loaded ticks of two chunks
// interleave by their index - size order, ahead of a tick booked after the load.
// vanilla: LevelChunkTicks.unpack
func TestLoadedTicksDrainInPerChunkSubTickOrder(t *testing.T) {
	w, p, _ := newSavedWorldAround(t, 0, 1)
	t.Cleanup(func() { w.Close() })
	water := fluidTypeNamed("minecraft:water")
	chunk := func(xs ...int32) []loadedTick {
		var list []savedTick
		for _, x := range xs {
			list = append(list, savedTick{id: "minecraft:water", x: x, y: GroundLevel, z: 0, delay: 3})
		}
		root := nbt.Compound{"fluid_ticks": encodeSavedTicks(list)}
		var out []loadedTick
		for _, s := range decodeSavedTicks(root, "fluid_ticks") {
			out = append(out, loadedTick{savedTick: s, fluid: true})
		}
		return out
	}
	// Chunk (1,0) loads first with one tick (-1); chunk (0,0) has three (-3..-1).
	loaded := append(chunk(17), chunk(1, 2, 3)...)
	p.mu.Lock()
	p.adoptTicks(loaded, nil)
	p.insertTick(scheduledTick{pos: blockKey{5, GroundLevel, 5}, fluid: water, due: p.now + 3, priority: tickPriorityNormal})
	var order []int32
	for range 5 {
		order = append(order, p.popTick(fluidTickKind).pos.x)
	}
	p.mu.Unlock()
	if order[0] != 1 || order[1] != 2 || order[4] != 5 {
		t.Fatalf("drain order x = %v; want 1, 2, {3 and 17}, 5 last", order)
	}
}
