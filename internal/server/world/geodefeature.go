package world

import (
	"math"
	"sync"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

// geodeDirections are Direction.values() in order, the order a crystal tries
// its budding cell's neighbours.
var geodeDirections = [6]struct {
	d      [3]int32
	facing string
}{{[3]int32{0, -1, 0}, "down"}, {[3]int32{0, 1, 0}, "up"}, {[3]int32{0, 0, -1}, "north"},
	{[3]int32{0, 0, 1}, "south"}, {[3]int32{-1, 0, 0}, "west"}, {[3]int32{1, 0, 0}, "east"}}

// geodeConfig holds the decoded GeodeFeature parameters.
// vanilla: GeodeFeature.CODEC
type geodeConfig struct {
	filling, innerLayer, alternateInnerLayer, middleLayer, outerLayer stateProvider
	innerPlacements                                                   []uint16
	cannotReplace, invalidBlocks                                      func(registry.Block) bool

	layerFilling, layerInner, layerMiddle, layerOuter float64
	crackChance, crackBase                            float64
	crackPointOffset                                  int32

	usePotentialPlacementsChance     float64
	useAlternateLayer0Chance         float64
	placementsRequireLayer0Alternate bool
	outerWallDistance                intProvider
	outerWallMax                     int32
	distributionPoints               intProvider
	pointOffset                      intProvider
	minGenOffset, maxGenOffset       int32
	noiseMultiplier                  float64
	invalidBlocksThreshold           int32
}

var amethystGeodeConfig = sync.OnceValue(func() *geodeConfig {
	constState := func(s uint16) stateProvider {
		return func(*decorRegion, [3]int32) uint16 { return s }
	}
	return &geodeConfig{
		filling:             constState(airState),
		innerLayer:          constState(registry.BlockAmethystBlock.DefaultState()),
		alternateInnerLayer: constState(registry.BlockBuddingAmethyst.DefaultState()),
		middleLayer:         constState(registry.BlockCalcite.DefaultState()),
		outerLayer:          constState(registry.BlockSmoothBasalt.DefaultState()),
		innerPlacements: []uint16{
			registry.BlockSmallAmethystBud.DefaultState(),
			registry.BlockMediumAmethystBud.DefaultState(),
			registry.BlockLargeAmethystBud.DefaultState(),
			registry.BlockAmethystCluster.DefaultState(),
		},
		cannotReplace:                    func(b registry.Block) bool { return b.InTag(registry.TagIDFeaturesCannotReplace) },
		invalidBlocks:                    func(b registry.Block) bool { return b.InTag(registry.TagIDGeodeInvalidBlocks) },
		layerFilling:                     1.7,
		layerInner:                       2.2,
		layerMiddle:                      3.2,
		layerOuter:                       4.2,
		crackChance:                      0.95,
		crackBase:                        2.0,
		crackPointOffset:                 2,
		usePotentialPlacementsChance:     0.35,
		useAlternateLayer0Chance:         0.083,
		placementsRequireLayer0Alternate: true,
		outerWallDistance:                func(rng *levelgen.WorldgenRandom) int32 { return rng.NextIntN(3) + 4 },
		outerWallMax:                     6,
		distributionPoints:               func(rng *levelgen.WorldgenRandom) int32 { return rng.NextIntN(2) + 3 },
		pointOffset:                      func(rng *levelgen.WorldgenRandom) int32 { return rng.NextIntN(2) + 1 },
		minGenOffset:                     -16,
		maxGenOffset:                     16,
		noiseMultiplier:                  0.05,
		invalidBlocksThreshold:           1,
	}
})

// geodeFeature reads GeodeFeature.CODEC.
// vanilla: GeodeFeature.CODEC, GeodeBlockSettings.CODEC, GeodeLayerSettings.CODEC, GeodeCrackSettings.CODEC
func geodeFeature(cfg jobj) featureFn {
	jonly(cfg, "blocks", "layers", "crack",
		"use_potential_placements_chance", "use_alternate_layer0_chance", "placements_require_layer0_alternate",
		"outer_wall_distance", "distribution_points", "point_offset",
		"min_gen_offset", "max_gen_offset", "noise_multiplier", "invalid_blocks_threshold")

	doubleIn := func(o jobj, key string, def, lo, hi float64) float64 {
		v := def
		if o.has(key) {
			v = o.num(key)
		}
		if v < lo || v > hi {
			modelFail("geode: %s out of range [%g, %g]", key, lo, hi)
		}
		return v
	}

	blocks := cfg.obj("blocks")
	jonly(blocks, "filling_provider", "inner_layer_provider", "alternate_inner_layer_provider",
		"middle_layer_provider", "outer_layer_provider", "inner_placements", "cannot_replace", "invalid_blocks")
	rawPlacements := blocks.arr("inner_placements")
	if len(rawPlacements) == 0 {
		modelFail("geode: inner_placements must not be empty")
	}
	innerPlacements := make([]uint16, len(rawPlacements))
	for i, raw := range rawPlacements {
		innerPlacements[i] = compileBlockState(raw)
	}
	if !blocks.has("cannot_replace") {
		modelFail("geode: missing cannot_replace")
	}
	if !blocks.has("invalid_blocks") {
		modelFail("geode: missing invalid_blocks")
	}

	layers := cfg.obj("layers")
	jonly(layers, "filling", "inner_layer", "middle_layer", "outer_layer")

	crack := cfg.obj("crack")
	jonly(crack, "generate_crack_chance", "base_crack_size", "crack_point_offset")
	crackOffset := crack.integerOr("crack_point_offset", 2)
	if crackOffset < 0 || crackOffset > 10 {
		modelFail("geode: crack_point_offset out of range [0, 10]")
	}

	requireAlt := true
	if cfg.has("placements_require_layer0_alternate") {
		requireAlt = cfg.flag("placements_require_layer0_alternate")
	}
	outerWall := func(rng *levelgen.WorldgenRandom) int32 { return rng.NextIntN(2) + 4 }
	outerWallMax := int32(5)
	if cfg.has("outer_wall_distance") {
		outerWall = compileIntIn(cfg["outer_wall_distance"], 1, 20)
		_, outerWallMax = intProviderRange(cfg["outer_wall_distance"])
	}
	distPoints := func(rng *levelgen.WorldgenRandom) int32 { return rng.NextIntN(2) + 3 }
	if cfg.has("distribution_points") {
		distPoints = compileIntIn(cfg["distribution_points"], 1, 20)
	}
	pointOffset := func(rng *levelgen.WorldgenRandom) int32 { return rng.NextIntN(2) + 1 }
	if cfg.has("point_offset") {
		pointOffset = compileIntIn(cfg["point_offset"], 0, 10)
	}

	c := &geodeConfig{
		filling:                          compileState(blocks["filling_provider"]),
		innerLayer:                       compileState(blocks["inner_layer_provider"]),
		alternateInnerLayer:              compileState(blocks["alternate_inner_layer_provider"]),
		middleLayer:                      compileState(blocks["middle_layer_provider"]),
		outerLayer:                       compileState(blocks["outer_layer_provider"]),
		innerPlacements:                  innerPlacements,
		cannotReplace:                    blockSetOf(blocks["cannot_replace"]),
		invalidBlocks:                    blockSetOf(blocks["invalid_blocks"]),
		layerFilling:                     doubleIn(layers, "filling", 1.7, 0.01, 50.0),
		layerInner:                       doubleIn(layers, "inner_layer", 2.2, 0.01, 50.0),
		layerMiddle:                      doubleIn(layers, "middle_layer", 3.2, 0.01, 50.0),
		layerOuter:                       doubleIn(layers, "outer_layer", 4.2, 0.01, 50.0),
		crackChance:                      doubleIn(crack, "generate_crack_chance", 1.0, 0.0, 1.0),
		crackBase:                        doubleIn(crack, "base_crack_size", 2.0, 0.0, 5.0),
		crackPointOffset:                 crackOffset,
		usePotentialPlacementsChance:     doubleIn(cfg, "use_potential_placements_chance", 0.35, 0.0, 1.0),
		useAlternateLayer0Chance:         doubleIn(cfg, "use_alternate_layer0_chance", 0.0, 0.0, 1.0),
		placementsRequireLayer0Alternate: requireAlt,
		outerWallDistance:                outerWall,
		outerWallMax:                     outerWallMax,
		distributionPoints:               distPoints,
		pointOffset:                      pointOffset,
		minGenOffset:                     cfg.integerOr("min_gen_offset", -16),
		maxGenOffset:                     cfg.integerOr("max_gen_offset", 16),
		noiseMultiplier:                  doubleIn(cfg, "noise_multiplier", 0.05, 0.0, 1.0),
		invalidBlocksThreshold:           cfg.integer("invalid_blocks_threshold"),
	}
	return func(r *decorRegion, p [3]int32) bool { return r.placeGeodeConfig(p, c) }
}

// geodeNoise is the parity NormalNoise(-4, 1.0) a geode roughens its shells
// with, built from the world seed through LegacyRandomSource.
// vanilla: GeodeFeature.NOISE_PARAMETERS
func (r *decorRegion) geodeNoise() *terrain.NoiseStack {
	if r.geode == nil {
		r.geode = terrain.NewParityNormalNoise(-4, 1.0).Create(levelgen.NewLegacyRandom(r.worldSeed))
	}
	return r.geode
}

// placeGeode is GeodeFeature with the amethyst_geode configuration.
// vanilla: GeodeFeature.place
func (r *decorRegion) placeGeode(p [3]int32) bool {
	return r.placeGeodeConfig(p, amethystGeodeConfig())
}

// placeGeodeConfig places a geode with the given configuration.
// vanilla: GeodeFeature.place
func (r *decorRegion) placeGeodeConfig(p [3]int32, cfg *geodeConfig) bool {
	rng := r.rng
	ox, oy, oz := p[0], p[1], p[2]
	numPoints := cfg.distributionPoints(rng)
	noise := r.geodeNoise()
	adjust := float64(numPoints) / float64(cfg.outerWallMax)
	innerAir := 1 / math.Sqrt(cfg.layerFilling)
	innermost := 1 / math.Sqrt(cfg.layerInner+adjust)
	innerCrust := 1 / math.Sqrt(cfg.layerMiddle+adjust)
	outerCrust := 1 / math.Sqrt(cfg.layerOuter+adjust)
	extra := 0.0
	if numPoints > 3 {
		extra = adjust
	}
	crackSize := 1 / math.Sqrt(cfg.crackBase+rng.NextDouble()/2+extra)
	hasCrack := float64(rng.NextFloat()) < cfg.crackChance

	type point struct {
		x, y, z int32
		offset  float64
	}
	points := make([]point, 0, numPoints)
	invalid := int32(0)
	for range numPoints {
		x := ox + cfg.outerWallDistance(rng)
		y := oy + cfg.outerWallDistance(rng)
		z := oz + cfg.outerWallDistance(rng)
		state := r.get(x, y, z)
		if (r.src.isAir(state) || cfg.invalidBlocks(registry.BlockOf(state))) && func() bool { invalid++; return invalid > cfg.invalidBlocksThreshold }() {
			return false
		}
		points = append(points, point{x, y, z, float64(cfg.pointOffset(rng))})
	}
	var crackPoints [3][3]int32
	if hasCrack {
		n := numPoints*2 + 1
		var dx, dz int32
		switch rng.NextIntN(4) {
		case 0:
			dx = n
		case 1:
			dz = n
		case 2:
			dx, dz = n, n
		}
		crackPoints = [3][3]int32{{ox + dx, oy + 7, oz + dz}, {ox + dx, oy + 5, oz + dz}, {ox + dx, oy + 1, oz + dz}}
	}

	set := func(x, y, z int32, state uint16) {
		if !cfg.cannotReplace(registry.BlockOf(r.get(x, y, z))) {
			r.set(x, y, z, state)
		}
	}
	distSq := func(x, y, z int32, px, py, pz int32) float64 {
		dx, dy, dz := float64(x-px), float64(y-py), float64(z-pz)
		return dx*dx + dy*dy + dz*dz
	}
	var crystals [][3]int32
	// BlockPos.betweenClosed: x fastest, then y, then z.
	for z := oz + cfg.minGenOffset; z <= oz+cfg.maxGenOffset; z++ {
		for y := oy + cfg.minGenOffset; y <= oy+cfg.maxGenOffset; y++ {
			for x := ox + cfg.minGenOffset; x <= ox+cfg.maxGenOffset; x++ {
				wobble := float64(noise.Get3D(float64(x), float64(y), float64(z))) * cfg.noiseMultiplier
				shell := 0.0
				for _, pt := range points {
					shell += 1/math.Sqrt(distSq(x, y, z, pt.x, pt.y, pt.z)+pt.offset) + wobble
				}
				if shell < outerCrust {
					continue
				}
				pos := [3]int32{x, y, z}
				if shell >= innerAir {
					set(x, y, z, cfg.filling(r, pos))
					continue
				}
				if hasCrack {
					crack := 0.0
					for _, c := range crackPoints {
						crack += 1/math.Sqrt(distSq(x, y, z, c[0], c[1], c[2])+float64(cfg.crackPointOffset)) + wobble
					}
					if crack >= crackSize {
						set(x, y, z, airState)
						for _, dir := range geodeDirections {
							ax, ay, az := x+dir.d[0], y+dir.d[1], z+dir.d[2]
							if blocklogic.FluidOf(r.get(ax, ay, az)).Kind != blocklogic.FluidNone {
								r.scheduleFluidTick(ax, ay, az)
							}
						}
						continue
					}
				}
				switch {
				case shell >= innermost:
					alt := float64(rng.NextFloat()) < cfg.useAlternateLayer0Chance
					if alt {
						set(x, y, z, cfg.alternateInnerLayer(r, pos))
					} else {
						set(x, y, z, cfg.innerLayer(r, pos))
					}
					if (!cfg.placementsRequireLayer0Alternate || alt) && float64(rng.NextFloat()) < cfg.usePotentialPlacementsChance {
						crystals = append(crystals, pos)
					}
				case shell >= innerCrust:
					set(x, y, z, cfg.middleLayer(r, pos))
				default:
					set(x, y, z, cfg.outerLayer(r, pos))
				}
			}
		}
	}
	for _, c := range crystals {
		blockState := cfg.innerPlacements[rng.NextIntN(int32(len(cfg.innerPlacements)))]
		for _, dir := range geodeDirections {
			if next, ok := registry.WithProp(blockState, registry.PropFacing, dir.facing); ok {
				blockState = next
			}
			px, py, pz := c[0]+dir.d[0], c[1]+dir.d[1], c[2]+dir.d[2]
			here := r.get(px, py, pz)
			if next, ok := registry.WithBool(blockState, registry.PropWaterlogged, blocklogic.FluidOf(here).IsSource()); ok {
				blockState = next
			}
			if !r.src.isAir(here) && (registry.BlockOf(here) != registry.BlockWater || !blocklogic.FluidOf(here).IsFullWater()) {
				continue
			}
			set(px, py, pz, blockState)
			break
		}
	}
	return true
}

// scheduleFluidTick records a fluid tick at a block inside the decorated 3x3.
// vanilla: WorldGenRegion.scheduleTick
func (r *decorRegion) scheduleFluidTick(x, y, z int32) {
	if y < r.minY || y >= r.minY+r.height || absInt32(x>>4-r.nx) > 1 || absInt32(z>>4-r.nz) > 1 {
		return
	}
	ps := r.protoAt(x, z)
	ps.sources = append(ps.sources, posKey{x & 15, y - r.minY, z & 15})
}
