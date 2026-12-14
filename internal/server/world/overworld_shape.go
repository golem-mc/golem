package world

import (
	"sync"

	"github.com/golem-mc/golem/internal/server/world/terrain"
)

type columnHeights = [sectionSize][sectionSize]int32

const heightsCacheMax = 4096

type overworldMaterialChunk struct {
	*terrain.ProtoChunk
	chunk *Chunk
}

func (c overworldMaterialChunk) MarkPosForPostProcessing(x, y, z int32) {
	c.chunk.scheduleGenerated(x&15, y, z&15)
}

var protoChunks = sync.Pool{New: func() any {
	return terrain.NewProtoChunk(worldMinY, worldHeight, terrain.Stone)
}}

func (g *OverworldGenerator) fillTerrain(c *Chunk) {
	if g.flat != nil {
		g.flat.fillLayers(c, true)
		return
	}
	var proto *terrain.ProtoChunk
	if g.state.MinY == worldMinY && g.state.Height == worldHeight {
		proto = protoChunks.Get().(*terrain.ProtoChunk)
		defer protoChunks.Put(proto)
		proto.Reset()
	} else {
		proto = terrain.NewProtoChunk(g.state.MinY, g.state.Height, terrain.Stone)
	}
	chunk := overworldMaterialChunk{proto, c}
	mask := g.state.BuildTerrain(chunk, c.x, c.z, g.beardifierAt(c.x, c.z), g.terrainBiomes(c.x, c.z))
	mask.Recycle()
	c.fillFromProto(proto, &g.materialStates, true)
}

func (g *OverworldGenerator) chunkHeights(cx, cz int32) *columnHeights {
	key := [2]int32{cx, cz}
	g.heightsMu.Lock()
	h := g.heights[key]
	g.heightsMu.Unlock()
	if h != nil {
		return h
	}
	minY := g.minY()
	var heights columnHeights
	for x := range heights {
		for z := range heights[x] {
			heights[x][z] = minY
		}
	}
	nc := terrain.NewNoiseChunk(g.state, nil, g.state.ChunkVolume(cx, cz))
	defer nc.Recycle()
	density := nc.SampleDensity()
	defer nc.ReleaseDensity(density)
	nc.DoFill(density, func(x, y, z int32, s terrain.Substance) {
		if s == terrain.SubstanceDefault {
			heights[x&15][z&15] = max(heights[x&15][z&15], y)
		}
	})
	for x := range heights {
		for z := range heights[x] {
			heights[x][z] = max(heights[x][z], minY)
		}
	}
	return g.storeHeights(cx, cz, heights)
}

func (g *OverworldGenerator) storeHeights(cx, cz int32, heights columnHeights) *columnHeights {
	g.heightsMu.Lock()
	defer g.heightsMu.Unlock()
	if len(g.heights) >= heightsCacheMax {
		clear(g.heights)
	}
	g.heights[[2]int32{cx, cz}] = &heights
	return &heights
}

func (g *OverworldGenerator) height(x, z int32) int32 {
	if g.liveHeight != nil {
		return g.liveHeight(x, z)
	}
	if g.flat != nil {
		return g.flat.surfaceY()
	}
	return g.chunkHeights(ChunkOf(float64(x)), ChunkOf(float64(z)))[x&15][z&15]
}

func (g *OverworldGenerator) columnHeight(x, z int32) int32 {
	if g.liveHeight != nil {
		return g.liveHeight(x, z)
	}
	if g.flat != nil {
		return g.flat.surfaceY()
	}
	g.heightsMu.Lock()
	h := g.heights[[2]int32{ChunkOf(float64(x)), ChunkOf(float64(z))}]
	g.heightsMu.Unlock()
	if h != nil {
		return h[x&15][z&15]
	}
	return max(g.state.TopDefaultY(x, z), g.minY())
}
