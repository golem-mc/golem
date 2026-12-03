package world

import (
	"testing"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/registry"
)

func TestOreProbeSkipsAboveTerrain(t *testing.T) {
	c := newChunk(0, 0)
	c.Fill(worldMinY, 48, registry.BlockStone.DefaultState())
	c.SetBlock(7, 64, 7, registry.BlockWater.DefaultState())
	frozen := &shapedTerrain{}
	frozen.keep(c, false)
	r := &decorRegion{src: newGoldenTerrain(), center: c, minY: worldMinY, height: worldHeight, rng: levelgen.NewWorldgenRandom(0)}
	r.near[r.slot(0, 0)] = frozen

	if compileConfigured("minecraft:ore_iron")(r, [3]int32{7, 80, 7}) {
		t.Fatal("placed iron above the ocean floor")
	}
	if frozen.wg[hmOceanFloorWG] != ([256]int32{}) {
		t.Fatal("probed columns in a chunk entirely below the vein")
	}

	// The height probe follows these three draws even when it rejects the vein.
	want := levelgen.NewWorldgenRandom(0)
	want.NextFloat()
	want.NextIntN(3)
	want.NextIntN(3)
	if got, want := r.rng.NextLong(), want.NextLong(); got != want {
		t.Fatalf("random after rejection = %d, want %d", got, want)
	}
}

func TestOreProbeClipsChunkColumns(t *testing.T) {
	left, right := newChunk(-1, -1), newChunk(0, -1)
	stone := registry.BlockStone.DefaultState()
	right.SetBlock(0, 47, 15, stone)
	right.SetBlock(1, 80, 15, stone)
	r := &decorRegion{src: newGoldenTerrain(), center: left, minY: worldMinY, height: worldHeight}
	for _, c := range []*Chunk{left, right} {
		frozen := &shapedTerrain{}
		frozen.keep(c, false)
		r.near[r.slot(c.x<<4, c.z<<4)] = frozen
	}

	if !r.oreBoxReachesFloor(-1, -1, 0, -1, 48) {
		t.Error("missed the column at the inclusive edge of the neighbouring chunk")
	}
	if r.oreBoxReachesFloor(-1, -1, 0, -1, 49) {
		t.Error("accepted the higher column outside the box")
	}
}

func TestOreRulesCanReplaceAir(t *testing.T) {
	for _, rule := range []string{
		`{"predicate_type":"minecraft:tag_match","tag":"minecraft:air"}`,
		`{"predicate_type":"minecraft:all_of","rules":[
			{"predicate_type":"minecraft:tag_match","tag":"minecraft:air"},
			{"predicate_type":"minecraft:height_match","min_inclusive":48,"max_inclusive":52}
		]}`,
	} {
		c := newChunk(0, 0)
		c.Fill(worldMinY, 48, registry.BlockStone.DefaultState())
		frozen := &shapedTerrain{}
		frozen.keep(c, false)
		r := &decorRegion{src: newGoldenTerrain(), center: c, minY: worldMinY, height: worldHeight, rng: levelgen.NewWorldgenRandom(0)}
		r.near[r.slot(0, 0)] = frozen
		place := oreFeature(parseJSON(`{"size":17,"discard_chance_on_air_exposure":0,
			"targets":[{"target":` + rule + `,"state":{"Name":"minecraft:coal_ore"}}]}`))
		if !place(r, [3]int32{7, 52, 7}) {
			t.Errorf("ore rule did not replace air: %s", rule)
		}
	}
}

func TestOreHeightTaggedRule(t *testing.T) {
	rule := compileOreRule(parseJSON(`{"predicate_type":"minecraft:any_of","rules":[
		{"predicate_type":"minecraft:all_of","rules":[
			{"predicate_type":"minecraft:tag_match","tag":"minecraft:height_specific_ore_replaceables"},
			{"predicate_type":"minecraft:height_match","min_inclusive":0,"max_inclusive":8}
		]},
		{"predicate_type":"minecraft:all_of","rules":[
			{"predicate_type":"minecraft:not","rule":{"predicate_type":"minecraft:tag_match","tag":"minecraft:height_specific_ore_replaceables"}},
			{"predicate_type":"minecraft:tag_match","tag":"minecraft:base_stone_overworld"}
		]}
	]}`))
	tags := registry.CurrentBlockTags()
	for _, tc := range []struct {
		block registry.Block
		y     int32
		want  bool
	}{
		{registry.BlockStone, -1, true},
		{registry.BlockTuff, -1, false},
		{registry.BlockTuff, 0, true},
		{registry.BlockTuff, 8, true},
		{registry.BlockTuff, 9, false},
		{registry.BlockAir, 0, false},
	} {
		if got := rule.matches(tags, tc.block.DefaultState(), tc.y); got != tc.want {
			t.Errorf("match %s at y=%d = %t, want %t", tc.block.Name(), tc.y, got, tc.want)
		}
	}
}
