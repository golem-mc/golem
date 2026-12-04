package world

import (
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

var netherMaterialStates = [256]uint16{
	terrain.Air:             airState,
	terrain.Lava:            registry.BlockLava.DefaultState(),
	terrain.Netherrack:      registry.BlockNetherrack.DefaultState(),
	terrain.Bedrock:         registry.BlockBedrock.DefaultState(),
	terrain.Basalt:          registry.BlockBasalt.DefaultState(),
	terrain.Blackstone:      registry.BlockBlackstone.DefaultState(),
	terrain.SoulSand:        registry.BlockSoulSand.DefaultState(),
	terrain.SoulSoil:        registry.BlockSoulSoil.DefaultState(),
	terrain.Gravel:          registry.BlockGravel.DefaultState(),
	terrain.WarpedWartBlock: registry.BlockWarpedWartBlock.DefaultState(),
	terrain.WarpedNylium:    registry.BlockWarpedNylium.DefaultState(),
	terrain.NetherWartBlock: registry.BlockNetherWartBlock.DefaultState(),
	terrain.CrimsonNylium:   registry.BlockCrimsonNylium.DefaultState(),
}

type netherMaterialBiomes struct {
	g        *NetherGenerator
	quarts   *netherQuarts
	qx0, qz0 int32
}

func (b netherMaterialBiomes) Index(path string) int {
	r, _ := registry.Get("minecraft:worldgen/biome")
	return int(r.ID("minecraft:" + path))
}
func (b netherMaterialBiomes) At(x, y, z int32) int {
	px, pz := (x-2)>>2-b.qx0, (z-2)>>2-b.qz0
	q := b.quarts
	if biome := q[px][pz]; biome == q[px+1][pz] && biome == q[px][pz+1] && biome == q[px+1][pz+1] {
		return int(b.g.biomes[biome])
	}
	qx, _, qz := levelgen.ZoomedQuart(b.g.zoomSeed, x, y, z)
	return int(b.g.biomes[q[qx-b.qx0][qz-b.qz0]])
}
func (netherMaterialBiomes) Temperature(_ int, _, _, _, _ int32) float32 { return 2 }
func (g *NetherGenerator) terrainBiomes(q *netherQuarts, cx, cz int32, carve bool) terrain.TerrainBiomes {
	b := netherMaterialBiomes{g, q, cx*4 - 1, cz*4 - 1}
	return terrain.TerrainBiomes{Surface: b, Carving: b, Carvers: func(int32, int32) []terrain.Carver {
		if carve {
			return terrain.NetherCarvers
		}
		return nil
	}}
}

var netherProtoChunks = sync.Pool{New: func() any {
	return terrain.NewProtoChunk(0, 256, terrain.Netherrack)
}}

// buildTerrain fills, surfaces and optionally carves a chunk with one noise context.
// vanilla: NoiseBasedChunkGenerator.buildTerrain
func (g *NetherGenerator) buildTerrain(c *Chunk, carve bool) {
	chunk := netherProtoChunks.Get().(*terrain.ProtoChunk)
	defer netherProtoChunks.Put(chunk)
	chunk.Reset()
	q := g.quartBiomes(c.x, c.z)
	mask := g.state.BuildTerrain(chunk, c.x, c.z, g.fossilBeardifier(c.x, c.z), g.terrainBiomes(&q, c.x, c.z, carve))
	mask.Recycle()
	c.fillFromProto(chunk, &netherMaterialStates, false)
	g.fillBiomes(c, &q)
}
