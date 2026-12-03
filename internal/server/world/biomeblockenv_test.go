package world

import (
	"testing"

	"github.com/golem-mc/golem/registry"
)

func TestBiomeBlockEnvironment(t *testing.T) {
	registry.ApplyPackBiomeEnvAttributes(map[string]map[string]registry.EnvFloatEntry{
		"minecraft:plains": {
			"minecraft:gameplay/turtle_egg_hatch_chance": {Value: 1},
			"minecraft:gameplay/eyeblossom_open":         {Value: 1},
			"minecraft:gameplay/creaking_active":         {Value: 1},
		},
		"minecraft:desert": {
			"minecraft:gameplay/turtle_egg_hatch_chance": {Value: 0},
			"minecraft:gameplay/eyeblossom_open":         {Value: 0},
			"minecraft:gameplay/creaking_active":         {Value: 0},
		},
		"minecraft:forest": {
			"minecraft:gameplay/eyeblossom_open": {Value: -1},
		},
	})
	t.Cleanup(func() { registry.ApplyPackBiomeEnvAttributes(nil) })
	w := newTestWorld(t, NewFlatGenerator())
	t.Cleanup(func() { _ = w.Close() })
	w.setEnvironment(registry.EnvDimension{})
	w.Acquire(ChunkPos{})
	p := NewPhysics(w)

	const y = GroundLevel
	egg := registry.BlockTurtleEgg.DefaultState()
	cracked, _ := registry.WithInt(egg, registry.PropHatch, 1)
	closed, open := registry.BlockClosedEyeblossom.DefaultState(), registry.BlockOpenEyeblossom.DefaultState()
	pottedClosed, pottedOpen := registry.BlockPottedClosedEyeblossom.DefaultState(), registry.BlockPottedOpenEyeblossom.DefaultState()
	uprooted := registry.BlockCreakingHeart.DefaultState()
	awake, _ := registry.WithProp(uprooted, registry.PropCreakingHeartState, "awake")
	dormant, _ := registry.WithProp(uprooted, registry.PropCreakingHeartState, "dormant")
	log := registry.BlockPaleOakLog.DefaultState()
	check := func(x, y, z int32, want uint16) {
		t.Helper()
		if got := w.BlockAt(x, y, z); got != want {
			t.Errorf("block at (%d, %d, %d) = %s, want %s", x, y, z, stateString(got), stateString(want))
		}
	}
	visit := func(x, z int32) {
		var changes []BlockChange
		p.randomVisit(x, y, z, w.BlockAt(x, y, z), &changes, nil)
	}
	fill := func(x int32, biome registry.Biome) {
		t.Helper()
		x &^= 3
		if _, _, ok := w.FillBiomes(BiomeBox{MinX: x, MaxX: x, MinY: y, MaxY: y, MinZ: 0, MaxZ: 12}, int32(biome), nil); !ok {
			t.Fatal("biome plot is outside the loaded chunk")
		}
	}

	plots := []struct {
		x                             int32
		biome                         registry.Biome
		egg, flower, pot, heart, from uint16
	}{
		{3, registry.BiomePlains, cracked, open, pottedOpen, awake, dormant},
		{4, registry.BiomeDesert, egg, closed, pottedClosed, dormant, awake},
	}
	eyeblossomBed(t, w, p, 2, y, 5)
	setBlock(t, w, p, 2, y, 5, closed)
	for _, plot := range plots {
		x := plot.x
		fill(x, plot.biome)
		setBlock(t, w, p, x, y-1, 1, registry.BlockSand.DefaultState())
		setBlock(t, w, p, x, y, 1, egg)
		eyeblossomBed(t, w, p, x, y, 5)
		setBlock(t, w, p, x, y, 5, closed)
		setBlock(t, w, p, x, y, 9, pottedClosed)
		setBlock(t, w, p, x, y+1, 13, log)
		setBlock(t, w, p, x, y, 13, uprooted)
		setBlock(t, w, p, x, y-1, 13, log)
		if got := CreakingHeartPlacedState(w, uprooted, x, y, 13); got != plot.heart {
			t.Errorf("%s on placement: heart = %s, want %s", plot.biome.Name(), stateString(got), stateString(plot.heart))
		}
		if got, changed := CreakingHeartNextState(w, plot.from, x, y, 13, false); !changed || got != plot.heart {
			t.Errorf("%s on block entity tick: heart = %s, changed = %v, want %s", plot.biome.Name(), stateString(got), changed, stateString(plot.heart))
		}
	}
	for _, plot := range plots {
		for _, z := range []int32{1, 5, 9} {
			visit(plot.x, z)
		}
		check(plot.x, y, 1, plot.egg)
		check(plot.x, y, 5, plot.flower)
		check(plot.x, y, 9, plot.pot)
	}
	// The opening flower books both closed neighbours, across the biome border.
	for _, x := range []int32{2, 4} {
		if _, booked := bookedEyeblossom(p, x, y, 5); !booked {
			t.Errorf("no eyeblossom visit booked at x=%d", x)
		}
	}
	for tick := int64(1); tick <= 10; tick++ {
		p.Tick(tick)
	}
	check(2, y, 5, open)
	check(4, y, 5, closed)
	for _, plot := range plots {
		check(plot.x, y, 13, plot.heart)
	}

	fill(8, registry.BiomeForest)
	for _, flower := range []struct {
		z     int32
		state uint16
	}{
		{4, closed}, {5, open}, {8, pottedClosed}, {9, pottedOpen},
	} {
		if isEyeblossom(flower.state) {
			eyeblossomBed(t, w, p, 8, y, flower.z)
		}
		setBlock(t, w, p, 8, y, flower.z, flower.state)
		visit(8, flower.z)
		check(8, y, flower.z, flower.state)
	}
}
