package terrain

import (
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
)

type OverworldBiome uint8

func (b OverworldBiome) Name() string { return overworldBiomeNames[b] }

var overworldIndex = sync.OnceValue(func() *levelgen.ClimateIndex {
	return levelgen.NewClimateIndex(overworldBiomePoints[:], 19)
})

type OverworldBiomeSource struct {
	router      Router
	fixed       *OverworldBiome
	checker     []OverworldBiome
	checkerBits uint
	index       *levelgen.ClimateIndex
}

func NewOverworldBiomeSource(state *RandomState) *OverworldBiomeSource {
	return &OverworldBiomeSource{router: state.Router}
}

func NewFixedOverworldBiomeSource(b OverworldBiome) *OverworldBiomeSource {
	return &OverworldBiomeSource{fixed: &b}
}

func NewFixedOverworldBiomeSourceFor(state *RandomState, b OverworldBiome) *OverworldBiomeSource {
	return &OverworldBiomeSource{router: state.Router, fixed: &b}
}

func NewCheckerboardOverworldBiomeSource(state *RandomState, biomes []OverworldBiome, scale int) *OverworldBiomeSource {
	return &OverworldBiomeSource{router: state.Router, checker: slices.Clone(biomes), checkerBits: uint(scale + 2)}
}

func NewMultiNoiseOverworldBiomeSource(state *RandomState, points []levelgen.ClimatePoint) *OverworldBiomeSource {
	return &OverworldBiomeSource{router: state.Router, index: levelgen.NewClimateIndex(points, 19)}
}

func (s *OverworldBiomeSource) climateIndex() *levelgen.ClimateIndex {
	if s.index != nil {
		return s.index
	}
	return overworldIndex()
}

func checkerboardBiome(biomes []OverworldBiome, shift uint, qx, qz int32) OverworldBiome {
	n := int64(len(biomes))
	i := (int64(qx>>shift) + int64(qz>>shift)) % n
	if i < 0 {
		i += n
	}
	return biomes[i]
}

type OverworldBiomeSampler struct {
	fixed       *OverworldBiome
	checker     []OverworldBiome
	checkerBits uint
	router      Router
	context     *Context
	search      *levelgen.ClimateSearch
}

func (s *OverworldBiomeSource) NewSampler() *OverworldBiomeSampler {
	if s.fixed != nil {
		return &OverworldBiomeSampler{fixed: s.fixed}
	}
	if len(s.checker) > 0 {
		return &OverworldBiomeSampler{checker: s.checker, checkerBits: s.checkerBits}
	}
	return &OverworldBiomeSampler{router: s.router, context: NewUncachedContext(), search: s.climateIndex().NewSearch()}
}

func quantizeClimate(value float32) int64 { return int64(float32(value * 10000)) }

func (s *OverworldBiomeSampler) At(qx, qy, qz int32) OverworldBiome {
	if s.fixed != nil {
		return *s.fixed
	}
	if len(s.checker) > 0 {
		return checkerboardBiome(s.checker, s.checkerBits, qx, qz)
	}
	x, y, z := qx<<2, qy<<2, qz<<2
	r, c := s.router, s.context
	target := [6]int64{
		quantizeClimate(r.Temperature.Sample(c, x, y, z)),
		quantizeClimate(r.Vegetation.Sample(c, x, y, z)),
		quantizeClimate(r.Continents.Sample(c, x, y, z)),
		quantizeClimate(r.Erosion.Sample(c, x, y, z)),
		quantizeClimate(r.Depth.Sample(c, x, y, z)),
		quantizeClimate(r.Ridges.Sample(c, x, y, z)),
	}
	return OverworldBiome(s.search.Find(target))
}

func (s *OverworldBiomeSource) FindSpawnPosition() (x, z int32) {
	r, c := s.router, NewUncachedContext()
	return levelgen.FindSpawnPosition(func(qx, qz int32) [6]int64 {
		x, z := qx<<2, qz<<2
		return [6]int64{
			quantizeClimate(r.Temperature.Sample(c, x, 0, z)),
			quantizeClimate(r.Vegetation.Sample(c, x, 0, z)),
			quantizeClimate(r.Continents.Sample(c, x, 0, z)),
			quantizeClimate(r.Erosion.Sample(c, x, 0, z)),
			0,
			quantizeClimate(r.Ridges.Sample(c, x, 0, z)),
		}
	}, levelgen.OverworldSpawnTargets())
}

func (s *OverworldBiomeSource) At(qx, qy, qz int32) OverworldBiome {
	return s.NewSampler().At(qx, qy, qz)
}

func (s *OverworldBiomeSource) FillChunk(cx, cz int32, set func(x, y, z int32, b OverworldBiome)) {
	if s.fixed != nil {
		for x := range int32(4) {
			for y := range int32(96) {
				for z := range int32(4) {
					set(x, y, z, *s.fixed)
				}
			}
		}
		return
	}
	if len(s.checker) > 0 {
		for x := range int32(4) {
			for z := range int32(4) {
				b := checkerboardBiome(s.checker, s.checkerBits, cx*4+x, cz*4+z)
				for y := range int32(96) {
					set(x, y, z, b)
				}
			}
		}
		return
	}
	v := NewVolume(4, 96, 4, cx*16, -64, cz*16)
	v.StepX, v.StepY, v.StepZ = 4, 4, 4
	ctx := NewContext(nil)
	defer ctx.recycle()
	var values [6][]float32
	for i, sampler := range s.samplers() {
		values[i] = ctx.acquire(v.Size())
		sampler.SampleVolume(ctx, values[i], v)
	}
	search := s.climateIndex().NewSearch()
	for section := range int32(24) {
		for x := range int32(4) {
			for y := section * 4; y < section*4+4; y++ {
				for z := range int32(4) {
					i := v.Index(x, y, z)
					set(x, y, z, OverworldBiome(search.Find(climateTarget(&values, i))))
				}
			}
		}
	}
	for _, buf := range values {
		ctx.release(buf)
	}
}

func (s *OverworldBiomeSource) samplers() [6]Sampler {
	return [...]Sampler{s.router.Temperature, s.router.Vegetation, s.router.Continents, s.router.Erosion, s.router.Depth, s.router.Ridges}
}

func climateTarget(values *[6][]float32, i int32) [6]int64 {
	var target [6]int64
	for axis := range target {
		target[axis] = quantizeClimate(values[axis][i])
	}
	return target
}

func (s *OverworldBiomeSource) AllInQuartBox(x0, x1, y0, y1, z0, z1 int32, ok func(OverworldBiome) bool) bool {
	if !ok(s.At(x0, y0, z0)) {
		return false
	}
	if s.fixed != nil {
		return true
	}
	if len(s.checker) > 0 {
		for qz := z0; qz <= z1; qz++ {
			for qx := x0; qx <= x1; qx++ {
				if !ok(checkerboardBiome(s.checker, s.checkerBits, qx, qz)) {
					return false
				}
			}
		}
		return true
	}
	v := NewVolume(1, y1-y0+1, 1, 0, y0<<2, 0)
	v.StepY = 4
	ctx := NewContext(nil)
	defer ctx.recycle()
	var values [6][]float32
	samplers := s.samplers()
	for i := range values {
		values[i] = ctx.acquire(v.Size())
	}
	defer func() {
		for _, buf := range values {
			ctx.release(buf)
		}
	}()
	index := s.climateIndex()
	for qz := z0; qz <= z1; qz++ {
		for qx := x0; qx <= x1; qx++ {
			v.MinX, v.MinZ = qx<<2, qz<<2
			for i, sampler := range samplers {
				sampler.SampleVolume(ctx, values[i], v)
			}
			first := int32(0)
			if qz == z0 && qx == x0 {
				first = 1
			}
			for y := first; y < v.SizeY; y++ {
				if !ok(OverworldBiome(index.NewSearch().Find(climateTarget(&values, y)))) {
					return false
				}
			}
		}
	}
	return true
}
