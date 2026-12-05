package world

import (
	"unsafe"

	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

func (s *section) load(i int) uint16 {
	if b := s.blocks.Load(); b != nil {
		return b.load(i)
	}
	return s.fill
}

func statePropsOf(state uint16) string {
	_, props, ok := registry.BlockStateName(state)
	if !ok {
		return ""
	}
	return props
}

func registryStateName(state uint16) string {
	name, _, ok := registry.BlockStateName(state)
	if !ok {
		return ""
	}
	return name
}

func (s *decorProtoStore) drop(pos ChunkPos) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.dropLocked(pos)
}

func (s *decorProtoStore) spill(pos ChunkPos) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.spillLocked(pos)
}

func writeGameRules(dir string, values *ruleValues) error {
	data := rulesToCompound(values)
	return writeSavedData(dir, gameRulesFile, data)
}

func (w *World) heightmapColumn(c *Chunk, lx, lz int32) (surface, motion, noLeaves int32) {
	return w.heightmapColumnBelow(c, lx, lz, w.heightmapTop(c))
}

func (g *OverworldGenerator) strongholdChunks() [][2]int32 {
	r := g.rings
	r.mu.Lock()
	defer r.mu.Unlock()
	g.layOut(r)
	for i := 0; i < len(r.starts); i += r.batch {
		g.resolve(r, indicesFrom(i, min(i+r.batch, len(r.starts))))
	}
	return r.chunks
}

func indicesFrom(lo, hi int) []int {
	out := make([]int, 0, hi-lo)
	for i := lo; i < hi; i++ {
		out = append(out, i)
	}
	return out
}

func (g *NetherGenerator) shapeTerrain(c *Chunk) {
	g.buildTerrain(c, false)
}

func (g *NetherGenerator) regionAt(x, z int32) int32 {
	return g.biomes[terrain.NetherBiomeAt(g.state.Router, x>>2, 0, z>>2)]
}

const noteBlockName = "minecraft:note_block"

const waterTop = SeaLevel - 1

func mustBlock(name string) registry.Block {
	b, ok := registry.BlockByName(name)
	if !ok {
		panic("world: unknown block " + name)
	}
	return b
}

func newSpreadContext(w fluidSpreadReader, x, y, z int32, kind fluidKind) spreadContext {
	var c spreadContext
	c.init(w, x, y, z, kind, currentFluidHoldFlags())
	return c
}

func (c *spreadContext) index(x, z int32) (int, bool) {
	dx, dz := x-c.ox+spreadReach, z-c.oz+spreadReach
	if uint32(dx) >= spreadSide || uint32(dz) >= spreadSide {
		return 0, false
	}
	return int(dz)*spreadSide + int(dx), true
}

func (c *spreadContext) cell(x, z int32) (state uint16, flags uint8) {
	i, ok := c.index(x, z)
	if !ok {
		state = c.w.BlockAt(x, c.y, z)
		return state, c.cellFlags(state)
	}
	if c.flags[i]&cellKnown == 0 {
		c.load(i)
	}
	return c.states[i], c.flags[i] & (cellEnterable | cellEmptyShape | cellFullShape)
}

func (c *spreadContext) state(x, z int32) uint16 {
	state, _ := c.cell(x, z)
	return state
}

func (c *spreadContext) isHole(x, z int32) bool {
	i, ok := c.index(x, z)
	if !ok {
		return isWaterHole(c.state(x, z), c.w.BlockAt(x, c.y-1, z), c.flowingType, c.holdFlags)
	}
	if c.flags[i]&cellKnown == 0 {
		c.load(i)
	}
	return c.holeAt(i)
}

func (s *section) sculkCells(kind sculkCellKind) []uint16 {
	if s.sculk == nil {
		return nil
	}
	return s.sculk[kind]
}

const sculkCatalyst = "minecraft:sculk_catalyst"

func (b *blockWords) bytes() int {
	return int(unsafe.Sizeof(*b)) + len(b.words)*8 + len(b.palette)*4 + len(b.slots)*4
}

func (p *Physics) sameSpeciesSapling2x2(x, y, z int32) bool {
	_, _, ok := p.sapling2x2Origin(x, y, z)
	return ok
}

const turtleEggHatchChance = 0.002

func worldGenSettings(seed int64, preset overworldPreset) nbt.Compound {
	return worldGenSettingsFor(seed, overworldNoiseGenerator(preset, terrain.OverworldPlains, presetNormal), true)
}
