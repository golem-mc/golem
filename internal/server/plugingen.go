package server

import (
	"log/slog"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/plugin"
	"github.com/golem-mc/golem/registry"
)

// Generation workers may access only their own chunk and must avoid the tick-bound API.
type pluginGenerator struct {
	gen        plugin.Generator
	seed       int64
	minY       int
	height     int
	seaLevel   int32
	dimensionN string
}

func (g *pluginGenerator) SeaLevel() int32 { return g.seaLevel }

// Population is clipped to its own chunk because generation has no neighbour status.
func (g *pluginGenerator) Generate(c *world.Chunk) {
	pos := plugin.ChunkPos{X: int(c.X()), Z: int(c.Z())}
	g.guard("Generate", pos, func() {
		g.gen.Generate(pluginChunkWriter{c: c, pos: pos, minY: g.minY, height: g.height}, g.random(c))
	})
	g.guard("Populate", pos, func() {
		g.gen.Populate(pluginRegionWriter{c: c}, pos, g.random(c))
	})
}

func (g *pluginGenerator) guard(stage string, pos plugin.ChunkPos, f func()) {
	defer func() {
		if r := recover(); r != nil {
			slog.Error("plugin generator panicked", "stage", stage, "dimension", g.dimensionN, "x", pos.X, "z", pos.Z, "panic", r)
		}
	}()
	f()
}

func (g *pluginGenerator) random(c *world.Chunk) plugin.Random {
	r := levelgen.NewXoroshiroRandom(g.seed)
	a, b := r.NextLong(), r.NextLong()
	r.SetSeed(int64(c.X())*a ^ int64(c.Z())*b ^ g.seed)
	return pluginRandom{r}
}

type pluginRandom struct {
	r *levelgen.XoroshiroRandomSource
}

func (p pluginRandom) Int(n int) int {
	if n <= 0 {
		return 0
	}
	return int(p.r.NextIntN(int32(min(n, 1<<31-1))))
}
func (p pluginRandom) Int64() int64     { return p.r.NextLong() }
func (p pluginRandom) Float64() float64 { return p.r.NextDouble() }
func (p pluginRandom) Bool() bool       { return p.r.NextBoolean() }

type pluginChunkWriter struct {
	c            *world.Chunk
	pos          plugin.ChunkPos
	minY, height int
}

func (w pluginChunkWriter) Pos() plugin.ChunkPos { return w.pos }
func (w pluginChunkWriter) MinY() int            { return w.minY }
func (w pluginChunkWriter) Height() int          { return w.height }
func (w pluginChunkWriter) Set(x, y, z int, s plugin.BlockState) {
	w.c.SetBlock(int32(x), int32(y), int32(z), uint16(s))
}
func (w pluginChunkWriter) Get(x, y, z int) plugin.BlockState {
	return plugin.BlockState(w.c.BlockAt(int32(x), int32(y), int32(z)))
}
func (w pluginChunkWriter) SetBiome(x, y, z int, b registry.Biome) {
	w.c.SetCellBiome(int32(x), int32(y), int32(z), int32(b))
}

type pluginRegionWriter struct{ c *world.Chunk }

func (w pluginRegionWriter) local(pos plugin.BlockPos) (x, z int32, ok bool) {
	x, z = int32(pos.X)-w.c.X()<<4, int32(pos.Z)-w.c.Z()<<4
	return x, z, x >= 0 && x < 16 && z >= 0 && z < 16
}
func (w pluginRegionWriter) Set(pos plugin.BlockPos, s plugin.BlockState) {
	if x, z, ok := w.local(pos); ok {
		w.c.SetBlock(x, int32(pos.Y), z, uint16(s))
	}
}
func (w pluginRegionWriter) Get(pos plugin.BlockPos) plugin.BlockState {
	if x, z, ok := w.local(pos); ok {
		return plugin.BlockState(w.c.BlockAt(x, int32(pos.Y), z))
	}
	return plugin.DefaultState(registry.BlockAir)
}
func (w pluginRegionWriter) Biome(pos plugin.BlockPos) registry.Biome {
	x, z, _ := w.local(pos)
	return registry.Biome(w.c.BiomeAt(min(max(x, 0), 15), int32(pos.Y), min(max(z, 0), 15)))
}
