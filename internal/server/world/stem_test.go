package world

import (
	"slices"
	"testing"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func TestShapeOfTypeEnderDragonFight(t *testing.T) {
	t.Parallel()
	endShape, err := ShapeOfType(EndType, nil)
	if err != nil || !endShape.dragonFight {
		t.Fatalf("EndType shape = %+v, err = %v, want dragonFight true", endShape, err)
	}
	overShape, err := ShapeOfType(DimensionType, nil)
	if err != nil || overShape.dragonFight {
		t.Fatalf("DimensionType shape = %+v, err = %v, want dragonFight false", overShape, err)
	}
	for _, want := range []bool{false, true} {
		flag := nbt.Byte(0)
		if want {
			flag = 1
		}
		shape, err := ShapeOfType("test:custom_end", nbt.Compound{
			"min_y":                  nbt.Int(0),
			"height":                 nbt.Int(256),
			"logical_height":         nbt.Int(256),
			"has_skylight":           nbt.Byte(1),
			"has_ceiling":            nbt.Byte(0),
			"has_ender_dragon_fight": flag,
		})
		if err != nil {
			t.Fatalf("ShapeOfType(want=%v): %v", want, err)
		}
		if shape.dragonFight != want {
			t.Errorf("custom shape dragonFight = %v, want %v", shape.dragonFight, want)
		}
	}
}

func TestShapeOfTypeOverworldCaves(t *testing.T) {
	t.Parallel()
	shape, err := ShapeOfType("minecraft:overworld_caves", nil)
	if err != nil {
		t.Fatalf("ShapeOfType(overworld_caves): %v", err)
	}
	w := NewCustomDimensionWorld(t.TempDir(), "pk:caves", shape, NewFlatGenerator())
	t.Cleanup(func() { _ = w.Close() })
	if !w.HasCeiling() || !w.HasSkyLight() || w.CanHaveWeather() {
		t.Errorf("overworld_caves: ceiling=%v skyLight=%v canHaveWeather=%v, want true true false",
			w.HasCeiling(), w.HasSkyLight(), w.CanHaveWeather())
	}
}

func TestStemGeneratorNoiseAndBiomes(t *testing.T) {
	t.Parallel()
	overworldShape, err := ShapeOfType(DimensionType, nil)
	if err != nil {
		t.Fatal(err)
	}
	cavesShape, err := ShapeOfType("minecraft:overworld_caves", nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("caves", func(t *testing.T) {
		t.Parallel()
		gen := nbt.Compound{
			"type":         nbt.String("minecraft:noise"),
			"settings":     nbt.String("minecraft:caves"),
			"biome_source": nbt.Compound{"type": nbt.String("minecraft:fixed"), "biome": nbt.String("minecraft:plains")},
		}
		g, err := StemGenerator(gen, cavesShape, 1, false)
		if err != nil {
			t.Fatal(err)
		}
		og := g.(*OverworldGenerator)
		if og.SeaLevel() != 32 || og.minY() != -64 {
			t.Fatalf("caves seaLevel=%d minY=%d, want 32 -64", og.SeaLevel(), og.minY())
		}
		c := newChunk(0, 0)
		og.Generate(c)
		bedrock := registry.BlockBedrock.DefaultState()
		air := registry.BlockAir.DefaultState()
		if got := c.BlockAt(0, -64, 0); got != bedrock {
			t.Errorf("caves block at y=-64 = %d, want bedrock", got)
		}
		if got := c.BlockAt(0, 127, 0); got != bedrock {
			t.Errorf("caves block at y=127 = %d, want bedrock", got)
		}
		if got := c.BlockAt(0, 130, 0); got != air {
			t.Errorf("caves block at y=130 = %d, want air", got)
		}
	})

	t.Run("floating_islands", func(t *testing.T) {
		t.Parallel()
		gen := nbt.Compound{
			"type":         nbt.String("minecraft:noise"),
			"settings":     nbt.String("minecraft:floating_islands"),
			"biome_source": nbt.Compound{"type": nbt.String("minecraft:fixed"), "biome": nbt.String("minecraft:plains")},
		}
		g, err := StemGenerator(gen, overworldShape, 1, false)
		if err != nil {
			t.Fatal(err)
		}
		og := g.(*OverworldGenerator)
		if og.SeaLevel() != -64 || og.minY() != 0 {
			t.Fatalf("floating_islands seaLevel=%d minY=%d, want -64 0", og.SeaLevel(), og.minY())
		}
		c := newChunk(0, 0)
		og.Generate(c)
		bedrock := registry.BlockBedrock.DefaultState()
		air := registry.BlockAir.DefaultState()
		if got := c.BlockAt(0, -64, 0); got != air {
			t.Errorf("floating_islands block at y=-64 = %d, want air", got)
		}
		if got := c.BlockAt(0, 0, 0); got == bedrock {
			t.Errorf("floating_islands block at y=0 is bedrock, want no bedrock")
		}
	})

	t.Run("checkerboard", func(t *testing.T) {
		t.Parallel()
		gen := nbt.Compound{
			"type":     nbt.String("minecraft:noise"),
			"settings": nbt.String("minecraft:overworld"),
			"biome_source": nbt.Compound{
				"type":   nbt.String("minecraft:checkerboard"),
				"scale":  nbt.Int(0),
				"biomes": nbt.List{Elem: nbt.TypeString, Items: []nbt.Tag{nbt.String("minecraft:plains"), nbt.String("minecraft:desert")}},
			},
		}
		g, err := StemGenerator(gen, overworldShape, 1, true)
		if err != nil {
			t.Fatal(err)
		}
		og := g.(*OverworldGenerator)
		possible := og.PossibleBiomes()
		if len(possible) != 2 || !slices.Contains(possible, "minecraft:plains") || !slices.Contains(possible, "minecraft:desert") {
			t.Fatalf("checkerboard PossibleBiomes = %v, want plains and desert", possible)
		}
		probe := og.NewBiomeProbe()
		if got := probe(0, 0, 0); got != "minecraft:plains" {
			t.Errorf("checkerboard(0,0,0) = %s, want minecraft:plains", got)
		}
		if got := probe(4, 0, 0); got != "minecraft:desert" {
			t.Errorf("checkerboard(4,0,0) = %s, want minecraft:desert", got)
		}
		if got := probe(-4, 0, 0); got != "minecraft:desert" {
			t.Errorf("checkerboard(-4,0,0) = %s, want minecraft:desert", got)
		}
		if got := probe(-4, 0, -4); got != "minecraft:plains" {
			t.Errorf("checkerboard(-4,0,-4) = %s, want minecraft:plains", got)
		}
		c := newChunk(0, 0)
		og.Generate(c)
		if _, _, id, ok := og.NearestStructure([]string{"minecraft:village_plains"}, 0, 64, 0, 50); !ok || id != "minecraft:village_plains" {
			t.Errorf("checkerboard locate village_plains = (%q, %v), want ok", id, ok)
		}

		tagGen := nbt.Compound{
			"type":     nbt.String("minecraft:noise"),
			"settings": nbt.String("minecraft:overworld"),
			"biome_source": nbt.Compound{
				"type":   nbt.String("minecraft:checkerboard"),
				"biomes": nbt.String("#minecraft:is_beach"),
			},
		}
		if _, err := StemGenerator(tagGen, overworldShape, 1, false); err != nil {
			t.Errorf("checkerboard with tag: %v", err)
		}
	})

	t.Run("explicit_multi_noise", func(t *testing.T) {
		t.Parallel()
		zero := nbt.Float(0)
		gen := nbt.Compound{
			"type":     nbt.String("minecraft:noise"),
			"settings": nbt.String("minecraft:overworld"),
			"biome_source": nbt.Compound{
				"type": nbt.String("minecraft:multi_noise"),
				"biomes": nbt.List{Elem: nbt.TypeCompound, Items: []nbt.Tag{
					nbt.Compound{
						"biome": nbt.String("minecraft:plains"),
						"parameters": nbt.Compound{
							"temperature":     nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{nbt.Float(-2), nbt.Float(0)}},
							"humidity":        nbt.Compound{"min": nbt.Float(-2), "max": nbt.Float(2)},
							"continentalness": zero,
							"erosion":         zero,
							"depth":           zero,
							"weirdness":       zero,
							"offset":          zero,
						},
					},
					nbt.Compound{
						"biome": nbt.String("minecraft:desert"),
						"parameters": nbt.Compound{
							"temperature":     nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{nbt.Float(0), nbt.Float(2)}},
							"humidity":        nbt.Compound{"min": nbt.Float(-2), "max": nbt.Float(2)},
							"continentalness": zero,
							"erosion":         zero,
							"depth":           zero,
							"weirdness":       zero,
							"offset":          zero,
						},
					},
				}},
			},
		}
		g, err := StemGenerator(gen, overworldShape, 1, true)
		if err != nil {
			t.Fatal(err)
		}
		og := g.(*OverworldGenerator)
		possible := og.PossibleBiomes()
		if len(possible) != 2 || !slices.Contains(possible, "minecraft:plains") || !slices.Contains(possible, "minecraft:desert") {
			t.Fatalf("multi_noise PossibleBiomes = %v, want plains and desert", possible)
		}
		probe := og.NewBiomeProbe()
		for _, p := range [][2]int32{{0, 0}, {100, 100}, {-200, 150}} {
			if got := probe(p[0], 0, p[1]); got != "minecraft:plains" && got != "minecraft:desert" {
				t.Errorf("multi_noise(%d, 0, %d) = %s, want plains or desert", p[0], p[1], got)
			}
		}
		c := newChunk(0, 0)
		og.Generate(c)
		if _, _, id, ok := og.NearestStructure([]string{"minecraft:stronghold"}, 0, 64, 0, 100); !ok || id != "minecraft:stronghold" {
			t.Errorf("multi_noise locate stronghold = (%q, %v), want ok", id, ok)
		}
	})
}
