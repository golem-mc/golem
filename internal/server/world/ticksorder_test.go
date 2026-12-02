package world

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

// TestLoadedTicksDrainInPerChunkSubTickOrder checks loaded ticks of two chunks
// interleave by their index - size order, keep draining the active chunk on
// ties, and run ahead of a tick booked after the load in both load orders.
// vanilla: LevelChunkTicks.unpack, LevelTicks.drainFromCurrentContainer
func TestLoadedTicksDrainInPerChunkSubTickOrder(t *testing.T) {
	water := fluidTypeNamed("minecraft:water")
	chunk := func(cx int32, xs ...int32) []loadedTick {
		var list []savedTick
		for _, x := range xs {
			list = append(list, savedTick{id: "minecraft:water", x: x, y: GroundLevel, z: 0, delay: 3})
		}
		root := nbt.Compound{"fluid_ticks": encodeSavedTicks(list)}
		var out []loadedTick
		for _, s := range decodeSavedTicks(root, "fluid_ticks", ChunkPos{X: cx}) {
			out = append(out, loadedTick{savedTick: s, fluid: true})
		}
		return out
	}
	want := []int32{1, 2, 3, 17, 5}
	for _, tc := range []struct {
		name   string
		loaded []loadedTick
	}{
		{"chunk 1 first", append(chunk(1, 17), chunk(0, 1, 2, 3)...)},
		{"chunk 0 first", append(chunk(0, 1, 2, 3), chunk(1, 17)...)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := newTestWorld(t, NewFlatGenerator())
			t.Cleanup(func() { w.Close() })
			p := NewPhysics(w)
			p.mu.Lock()
			p.adoptTicks(tc.loaded, nil)
			p.insertTick(scheduledTick{pos: blockKey{5, GroundLevel, 5}, fluid: water, due: p.now + 3, priority: tickPriorityNormal})
			p.now = 3
			var order []int32
			var cur ChunkPos
			var hasCur bool
			for range len(want) {
				next := p.popDueTick(fluidTickKind, cur, hasCur)
				cur = next.chunkPos()
				hasCur = true
				order = append(order, next.pos.x)
			}
			p.mu.Unlock()
			if !slices.Equal(order, want) {
				t.Fatalf("drain order x = %v; want %v", order, want)
			}
		})
	}
}

func TestDueChunkHeadsComparePriorityBeforeDueTime(t *testing.T) {
	p := &Physics{now: 3}
	first := scheduledTick{pos: blockKey{1, 0, 0}, fluid: lavaFluidType, due: 1, seq: -2}
	second := scheduledTick{pos: blockKey{2, 0, 0}, fluid: lavaFluidType, due: 2, priority: tickPriorityHigh, seq: -1}
	other := scheduledTick{pos: blockKey{17, 0, 0}, fluid: lavaFluidType, due: 3, priority: tickPriorityHigh, seq: -1}
	for _, tick := range []scheduledTick{first, second, other} {
		p.pushTick(tick)
	}
	var cur ChunkPos
	for i, want := range []scheduledTick{other, first, second} {
		got := p.popDueTick(fluidTickKind, cur, i != 0)
		if got != want {
			t.Fatalf("visit %d = %+v, want %+v", i, got, want)
		}
		cur = got.chunkPos()
	}
}

// TestLoadedBlockPassPrecedesFluidPass checks that a saved block tick drains
// ahead of saved fluid ticks even when the fluid list is longer and gives
// smaller negative sub-tick orders.
// vanilla: ServerLevel.tick
func TestLoadedBlockPassPrecedesFluidPass(t *testing.T) {
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { w.Close() })
	p := NewPhysics(w)
	blocks := decodeSavedTicks(nbt.Compound{
		"block_ticks": encodeSavedTicks([]savedTick{
			{id: "minecraft:observer", x: 1, y: GroundLevel, z: 0, delay: 1},
		}),
	}, "block_ticks", ChunkPos{})
	fluids := decodeSavedTicks(nbt.Compound{
		"fluid_ticks": encodeSavedTicks([]savedTick{
			{id: "minecraft:water", x: 2, y: GroundLevel, z: 0, delay: 1},
			{id: "minecraft:water", x: 3, y: GroundLevel, z: 0, delay: 1},
		}),
	}, "fluid_ticks", ChunkPos{})
	var loaded []loadedTick
	for _, s := range blocks {
		loaded = append(loaded, loadedTick{savedTick: s})
	}
	for _, s := range fluids {
		loaded = append(loaded, loadedTick{savedTick: s, fluid: true})
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.adoptTicks(loaded, nil)
	p.now = 1
	for visit := range p.dueVisits {
		if visit.kind() != blockTickKind {
			t.Fatalf("first visit = %+v, want a block tick", visit)
		}
		return
	}
	t.Fatal("no scheduled visit ran")
}

// TestDecodeSavedTicksFiltersBeforeNumbering checks that out-of-chunk entries
// are dropped before assigning index - size for both saved tick lists.
// vanilla: SerializableChunkData.parse, SavedTick.codec, LevelChunkTicks.unpack
func TestDecodeSavedTicksFiltersBeforeNumbering(t *testing.T) {
	for _, key := range []string{"block_ticks", "fluid_ticks"} {
		t.Run(key, func(t *testing.T) {
			id := "minecraft:observer"
			if key == "fluid_ticks" {
				id = "minecraft:water"
			}
			root := nbt.Compound{
				key: encodeSavedTicks([]savedTick{
					{id: id, x: 1, y: GroundLevel, z: 0, delay: 2},
					{id: id, x: 17, y: GroundLevel, z: 0, delay: 2},
				}),
			}
			got := decodeSavedTicks(root, key, ChunkPos{X: 0, Z: 0})
			if len(got) != 1 || got[0].x != 1 || got[0].seq != -1 {
				t.Fatalf("decodeSavedTicks(%s) = %+v; want single entry at x=1 with seq=-1", key, got)
			}
		})
	}
}

// TestCopiedLoadedTicksGetFreshPositiveSeq checks that ScheduleBlockTicks
// allocates fresh positive sequences rather than reusing negative loaded ones.
// vanilla: LevelTicks.copyAreaFrom
func TestCopiedLoadedTicksGetFreshPositiveSeq(t *testing.T) {
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { w.Close() })
	p := NewPhysics(w)
	loaded := []loadedTick{
		{id: "minecraft:observer", x: 1, y: GroundLevel, z: 0, delay: 2, seq: -2},
		{id: "minecraft:dirt_path", x: 2, y: GroundLevel, z: 0, delay: 2, seq: -1},
	}
	p.mu.Lock()
	p.adoptTicks(loaded, nil)
	p.mu.Unlock()

	copied := p.BlockTicksIn(0, GroundLevel, 0, 15, GroundLevel, 15)
	if len(copied) != 2 {
		t.Fatalf("BlockTicksIn = %d entries, want 2", len(copied))
	}
	p.ScheduleBlockTicks(copied, 0, 0, 2)

	p.mu.Lock()
	defer p.mu.Unlock()
	for _, tk := range p.queues[blockTickKind] {
		if tk.pos.z == 2 && tk.seq <= 0 {
			t.Errorf("copied tick %+v kept non-positive seq %d", tk, tk.seq)
		}
	}
	if _, ok := p.finalizeSeq[blockKey{3, GroundLevel, 0}]; ok {
		t.Fatal("unexpected finalizeSeq entry")
	}
	// Piston finalize adoption must allocate a positive sequence usable by cancel.
	p.insertTick(scheduledTick{
		pos: blockKey{3, GroundLevel, 0}, block: registry.BlockMovingPiston,
		due: p.now + 2, priority: tickPriorityFinalize, seq: -5,
	})
	finSeq := p.finalizeSeq[blockKey{3, GroundLevel, 0}]
	if finSeq <= 0 {
		t.Fatalf("finalizeSeq = %d, want positive", finSeq)
	}
	p.cancelPistonFinalize(3, GroundLevel, 0)
	if _, ok := p.cancelled[finSeq]; !ok {
		t.Fatalf("cancelPistonFinalize did not mark seq %d cancelled", finSeq)
	}
}
