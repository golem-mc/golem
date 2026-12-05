package world

import (
	"math"
	"runtime"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

const (
	netherBottom    = 0
	netherTop       = 128
	netherLavaLevel = netherSeaLevel - 1

	netherSeaLevel = 32
)

const (
	netherVineAgeMin = 17
	netherVineHeads  = 9
)

type NetherGenerator struct {
	seed     int64
	state    *terrain.RandomState
	zoomSeed int64

	shapers      chan struct{}
	placed       []netherPlaced
	fortress     startCells[levelgen.FortressStart]
	bastion      startCells[jigsawStart]
	fossil       startCells[fossilStart]
	portals      startCells[ruinedPortal]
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
	g.initStartCells()
	return g
}

func (g *NetherGenerator) SeaLevel() int32 {
	return netherSeaLevel
}

func (g *NetherGenerator) Generate(c *Chunk) {
	g.terrainOf(c.x, c.z, nil).restore(c)
	q := g.quartBiomes(c.x, c.z)
	g.fillBiomes(c, &q)
	g.saveStructures(c)
	g.decorateNether(c)
}

func (*NetherGenerator) isAir(state uint16) bool {
	return state == airState || state == registry.BlockCaveAir.DefaultState()
}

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

type netherQuarts [6][6]levelgen.NetherBiome

func (g *NetherGenerator) quartBiomes(cx, cz int32) netherQuarts {
	var q netherQuarts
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

func (g *NetherGenerator) biomeAt(pos [3]float64) registry.Biome {
	qx, qy, qz := levelgen.ZoomedQuart(g.zoomSeed, int32(math.Floor(pos[0])), int32(math.Floor(pos[1])), int32(math.Floor(pos[2])))
	return registry.Biome(g.biomes[terrain.NetherBiomeAt(g.state.Router, qx, qy, qz)])
}
