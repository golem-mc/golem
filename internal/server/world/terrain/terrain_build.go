package terrain

import "github.com/golem-mc/golem/internal/server/world/levelgen"

type CarveChunk interface {
	SurfaceChunk
	Get(x, y, z int32) Material
}

type PostProcessingChunk interface {
	MarkPosForPostProcessing(x, y, z int32)
}

type TerrainBiomes struct {
	Surface        Biomes
	PossibleBiomes []int
	Carving        Biomes
	Carvers        func(chunkX, chunkZ int32) []Carver
}

func (m Material) uncarvable() bool { return m == Bedrock }

func substanceMaterial(s Substance) (m Material, ok bool) {
	switch s {
	case SubstanceAir:
		return Air, true
	case SubstanceWater:
		return Water, true
	case SubstanceLava:
		return Lava, true
	}
	return Air, false
}

func (rs *RandomState) BuildTerrain(chunk CarveChunk, chunkX, chunkZ int32, b *Beardifier, biomes TerrainBiomes) *CarvingMask {
	nc := NewNoiseChunk(rs, b, rs.ChunkVolume(chunkX, chunkZ))
	defer nc.Recycle()
	post, _ := chunk.(PostProcessingChunk)
	density := nc.SampleDensity()
	nc.DoFill(density, func(x, y, z int32, s Substance) {
		m, ok := substanceMaterial(s)
		if !ok {
			m = rs.Materials.defaultMat
		}
		if m != Air {
			chunk.Set(x, y, z, m)
			if post != nil && m.IsFluid() && nc.aquifer.ShouldScheduleFluidUpdate() {
				post.MarkPosForPostProcessing(x, y, z)
			}
		}
	})
	nc.ctx.release(density)
	rs.Materials.BuildSurface(chunk, chunkX, chunkZ, nc, biomes.Surface, biomes.PossibleBiomes)
	mask := rs.CarvingMask(chunkX, chunkZ, biomes.Carvers)
	if !mask.Empty() {
		rs.applyCarvingMask(chunk, chunkX, chunkZ, mask, nc, biomes.Carving, post)
	}
	return mask
}

func (rs *RandomState) CarvingMask(chunkX, chunkZ int32, carvers func(int32, int32) []Carver) *CarvingMask {
	g := carveRange{rs.MinY, rs.Height}
	mask := NewCarvingMask(g.minY+1, g.minY+g.depth-1-carverProtectedTop)
	r := levelgen.NewLegacyRandom(0)
	for dx := int32(-carverRange); dx <= carverRange; dx++ {
		for dz := int32(-carverRange); dz <= carverRange; dz++ {
			sx, sz := chunkX+dx, chunkZ+dz
			for i, c := range carvers(sx, sz) {
				r.SetLargeFeatureSeed(rs.Seed+int64(i), sx, sz)
				if c.isStartChunk(r) {
					c.carve(g, r, chunkX, chunkZ, sx, sz, mask)
				}
			}
		}
	}
	return mask
}

func (rs *RandomState) applyCarvingMask(chunk CarveChunk, chunkX, chunkZ int32, mask *CarvingMask, nc *NoiseChunk, biomes Biomes, post PostProcessingChunk) {
	var ctx *materialContext
	var rule ruleFn
	defer func() {
		if ctx != nil {
			ctx.close()
		}
	}()
	mask.Visit(func(x, z, bottomY, topY int32) {
		hasGrass := false
		wx, wz := chunkX*16+x, chunkZ*16+z
		for y := topY; y >= bottomY; y-- {
			block := chunk.Get(wx, y, wz)
			if block.uncarvable() {
				continue
			}
			if block == GrassBlock || block == Mycelium {
				hasGrass = true
			}
			m, ok := substanceMaterial(nc.aquifer.ComputeSubstance(wx, y, wz, 0))
			if !ok {
				continue
			}
			chunk.Set(wx, y, wz, m)
			if post != nil && m.IsFluid() && nc.aquifer.ShouldScheduleFluidUpdate() {
				post.MarkPosForPostProcessing(wx, y, wz)
			}
			if !hasGrass || chunk.Get(wx, y-1, wz) != Dirt {
				continue
			}
			if ctx == nil {
				ctx = newMaterialContext(rs.Materials, nc, nc.volume, biomes, nil)
				ctx.sampleBandsAtPoint = true
				rule = rs.Materials.rule(ctx)
			}
			if top, ok := ctx.topMaterial(rule, chunk, wx, y-1, wz, m.IsFluid()); ok {
				chunk.Set(wx, y-1, wz, top)
				if post != nil && top.IsFluid() {
					post.MarkPosForPostProcessing(wx, y-1, wz)
				}
			}
		}
	})
}
