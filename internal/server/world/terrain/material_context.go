package terrain

import (
	"math"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
)

const surfaceDepthBelowPreliminary = 8

const noWater = math.MinInt32

type materialContext struct {
	sys                *MaterialSystem
	ctx                *Context
	volume             Volume
	biomes             Biomes
	possibleBiomes     []int
	sampleBandsAtPoint bool
	prefilled          [][]float32
	updXZ              int64
	updY               int64
	x, z               int32
	gradX              int32
	gradZ              int32
	depth              int32
	y                  int32
	water              int32
	below              int32
	above              int32
	biome              int
	hasBiom            bool

	rnd       levelgen.RandomSource
	prelimVol Volume
	prelimBuf []float32
	secStamp  int64
	secondary float64
	minStamp  int64
	minSurf   int32
	noises    map[materialNoiseKey]func() float64
}

type materialNoiseKey struct {
	noise *NoiseStack
	is3d  bool
}

func newMaterialContext(s *MaterialSystem, nc *NoiseChunk, volume Volume, biomes Biomes, possibleBiomes []int) *materialContext {
	return &materialContext{
		sys: s, ctx: nc.ctx, volume: volume, biomes: biomes, possibleBiomes: possibleBiomes,
		prelimVol: NewVolume(volume.SizeX, 1, volume.SizeZ, volume.MinX, 0, volume.MinZ),
		secStamp:  -1, minStamp: -1, rnd: s.rs.random.At(0, 0, 0),
	}
}

func (c *materialContext) updateXZ(x, z, gradX, gradZ int32) {
	c.updXZ++
	c.updY++
	c.x, c.z, c.gradX, c.gradZ = x, z, gradX, gradZ
	c.depth = c.sys.surfaceDepth(x, z, c.rnd)
}

func (c *materialContext) updateY(above, below, water, y int32) {
	c.updY++
	c.hasBiom = false
	c.y, c.water, c.below, c.above = y, water, below, above
}

func (c *materialContext) surfaceSecondary() float64 {
	if c.secStamp != c.updXZ {
		c.secStamp = c.updXZ
		c.secondary = float64(c.sys.surfaceSecondary.Get3D(float64(c.x), 0, float64(c.z)))
	}
	return c.secondary
}

func (c *materialContext) getBiome() int {
	if !c.hasBiom {
		c.biome, c.hasBiom = c.biomes.At(c.x, c.y, c.z), true
	}
	return c.biome
}

func (c *materialContext) minSurfaceLevel() int32 {
	if c.minStamp != c.updXZ {
		c.minStamp = c.updXZ
		var level float32
		if i := c.prelimVol.IndexOfBlock(c.x, 0, c.z); i != -1 {
			if c.prelimBuf == nil {
				c.prelimBuf = make([]float32, c.prelimVol.Size())
				c.sys.preliminary.SampleVolume(c.ctx, c.prelimBuf, c.prelimVol)
			}
			level = c.prelimBuf[i]
		} else {
			level = c.sys.preliminary.Sample(c.ctx, c.x, 0, c.z)
		}
		c.minSurf = floorInt(float64(level)) + c.depth - surfaceDepthBelowPreliminary
	}
	return c.minSurf
}

func (c *materialContext) pointDensity(s Sampler) func() float32 {
	return func() float32 { return s.Sample(c.ctx, c.x, c.y, c.z) }
}

func (c *materialContext) bandDensity(s Sampler, minY, maxY int32) func() float32 {
	if c.sampleBandsAtPoint {
		return c.pointDensity(s)
	}
	band := c.volume
	lo, hi := max(minY, c.volume.MinY), min(maxY, c.volume.MinY+c.volume.SizeY-1)
	if hi < lo {
		return c.pointDensity(s)
	}
	band.MinY, band.SizeY = lo, hi-lo+1
	buf := c.ctx.acquire(band.Size())
	c.prefilled = append(c.prefilled, buf)
	s.SampleVolume(c.ctx, buf, band)
	return func() float32 {
		if i := band.IndexOfBlock(c.x, c.y, c.z); i != -1 {
			return buf[i]
		}
		return s.Sample(c.ctx, c.x, c.y, c.z)
	}
}

func (c *materialContext) close() {
	for _, b := range c.prefilled {
		c.ctx.release(b)
	}
	c.prefilled = nil
}

func (c *materialContext) lazyY(f func() bool) func() bool {
	last, result := c.updY-1, false
	return func() bool {
		if c.updY != last {
			last, result = c.updY, f()
		}
		return result
	}
}

func (c *materialContext) lazyXZ(f func() bool) func() bool {
	last, result := c.updXZ-1, false
	return func() bool {
		if c.updXZ != last {
			last, result = c.updXZ, f()
		}
		return result
	}
}

func (c *materialContext) noise(n *NoiseStack, is3d bool) func() float64 {
	key := materialNoiseKey{n, is3d}
	if sample, ok := c.noises[key]; ok {
		return sample
	}
	if c.noises == nil {
		c.noises = make(map[materialNoiseKey]func() float64)
	}
	var sample func() float64
	if is3d {
		last, v := c.updY-1, 0.0
		sample = func() float64 {
			if c.updY != last {
				last, v = c.updY, float64(n.Get3D(float64(c.x), float64(c.y), float64(c.z)))
			}
			return v
		}
	} else {
		last, v := c.updXZ-1, 0.0
		sample = func() float64 {
			if c.updXZ != last {
				last, v = c.updXZ, float64(n.Get3D(float64(c.x), 0, float64(c.z)))
			}
			return v
		}
	}
	c.noises[key] = sample
	return sample
}
