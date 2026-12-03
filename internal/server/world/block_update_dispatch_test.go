package world

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

func TestPhysicsShapeUpdateFollowsCampfireTagReload(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackTags(nil) })
	withoutCampfires := registry.PackTags{"minecraft:block": {
		"minecraft:campfires": {Replace: true},
	}}
	registry.ApplyPackTags(withoutCampfires)

	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { _ = w.Close() })
	w.Acquire(ChunkPos{})
	w.SetBlock(8, 79, 8, registry.BlockHayBlock.DefaultState())
	w.SetBlock(8, 80, 8, registry.BlockCampfire.DefaultState())
	p := NewPhysics(w)

	p.ShapeUpdateNeighbors(8, 79, 8)
	if registry.StateBool(w.BlockAt(8, 80, 8), registry.PropSignalFire) {
		t.Fatal("campfire signalled while absent from the campfires tag")
	}

	registry.ApplyPackTags(nil)
	p.ShapeUpdateNeighbors(8, 79, 8)
	if !registry.StateBool(w.BlockAt(8, 80, 8), registry.PropSignalFire) {
		t.Fatal("campfire did not signal after restoring the campfires tag")
	}

	registry.ApplyPackTags(withoutCampfires)
	w.SetBlock(8, 79, 8, registry.BlockStone.DefaultState())
	p.ShapeUpdateNeighbors(8, 79, 8)
	if !registry.StateBool(w.BlockAt(8, 80, 8), registry.PropSignalFire) {
		t.Fatal("shape update cleared the signal after removing the campfires tag")
	}
}

func TestPhysicsNeighborUpdateFollowsCoralTagReload(t *testing.T) {
	t.Cleanup(func() { registry.ApplyPackTags(nil) })
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { _ = w.Close() })
	w.Acquire(ChunkPos{})
	stone := registry.BlockStone.DefaultState()
	w.SetBlock(8, 80, 8, stone)
	w.SetBlock(8, 79, 8, stone)
	p := NewPhysics(w)
	check := func(want int) {
		t.Helper()
		p.NotifyNeighbours(8, 79, 8, stone)
		if got := len(p.BlockTicksIn(8, 80, 8, 8, 80, 8)); got != want {
			t.Fatalf("neighbour update booked %d block ticks for stone, want %d", got, want)
		}
	}

	check(0)
	registry.ApplyPackTags(registry.PackTags{"minecraft:block": {
		"minecraft:corals": {Entries: []registry.PackTagEntry{{ID: "minecraft:stone", Required: true}}},
	}})
	check(1)

	registry.ApplyPackTags(nil)
	p.ClearTicksIn(8, 80, 8, 8, 80, 8)
	check(0)
}
