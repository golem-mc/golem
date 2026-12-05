package world

import (
	"math"

	"github.com/golem-mc/golem/registry"
)

const (
	levelTypeDebug     = "minecraft:debug_all_block_states"
	debugGeneratorType = "minecraft:debug"

	debugBarrierY = 60
	debugGridY    = 70
	debugSeaLevel = 63
)

var DebugSpawn = SpawnPos{X: 0, Y: 80, Z: 0}

type DebugGenerator struct {
	biome    int32
	seed     int64
	deferred bool
}

var (
	debugGridWidth  = int32(math.Ceil(math.Sqrt(float64(registry.StateCount))))
	debugGridHeight = int32(math.Ceil(float64(registry.StateCount) / float64(debugGridWidth)))
)

func newDebugGenerator() *DebugGenerator {
	return &DebugGenerator{biome: int32(registry.BiomePlains)}
}

func (g *DebugGenerator) generatorSeed() (int64, bool) { return g.seed, g.deferred }
func (g *DebugGenerator) setGeneratorSeed(seed int64)  { g.seed, g.deferred = seed, false }

func (g *DebugGenerator) SeaLevel() int32 { return debugSeaLevel }

func (g *DebugGenerator) Generate(c *Chunk) {
	c.SetBiome(g.biome)
	for lx := range int32(16) {
		for lz := range int32(16) {
			x, z := c.x*16+lx, c.z*16+lz
			c.SetBlock(lx, debugBarrierY, lz, registry.BlockBarrier.DefaultState())
			c.SetBlock(lx, debugGridY, lz, DebugStateAt(x, z))
		}
	}
}

func DebugStateAt(x, z int32) uint16 {
	if x <= 0 || z <= 0 || x%2 == 0 || z%2 == 0 {
		return airState
	}
	x /= 2
	if x > debugGridWidth {
		return airState
	}
	z /= 2
	if z > debugGridHeight {
		return airState
	}
	index := x*debugGridWidth + z
	if index < 0 {
		index = -index
	}
	if int(index) >= registry.StateCount {
		return airState
	}
	return uint16(index)
}
