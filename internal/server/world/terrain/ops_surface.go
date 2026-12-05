package terrain

import (
	"math"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
)

type findTopSurface struct {
	density, upperBound Sampler
	lowerBound          int32
	cellHeight          int32
}

func FindTopSurface(density, upperBound Sampler, lowerBound, stepSize int32) Sampler {
	return Slice(AxisY, 0, &findTopSurface{density, upperBound, lowerBound, stepSize})
}

func (s *findTopSurface) Sample(c *Context, x, y, z int32) float32 {
	return s.findSurfaceFrom(c, x, z, s.upperBound.Sample(c, x, y, z))
}

func (s *findTopSurface) SampleVolume(c *Context, out []float32, v Volume) {
	if v.SizeY != 1 {
		panic("terrain: cannot sample a surface with sizeY != 1")
	}
	s.upperBound.SampleVolume(c, out, v)
	index := 0
	for z := range v.SizeZ {
		bz := v.BlockZ(z)
		for x := range v.SizeX {
			out[index] = s.findSurfaceFrom(c, v.BlockX(x), bz, out[index])
			index++
		}
	}
}

func (s *findTopSurface) findSurfaceFrom(c *Context, x, z int32, upperBound float32) float32 {
	topY := floorInt(float64(upperBound/float32(s.cellHeight))) * s.cellHeight
	if topY <= s.lowerBound {
		return float32(s.lowerBound)
	}
	for probe := topY; probe >= s.lowerBound; probe -= s.cellHeight {
		if s.density.Sample(c, x, probe, z) > 0.0 {
			return float32(probe)
		}
	}
	return float32(s.lowerBound)
}

type endIslands struct{ noise *SimplexNoise }

func EndOuterIslands(r levelgen.RandomSource) Sampler {
	r.ConsumeCount(17292)
	return &endIslands{&SimplexNoise{newGradientNoise(r, 0.0)}}
}

func (s *endIslands) Sample(_ *Context, x, _, z int32) float32 {
	return (s.heightValue(x/8, z/8) - 8.0) / 128.0
}

func (s *endIslands) SampleVolume(c *Context, out []float32, v Volume) {
	if v.SizeX == 3 && v.SizeZ == 3 && v.StepX == 8 && v.StepZ == 8 && v.SizeY > 0 &&
		v.MinX > -(1<<28) && v.MinX < 1<<28 && v.MinZ > -(1<<28) && v.MinZ < 1<<28 {
		s.sampleGrid3(out, v)
		return
	}
	for z := range v.SizeZ {
		bz := v.BlockZ(z)
		for x := range v.SizeX {
			value := s.Sample(c, v.BlockX(x), 0, bz)
			i := v.Index(x, 0, z)
			for k := range v.SizeY {
				out[i+k] = value
			}
		}
	}
}

func (s *endIslands) sampleGrid3(out []float32, v Volume) {
	var chunkX, chunkZ, subX, subZ [3]int32
	for i := range int32(3) {
		sx, sz := v.BlockX(i)/8, v.BlockZ(i)/8
		chunkX[i], subX[i] = sx/2, sx%2
		chunkZ[i], subZ[i] = sz/2, sz%2
	}
	maxima := [9]float32{-100, -100, -100, -100, -100, -100, -100, -100, -100}
	loX, hiX := min(chunkX[0], chunkX[1], chunkX[2])-12, max(chunkX[0], chunkX[1], chunkX[2])+12
	loZ, hiZ := min(chunkZ[0], chunkZ[1], chunkZ[2])-12, max(chunkZ[0], chunkZ[1], chunkZ[2])+12
	farX, farZ := max(-int64(loX), int64(hiX)), max(-int64(loZ), int64(hiZ))
	if farX*farX+farZ*farZ <= 4096 {
		value := (float32(-100) - 8.0) / 128.0
		for i := range v.Size() {
			out[i] = value
		}
		return
	}
	for cx := loX; cx <= hiX; cx++ {
		for cz := loZ; cz <= hiZ; cz++ {
			size, ok := s.islandSize(cx, cz)
			if !ok {
				continue
			}
			for i := range 3 {
				xo := cx - chunkX[i]
				if xo < -12 || xo > 12 {
					continue
				}
				for j := range 3 {
					zo := cz - chunkZ[j]
					if zo < -12 || zo > 12 {
						continue
					}
					d := islandDoffs(subX[i]-xo*2, subZ[j]-zo*2, size)
					maxima[i+j*3] = javaMax(maxima[i+j*3], d)
				}
			}
		}
	}
	for z := range v.SizeZ {
		for x := range v.SizeX {
			value := (maxima[x+z*3] - 8.0) / 128.0
			i := v.Index(x, 0, z)
			for k := range v.SizeY {
				out[i+k] = value
			}
		}
	}
}

func (s *endIslands) islandSize(cx, cz int32) (float32, bool) {
	tx, tz := int64(cx), int64(cz)
	if tx*tx+tz*tz <= 4096 || !(s.noise.Get2D(float64(tx), float64(tz)) < -0.9) {
		return 0, false
	}
	sum := float32(float32(math.Abs(float64(tx)))*3439.0) + float32(float32(math.Abs(float64(tz)))*147.0)
	return float32(math.Mod(float64(sum), 13.0)) + 9.0, true
}

func islandDoffs(dx, dz int32, islandSize float32) float32 {
	xd, zd := float32(dx), float32(dz)
	d := 100.0 - float32(sqrtF(float32(xd*xd)+float32(zd*zd))*islandSize)
	return clampF(d, -100.0, 80.0)
}

func (s *endIslands) heightValue(sectionX, sectionZ int32) float32 {
	chunkX := sectionX / 2
	chunkZ := sectionZ / 2
	subX := sectionX % 2
	subZ := sectionZ % 2
	doffs := float32(-100.0)
	for xo := int32(-12); xo <= 12; xo++ {
		for zo := int32(-12); zo <= 12; zo++ {
			size, ok := s.islandSize(chunkX+xo, chunkZ+zo)
			if !ok {
				continue
			}
			newDoffs := islandDoffs(subX-xo*2, subZ-zo*2, size)
			doffs = javaMax(doffs, newDoffs)
		}
	}
	return doffs
}
