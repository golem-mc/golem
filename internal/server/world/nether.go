package world

import (
	"math"
	"runtime"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

// The nether generator: the noise router's density as netherrack with the lava
// sea below y 32, the five multi-noise biomes, the surface rule's bedrock floor
// and roof, soul sand valleys, basalt deltas and nylium, and the nether_cave
// carver, with vanilla's placed features on top (nether_features.go).
//
// The terrain fills y 0..127 of the 256-block dimension, like vanilla's; the
// rest stays air.
//
// Every feature is a pure function of the seed and world coordinates, so chunks
// generate on demand, in any order, identically after a restart.

// The nether's shape in blocks: the noise volume spans netherBottom to
// netherTop-1, and the lava sea fills every open block at or below
// netherLavaLevel, under the noise settings' sea level.
const (
	netherBottom    = 0
	netherTop       = 128
	netherLavaLevel = netherSeaLevel - 1

	// netherSeaLevel is the nether noise settings' sea level, one above the
	// lava ocean.
	// vanilla: NoiseGeneratorSettings.nether
	netherSeaLevel = 32
)

const (
	netherVineAgeMin = 17
	netherVineHeads  = 9
)

// NetherGenerator generates the seeded nether. It is not yet wired into the
// server's dimension handling; construct one directly.
type NetherGenerator struct {
	seed     int64
	state    *terrain.RandomState
	zoomSeed int64

	// shapers bounds the goroutines shaping neighbour terrain at once.
	shapers  chan struct{}
	placed   []netherPlaced
	fortress netherFortress
	bastion  netherBastion
	fossil   netherFossil
	portals  netherRuinedPortals
	// noStructures is generate-structures=false.
	noStructures bool
	mobFinalizer StructureMobFinalizer
	decorState

	weepingVineHeads [netherVineHeads]uint16
	biomes           [levelgen.BasaltDeltas + 1]int32
}

func NewNetherGenerator(seed int64) *NetherGenerator {
	g := &NetherGenerator{
		seed:     seed,
		state:    terrain.NewRandomState(terrain.Nether, seed),
		zoomSeed: levelgen.BiomeZoomSeed(seed),
		shapers:  make(chan struct{}, max(1, runtime.GOMAXPROCS(0)-2)),
	}

	for i := range g.weepingVineHeads {
		g.weepingVineHeads[i], _ = registry.WithInt(registry.BlockWeepingVines.DefaultState(), registry.PropAge, netherVineAgeMin+i)
	}

	mustBiome := func(name string) int32 {
		return registry.MustID("minecraft:worldgen/biome", name)
	}
	g.biomes = [...]int32{
		levelgen.NetherWastes:   mustBiome("minecraft:nether_wastes"),
		levelgen.SoulSandValley: mustBiome("minecraft:soul_sand_valley"),
		levelgen.CrimsonForest:  mustBiome("minecraft:crimson_forest"),
		levelgen.WarpedForest:   mustBiome("minecraft:warped_forest"),
		levelgen.BasaltDeltas:   mustBiome("minecraft:basalt_deltas"),
	}
	g.initNetherFeatures()
	g.initFortress()
	g.initBastion()
	g.initFossil()
	return g
}

// SeaLevel returns the nether's noise-settings sea level.
func (g *NetherGenerator) SeaLevel() int32 {
	return netherSeaLevel
}

// Generate fills a chunk with the nether: noise terrain, biomes, surface,
// carvers, features. The rest stays air.
func (g *NetherGenerator) Generate(c *Chunk) {
	g.buildTerrain(c, true)
	g.saveStructures(c)
	g.saveFossils(c)
	g.decorateNether(c)
}

// shapeTerrain builds the chunk up to its features: noise fill, biomes,
// surface.
// vanilla: NoiseBasedChunkGenerator.buildTerrain
func (g *NetherGenerator) shapeTerrain(c *Chunk) {
	g.buildTerrain(c, false)
}

func (*NetherGenerator) isAir(state uint16) bool {
	return state == airState || state == registry.BlockCaveAir.DefaultState()
}

// terrain fills the noise volume: netherrack where final density is above 0,
// else lava below netherSeaLevel and air above; the nether has no aquifer.
// beard adds the fossil beardifier; a structure's base column leaves it out.
// vanilla: NoiseBasedChunkGenerator.doFill, NoiseBasedChunkGenerator.createFluidPicker
func (g *NetherGenerator) terrain(c *Chunk, beard bool) {
	var b *terrain.Beardifier
	if beard {
		b = g.fossilBeardifier(c.x, c.z)
	}
	nc := terrain.NewNoiseChunk(g.state, b, g.state.ChunkVolume(c.x, c.z))
	defer nc.Recycle()
	density := nc.SampleDensity()
	defer nc.ReleaseDensity(density)
	netherrack, lava := registry.BlockNetherrack.DefaultState(), registry.BlockLava.DefaultState()
	nc.DoFill(density, func(x, y, z int32, s terrain.Substance) {
		switch s {
		case terrain.SubstanceDefault:
			c.SetBlock(x&15, y, z&15, netherrack)
		case terrain.SubstanceLava:
			c.SetBlock(x&15, y, z&15, lava)
		}
	})
}

// netherQuarts holds the noise biomes of the quart columns a chunk's blocks can
// zoom into: its 4x4 plus a ring of one, x-major from the first quart minus
// one. The nether's biome source reads no y.
type netherQuarts [6][6]levelgen.NetherBiome

// quartBiomes samples the biome source over a chunk's quarts and ring.
// vanilla: MultiNoiseBiomeSource.getNoiseBiome
func (g *NetherGenerator) quartBiomes(cx, cz int32) netherQuarts {
	var q netherQuarts
	// Keep the search candidate across the x-major, z-minor biome fill.
	// vanilla: LevelChunkSection.fillBiomesFromNoise, Climate.RTree.lastResult
	last := levelgen.NetherWastes
	c := terrain.NewUncachedContext()
	for i := range q {
		for j := range q[i] {
			q[i][j] = terrain.NetherBiomeAtContext(g.state.Router, c, cx*4-1+int32(i), 0, cz*4-1+int32(j), last)
			last = q[i][j]
		}
	}
	return q
}

// fillBiomes stores the noise biomes in every cell of the chunk.
// vanilla: ChunkAccess.fillBiomesFromNoise
func (g *NetherGenerator) fillBiomes(c *Chunk, q *netherQuarts) {
	c.SetBiome(g.biomes[q[1][1]])
	for i := range int32(4) {
		for j := range int32(4) {
			b := g.biomes[q[i+1][j+1]]
			if b == c.biome {
				continue
			}
			for y := int32(worldMinY); y < worldMinY+worldHeight; y += 4 {
				c.SetCellBiome(i*4, y, j*4, b)
			}
		}
	}
}

// biomeAt is the biome BiomeManager.getBiome reads at the block holding pos.
func (g *NetherGenerator) biomeAt(pos [3]float64) registry.Biome {
	qx, qy, qz := levelgen.ZoomedQuart(g.zoomSeed, int32(math.Floor(pos[0])), int32(math.Floor(pos[1])), int32(math.Floor(pos[2])))
	return registry.Biome(g.biomes[terrain.NetherBiomeAt(g.state.Router, qx, qy, qz)])
}

// regionAt is the column's quart noise biome, for the features' biome filters.
func (g *NetherGenerator) regionAt(x, z int32) int32 {
	return g.biomes[terrain.NetherBiomeAt(g.state.Router, x>>2, 0, z>>2)]
}
