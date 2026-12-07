package world

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

// startsIn counts the structure starts of g in the chunks around the origin.
func startsIn(g Generator) (n int) {
	og, ok := g.(*OverworldGenerator)
	if !ok {
		return 0
	}
	for x := int32(-24); x < 24; x++ {
		for z := int32(-24); z < 24; z++ {
			n += len(og.structureStartsIn(x, z))
		}
	}
	return n
}

func TestPluginFlatNoStructures(t *testing.T) {
	shape := overworldShapeForTest(t)
	with, err := NewPluginOverworldGenerator(PluginGenSpec{Type: "flat"}, shape, 7)
	if err != nil {
		t.Fatal(err)
	}
	if startsIn(with) == 0 {
		t.Fatal("the default flat world grew no structure start near the origin")
	}
	without, err := NewPluginOverworldGenerator(PluginGenSpec{Type: "flat", NoStructures: true}, shape, 7)
	if err != nil {
		t.Fatal(err)
	}
	if n := startsIn(without); n != 0 {
		t.Fatalf("NoStructures left %d starts", n)
	}
}

func TestPluginGeneratorSpecErrors(t *testing.T) {
	shape := overworldShapeForTest(t)
	for _, spec := range []PluginGenSpec{
		{Type: "flat", Settings: "not json"},
		{Type: "flat", Settings: `{"biome":"minecraft:plains"}`},
		{Settings: `{"layers":[]}`},
		{Type: "bogus"},
		{Biome: "minecraft:nope"},
		{Biome: "minecraft:nether_wastes"},
	} {
		if _, err := NewPluginOverworldGenerator(spec, shape, 1); err == nil {
			t.Errorf("%+v was accepted", spec)
		}
	}
}

func TestPluginSingleBiome(t *testing.T) {
	for _, tc := range []struct {
		spec  PluginGenSpec
		index terrain.OverworldBiome
	}{
		{PluginGenSpec{Type: "normal", Biome: "minecraft:desert"}, terrain.OverworldDesert},
		{PluginGenSpec{Type: "flat", Settings: `{"biome":"minecraft:desert","features":true,"layers":[]}`}, 0},
	} {
		t.Run(tc.spec.Type, func(t *testing.T) {
			gen, err := NewPluginOverworldGenerator(tc.spec, overworldShapeForTest(t), 3)
			if err != nil {
				t.Fatal(err)
			}
			g := gen.(*OverworldGenerator)
			if b, ok := g.fixedBiome(); !ok || b != registry.BiomeDesert {
				t.Fatalf("fixed biome = %v %v, want desert", b, ok)
			}
			cells := g.biomeCellsOf(0, 0)
			if cells != g.biomeCellsOf(1000, -1000) {
				t.Fatal("distant chunks have separate fixed biome grids")
			}
			if want := uint64(1) << tc.index; cells.mask != want {
				t.Fatalf("mask = %#x, want %#x", cells.mask, want)
			}
			for x := range cells.grid {
				for y := range cells.grid[x] {
					for z, b := range cells.grid[x][y] {
						if b != tc.index {
							t.Fatalf("grid[%d][%d][%d] = %d, want %d", x, y, z, b, tc.index)
						}
					}
				}
			}
			if b := registry.Biome(g.biomeIDs[tc.index]); b != registry.BiomeDesert {
				t.Fatalf("terrain biome %d maps to %v, want desert", tc.index, b)
			}
		})
	}
}

func overworldShapeForTest(t *testing.T) DimensionShape {
	t.Helper()
	shape, err := ShapeOfType(DimensionType, nil)
	if err != nil {
		t.Fatal(err)
	}
	return shape
}

func TestPluginLargeBiomesAndAmplified(t *testing.T) {
	shape := overworldShapeForTest(t)
	for typ, want := range map[string]overworldPreset{"large_biomes": presetLargeBiomes, "amplified": presetAmplified} {
		g, err := NewPluginOverworldGenerator(PluginGenSpec{Type: typ}, shape, 7)
		if err != nil {
			t.Fatalf("%s: %v", typ, err)
		}
		og, ok := g.(*OverworldGenerator)
		if !ok {
			t.Fatalf("%s: generator is %T", typ, g)
		}
		if og.preset != want {
			t.Errorf("%s: preset = %v, want %v", typ, og.preset, want)
		}
	}
}
