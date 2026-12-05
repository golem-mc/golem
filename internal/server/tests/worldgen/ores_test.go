package worldgen

import (
	"testing"

	"github.com/golem-mc/golem/internal/server"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type oreBand struct {
	plain, deepslate string
	lo, hi           int32
	want             float64
	highY            int32
	maxHigh          float64
}

func scanOres(t *testing.T, srv *server.Server, bands []oreBand) []oreScan {
	t.Helper()

	oreOf := make(map[uint16]int, 2*len(bands))
	deepOf := make(map[uint16]int, len(bands))
	for i, band := range bands {
		plain, ok := registry.FindState(band.plain, nil)
		if !ok {
			t.Fatalf("the block registry has no %s", band.plain)
		}
		deep, ok := registry.FindState(band.deepslate, nil)
		if !ok {
			t.Fatalf("the block registry has no %s", band.deepslate)
		}
		oreOf[plain], oreOf[deep], deepOf[deep] = i, i, i
	}

	scanned := make([]oreScan, len(bands))
	srv.ScanOverworldBlocks(-32, -32, 47, 47, -64, 319, func(y int32, state uint16) {
		i, ok := oreOf[state]
		if !ok {
			return
		}
		if y < bands[i].lo || y > bands[i].hi {
			scanned[i].outside++
		} else {
			scanned[i].inBand++
		}
		if deepOf[state] == i && y < 0 {
			scanned[i].deepslate++
		}
		if bands[i].highY != 0 && y > bands[i].highY {
			scanned[i].high++
		}
	})
	return scanned
}

type oreScan struct {
	inBand, outside, deepslate, high int
}

func overworldGrowsTheOtherOres(t *testing.T, srv *server.Server) {
	bands := []oreBand{
		{plain: "minecraft:gold_ore", deepslate: "minecraft:deepslate_gold_ore", lo: -64, hi: 32, want: 24.8},
		{plain: "minecraft:redstone_ore", deepslate: "minecraft:deepslate_redstone_ore", lo: -64, hi: 15, want: 35.1},
		{plain: "minecraft:lapis_ore", deepslate: "minecraft:deepslate_lapis_ore", lo: -64, hi: 64, want: 21.8},
		{plain: "minecraft:diamond_ore", deepslate: "minecraft:deepslate_diamond_ore", lo: -64, hi: 16, want: 24.5, highY: -16, maxHigh: 0.25},
		{plain: "minecraft:copper_ore", deepslate: "minecraft:deepslate_copper_ore", lo: -16, hi: 112, want: 67.6},
	}
	got := scanOres(t, srv, bands)
	for i, band := range bands {
		perChunk := float64(got[i].inBand) / 25
		t.Logf("%s: %.1f blocks per chunk in band %d..%d (want ~%.1f), %d outside, %d deepslate below y 0",
			band.plain, perChunk, band.lo, band.hi, band.want, got[i].outside, got[i].deepslate)
		if perChunk < 0.85*band.want || perChunk > 1.15*band.want {
			t.Errorf("%s: %.1f blocks per chunk, want about %.1f (this seed's measured yield)", band.plain, perChunk, band.want)
		}
		if got[i].outside*100 > got[i].inBand {
			t.Errorf("%s: %d blocks outside its band %d..%d", band.plain, got[i].outside, band.lo, band.hi)
		}
		if got[i].deepslate < 100 {
			t.Errorf("%s: %d deepslate blocks below y 0, want the deepslate variant the band's low end owes",
				band.deepslate, got[i].deepslate)
		}
		if band.maxHigh > 0 {
			frac := float64(got[i].high) / float64(got[i].inBand)
			t.Logf("%s: %.0f%% of it above y %d", band.plain, 100*frac, band.highY)
			if frac > band.maxHigh {
				t.Errorf("%s: %.0f%% above y %d, want a triangle peaking below it (at most %.0f%%)",
					band.plain, 100*frac, band.highY, 100*band.maxHigh)
			}
		}
	}
}

func overworldEmeraldOnlyInMountainBiomes(t *testing.T, srv *server.Server) {
	emerald := map[uint16]bool{
		registry.BlockStates["minecraft:emerald_ore"]:           true,
		registry.BlockStates["minecraft:deepslate_emerald_ore"]: true,
	}
	mountain := map[string]bool{
		"minecraft:snowy_slopes": true, "minecraft:windswept_gravelly_hills": true,
		"minecraft:grove": true, "minecraft:windswept_hills": true,
		"minecraft:windswept_forest": true, "minecraft:meadow": true,
		"minecraft:jagged_peaks": true, "minecraft:stony_peaks": true,
		"minecraft:cherry_grove": true, "minecraft:frozen_peaks": true,
	}
	count := 0
	srv.ScanOverworldBlocksAt(112, -128, 127, -113, -64, 319, func(x, y, z int32, state uint16) {
		if !emerald[state] {
			return
		}
		count++
		for dx := int32(-4); dx <= 4; dx += 2 {
			for dz := int32(-4); dz <= 4; dz += 2 {
				for dy := int32(-4); dy <= 4; dy += 2 {
					if mountain[srv.OverworldBiomeAt(x+dx, y+dy, z+dz)] {
						return
					}
				}
			}
		}
		t.Errorf("emerald ore at %d %d %d, %s, with no mountain biome beside it", x, y, z, srv.OverworldBiomeAt(x, y, z))
	})
	if count == 0 {
		t.Fatal("no emerald in chunk (7, -8), so the biome filter was not checked")
	}
	t.Logf("minecraft:emerald_ore: %d blocks in chunk (7, -8)", count)
}

func overworldOresGetTheDeepslateVariant(t *testing.T, srv *server.Server) {
	deepIron := registry.BlockStates["minecraft:deepslate_iron_ore"]
	count := 0
	srv.ScanOverworldBlocks(-32, -32, 47, 47, -64, -1, func(y int32, state uint16) {
		if state == deepIron {
			count++
		}
	})
	t.Logf("minecraft:deepslate_iron_ore: %d blocks below y 0 over the 5x5 chunks", count)
	if count < 200 {
		t.Errorf("only %d deepslate_iron_ore blocks below y 0 over the 5x5 chunks, want iron's deepslate variant", count)
	}
}

func overworldScattersStoneBlobs(t *testing.T, srv *server.Server) {
	blobs := []struct {
		name  string
		state uint16
		want  float64
	}{
		{"minecraft:granite", registry.BlockStates["minecraft:granite"], 626.4},
		{"minecraft:diorite", registry.BlockStates["minecraft:diorite"], 671.8},
		{"minecraft:andesite", registry.BlockStates["minecraft:andesite"], 612.6},
		{"minecraft:tuff", registry.BlockStates["minecraft:tuff"], 1146.5},
		{"minecraft:dirt pocket", registry.BlockStates["minecraft:dirt"], 164.6},
		{"minecraft:gravel pocket", registry.BlockStates["minecraft:gravel"], 375.7},
	}
	index := make(map[uint16]int, len(blobs))
	for i, b := range blobs {
		index[b.state] = i
	}
	const yTop = 39 // below any soil, so what is counted is the blobs
	counts := make([]int, len(blobs))
	srv.ScanOverworldBlocks(-32, -32, 47, 47, -64, yTop, func(y int32, state uint16) {
		if i, ok := index[state]; ok {
			counts[i]++
		}
	})
	for i, b := range blobs {
		perChunk := float64(counts[i]) / 25
		t.Logf("%s: %.1f blocks per chunk below y %d (want ~%.1f)", b.name, perChunk, yTop+1, b.want)
		if perChunk < 0.85*b.want || perChunk > 1.15*b.want {
			t.Errorf("%s: %.1f blocks per chunk below y %d of seed 12345, want about %.1f (this seed's measured yield)",
				b.name, perChunk, yTop+1, b.want)
		}
	}
}

func theNetherGrowsVanillaOres(t *testing.T, srv *server.Server) {
	ores := []struct {
		name  string
		want  float64
		state uint16
	}{
		{"minecraft:nether_quartz_ore", 180.5, 0},
		{"minecraft:nether_gold_ore", 63.8, 0},
	}
	index := make(map[uint16]int, len(ores))
	for i := range ores {
		state, ok := registry.FindState(ores[i].name, nil)
		if !ok {
			t.Fatalf("the block registry has no %s", ores[i].name)
		}
		ores[i].state = state
		index[state] = i
	}

	const chunks = 64 // the 8x8 around the origin
	counts := make([]int, len(ores))
	for cz := range int32(8) {
		for cx := range int32(8) {
			wx, wz := cx*16, cz*16
			release := srv.HoldChunkInDimension(world.NetherName, wx, wz)
			for x := range int32(16) {
				for z := range int32(16) {
					for y := range int32(128) {
						if i, ok := index[srv.BlockInDimension(world.NetherName, wx+x, y, wz+z)]; ok {
							counts[i]++
						}
					}
				}
			}
			release()
		}
	}
	for i, ore := range ores {
		per := float64(counts[i]) / chunks
		t.Logf("%s: %.1f blocks per chunk (want ~%.1f)", ore.name, per, ore.want)
		if per < 0.85*ore.want || per > 1.15*ore.want {
			t.Errorf("%s: %.1f blocks per chunk of seed 12345, want about %.1f (this seed's measured yield)",
				ore.name, per, ore.want)
		}
	}
}

func theNetherBuriesAncientDebris(t *testing.T, srv *server.Server) {
	debris, ok := registry.FindState("minecraft:ancient_debris", nil)
	if !ok {
		t.Fatal("the block registry has no minecraft:ancient_debris")
	}
	air, ok := registry.FindState("minecraft:air", nil)
	if !ok {
		t.Fatal("the block registry has no minecraft:air")
	}

	for cz := int32(-1); cz <= 8; cz++ {
		for cx := int32(-1); cx <= 8; cx++ {
			t.Cleanup(srv.HoldChunkInDimension(world.NetherName, cx*16, cz*16))
		}
	}
	faces := [6][3]int32{{1, 0, 0}, {-1, 0, 0}, {0, 1, 0}, {0, -1, 0}, {0, 0, 1}, {0, 0, -1}}
	var total, low int
	for x := range int32(128) {
		for z := range int32(128) {
			for y := range int32(128) {
				if srv.BlockInDimension(world.NetherName, x, y, z) != debris {
					continue
				}
				total++
				if y >= 8 && y <= 24 {
					low++
				}
				if y < 6 || y > 121 {
					t.Errorf("ancient debris at (%d, %d, %d), outside y 6..121", x, y, z)
				}
				for _, d := range faces {
					if srv.BlockInDimension(world.NetherName, x+d[0], y+d[1], z+d[2]) == air {
						t.Errorf("ancient debris at (%d, %d, %d) touches air", x, y, z)
						break
					}
				}
			}
		}
	}
	t.Logf("%d ancient debris in 64 chunks, %d of them in y 8..24", total, low)
	if total < 32 {
		t.Errorf("%d ancient debris blocks in 64 chunks, want the two scattered veins every chunk draws", total)
	}
	if low < total/3 {
		t.Errorf("%d of %d ancient debris in y 8..24, want the large veins heaped there", low, total)
	}
}
