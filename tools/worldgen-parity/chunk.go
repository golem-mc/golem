package main

import (
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const columnBlocks = 16 * 16

type dimension struct {
	Name   string `json:"name"`
	MinY   int    `json:"min_y"`
	Height int    `json:"height"`
}

var dimensions = map[string]dimension{
	"overworld":  {"overworld", -64, 384},
	"the_nether": {"the_nether", 0, 256},
	"the_end":    {"the_end", 0, 256},
}

func (d dimension) ID() string { return "minecraft:" + d.Name }

func (d dimension) blocks() int   { return columnBlocks * d.Height }
func (d dimension) cells() int    { return 16 * d.Height / 4 }
func (d dimension) sections() int { return d.Height / 16 }

const unknownState = 0xFFFF

const unknownBiome = -1

type chunkData struct {
	X, Z             int32
	Dim              dimension
	Blocks           []uint16
	Biomes           []int32
	Structures       []string
	Ticks            map[[3]int32]bool
	BlockEntities    map[[3]int32]nbt.Compound
	Entities         []nbt.Compound
	EntitiesRecorded bool
}

func (c *chunkData) addBlockEntities(compounds []nbt.Compound) {
	c.BlockEntities = make(map[[3]int32]nbt.Compound, len(compounds))
	for _, be := range compounds {
		x, _ := nbt.IntValue(be["x"])
		y, _ := nbt.IntValue(be["y"])
		z, _ := nbt.IntValue(be["z"])
		c.BlockEntities[[3]int32{x, y, z}] = be
	}
}

func newChunkData(d dimension, x, z int32) *chunkData {
	return &chunkData{X: x, Z: z, Dim: d, Blocks: make([]uint16, d.blocks()), Biomes: make([]int32, d.cells())}
}

func (c *chunkData) index(x, y, z int) int {
	return (y-c.Dim.MinY)*columnBlocks + z*16 + x
}

func cellIndex(x, y, z int) int {
	return y*16 + z*4 + x
}

var biomeRegistry, _ = registry.Get("minecraft:worldgen/biome")

func biomeID(name string) int32 {
	if id := biomeRegistry.ID(name); id >= 0 {
		return id
	}
	return unknownBiome
}

func biomeName(id int32) string {
	if id < 0 || int(id) >= len(biomeRegistry.Entries) {
		return "?"
	}
	return biomeRegistry.Entries[id]
}

func blockName(state uint16) string {
	if state == unknownState {
		return "?"
	}
	name, _, ok := registry.BlockStateName(state)
	if !ok {
		return "?"
	}
	return name
}
