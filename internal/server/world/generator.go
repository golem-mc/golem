package world

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

type Generator interface {
	Generate(c *Chunk)
	SeaLevel() int32
}

type EntityGenerator interface {
	GeneratedEntities(pos ChunkPos) []nbt.Compound
}

type flatLayer struct {
	state  uint16
	height int32
}

type FlatGenerator struct {
	biome            int32
	biomeName        string
	layers           []flatLayer
	structureSets    []string
	allStructureSets bool
	features, lakes  bool
	bonusChest       bool

	seed     int64
	deferred bool
}

type seedSource interface {
	generatorSeed() (seed int64, deferred bool)
	setGeneratorSeed(seed int64)
}

func (g *OverworldGenerator) generatorSeed() (int64, bool) { return g.seed, g.deferred }
func (g *OverworldGenerator) setGeneratorSeed(seed int64)  { g.setSeed(seed) }
func (g *FlatGenerator) generatorSeed() (int64, bool)      { return g.seed, g.deferred }
func (g *FlatGenerator) setGeneratorSeed(seed int64)       { g.seed, g.deferred = seed, false }

func newFlatGenerator(biome string, layers []flatLayer) *FlatGenerator {
	return &FlatGenerator{
		biome:     registry.MustID("minecraft:worldgen/biome", biome),
		biomeName: biome,
		layers:    layers,
	}
}

func flatBiome(name string) string {
	if r, ok := registry.Get("minecraft:worldgen/biome"); ok && r.ID(name) >= 0 {
		return name
	}
	return "minecraft:plains"
}

func NewFlatGenerator() *FlatGenerator {
	return newFlatGenerator("minecraft:plains", []flatLayer{
		{state: stoneState, height: GroundLevel - worldMinY},
	})
}

func (g *FlatGenerator) SetSeed(seed int64) { g.setGeneratorSeed(seed) }

func NewVanillaFlatGenerator() *FlatGenerator {
	g := newFlatGenerator("minecraft:plains", []flatLayer{
		{state: registry.BlockBedrock.DefaultState(), height: 1},
		{state: registry.BlockDirt.DefaultState(), height: 2},
		{state: registry.BlockGrassBlock.DefaultState(), height: 1},
	})
	g.structureSets = []string{"minecraft:strongholds", "minecraft:villages"}
	return g
}

func (g *FlatGenerator) decorates() bool {
	return g.allStructureSets || len(g.structureSets) > 0 || g.features || g.lakes
}

func (g *FlatGenerator) Generate(c *Chunk) {
	c.SetBiome(g.biome)
	g.fillLayers(c, false)
}

func (g *FlatGenerator) fillLayers(c *Chunk, baseOnly bool) {
	y := int32(worldMinY)
	for _, l := range g.layers {
		if !baseOnly || inFlatBase(l.state) {
			c.Fill(y, y+l.height, l.state)
		}
		y += l.height
	}
}

func inFlatBase(state uint16) bool {
	return motionBlockingByState[state]
}

func (g *FlatGenerator) surfaceY() int32 {
	y, top := int32(worldMinY), int32(worldMinY-1)
	for _, l := range g.layers {
		y += l.height
		if inFlatBase(l.state) {
			top = y - 1
		}
	}
	return min(top, worldMinY+worldHeight-1)
}

func (g *FlatGenerator) baseLayerAt(y int32) uint16 {
	bottom := int32(worldMinY)
	for _, l := range g.layers {
		if y >= bottom && y < bottom+l.height {
			if !inFlatBase(l.state) {
				return airState
			}
			return l.state
		}
		bottom += l.height
	}
	return airState
}

func (g *FlatGenerator) SeaLevel() int32 {
	return flatSeaLevel
}

func (g *FlatGenerator) spawnY() int32 {
	y := int32(worldMinY)
	for _, l := range g.layers {
		y += l.height
	}
	return min(y, worldMinY+worldHeight)
}

type ProtoGenerator interface {
	OpenProtos(dir string)
	FlushProtos()
}

func (g *FlatGenerator) EnableBonusChest() { g.bonusChest = true }
