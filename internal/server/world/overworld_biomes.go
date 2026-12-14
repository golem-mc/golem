package world

import (
	"slices"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

func (g *OverworldGenerator) setBiomeSource() {
	g.fixedCells = nil
	if g.flat != nil {
		g.biomeSource = terrain.NewFixedOverworldBiomeSource(0)
		for i := range g.biomeIDs {
			g.biomeIDs[i] = g.flat.biome
		}
	} else {
		for i, b := range overworldBiomeIDs {
			g.biomeIDs[i] = int32(b)
		}
		switch {
		case g.preset == presetSingleBiome:
			g.biomeSource = terrain.NewFixedOverworldBiomeSourceFor(g.state, g.singleBiome())
		case len(g.checkerBiomes) > 0:
			g.biomeSource = terrain.NewCheckerboardOverworldBiomeSource(g.state, g.checkerBiomes, g.checkerScale)
			return
		case len(g.multiNoisePoints) > 0:
			g.biomeSource = terrain.NewMultiNoiseOverworldBiomeSource(g.state, g.multiNoisePoints)
			return
		default:
			g.biomeSource = terrain.NewOverworldBiomeSource(g.state)
			return
		}
	}
	g.fixedCells = &biomeCells{}
	g.fixedCells.mask = g.computeBiomes(0, 0, &g.fixedCells.grid)
}

func (g *OverworldGenerator) setFixedBiome(name string) bool {
	biome, ok := overworldBiomeNamed(name)
	if ok {
		g.single, g.hasSingle = biome, true
		g.terrain, g.preset = g.terrainPreset(), presetSingleBiome
	}
	return ok
}

func (g *OverworldGenerator) setCheckerboardBiomes(biomes []terrain.OverworldBiome, scale int) {
	g.checkerBiomes = biomes
	g.checkerScale = scale
}

func (g *OverworldGenerator) setMultiNoiseBiomes(points []levelgen.ClimatePoint) {
	g.multiNoisePoints = points
}

func (g *OverworldGenerator) hasCustomBiomes() bool {
	return g.preset == presetSingleBiome || len(g.checkerBiomes) > 0 || len(g.multiNoisePoints) > 0
}

func (g *OverworldGenerator) singleBiome() terrain.OverworldBiome {
	if g.hasSingle {
		return g.single
	}
	return terrain.OverworldPlains
}

func (g *OverworldGenerator) fixedBiome() (registry.Biome, bool) {
	switch {
	case g.flat != nil:
		return registry.Biome(g.flat.biome), true
	case g.preset == presetSingleBiome:
		return overworldBiomeIDs[g.singleBiome()], true
	}
	return 0, false
}

func (g *OverworldGenerator) possibleBiomeMask() (uint64, bool) {
	switch {
	case g.flat != nil:
		return 0, false
	case g.preset == presetSingleBiome:
		return 1 << g.singleBiome(), true
	case len(g.checkerBiomes) > 0:
		var m uint64
		for _, b := range g.checkerBiomes {
			m |= 1 << b
		}
		return m, true
	case len(g.multiNoisePoints) > 0:
		var m uint64
		for _, p := range g.multiNoisePoints {
			m |= 1 << p.Biome
		}
		return m, true
	}
	return 0, false
}

func (g *OverworldGenerator) possibleBiomes() []registry.Biome {
	if b, ok := g.fixedBiome(); ok {
		return []registry.Biome{b}
	}
	if mask, ok := g.possibleBiomeMask(); ok {
		var out []registry.Biome
		for i, b := range overworldBiomeIDs {
			if mask&(1<<i) != 0 {
				out = append(out, b)
			}
		}
		return out
	}
	return overworldBiomeIDs[:]
}

type biomeGrid [4][96][4]terrain.OverworldBiome

func (g *OverworldGenerator) computeBiomes(cx, cz int32, grid *biomeGrid) (mask uint64) {
	g.biomeFills.Add(1)
	g.biomeSource.FillChunk(cx, cz, func(x, y, z int32, b terrain.OverworldBiome) {
		grid[x][y][z] = b
		mask |= 1 << b
	})
	return mask
}

func (g *OverworldGenerator) assignBiomes(c *Chunk, grid *biomeGrid) {
	const quartsPerSection = sectionSize / 4
	var cells [biomesPerSection]int32
	for i := range c.sections {
		y0 := i * quartsPerSection
		cell := 0
		for y := y0; y < y0+quartsPerSection; y++ {
			for z := range quartsPerSection {
				for x := range quartsPerSection {
					cells[cell] = g.biomeIDs[grid[x][y][z]]
					cell++
				}
			}
		}
		s := &c.sections[i]
		if uniform(cells[:], cells[0]) {
			s.biome, s.biomes = cells[0], nil
		} else {
			s.biomes = slices.Clone(cells[:])
		}
		s.biomeGrid.Store(nil)
	}
}

var overworldBiomeIDs = func() (ids [terrain.OverworldBiomeCount]registry.Biome) {
	for i := range ids {
		ids[i] = registry.Biome(registry.MustID("minecraft:worldgen/biome", "minecraft:"+terrain.OverworldBiome(i).Name()))
	}
	return ids
}()

func (g *OverworldGenerator) PossibleBiomes() []string {
	if g.flat != nil {
		return []string{g.flat.biomeName}
	}
	var out []string
	for _, b := range g.possibleBiomes() {
		out = append(out, b.Name())
	}
	return out
}

func (g *OverworldGenerator) NewBiomeProbe() func(qx, qy, qz int32) string {
	probe := g.newBiomeIDProbe()
	return func(qx, qy, qz int32) string { return probe(qx, qy, qz).Name() }
}

func (g *OverworldGenerator) newBiomeIDProbe() func(qx, qy, qz int32) registry.Biome {
	sampler := g.biomeSource.NewSampler()
	return func(qx, qy, qz int32) registry.Biome {
		return registry.Biome(g.biomeIDs[sampler.At(qx, qy, qz)])
	}
}
