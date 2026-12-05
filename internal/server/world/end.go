package world

import (
	"fmt"
	"math"
	"math/bits"
	"strconv"
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	endPillarRing  = 42
	endPillarCount = 10
	endArrivalX    = 100
	endArrivalY    = 48
	endArrivalZ    = 0

	endSeaLevel = 0
)

type endPillar struct {
	x, z    int32
	radius  int32
	top     int32
	guarded bool
}

type EndGenerator struct {
	decorState
	seed     int64
	state    *terrain.RandomState
	zoomSeed int64
	cache    endTerrainCache
	biomes   endBiomeCache
	cities   sync.Map

	pillars [endPillarCount]endPillar

	endStoneState uint16
	obsidianState uint16
	bedrockState  uint16
	fireState     uint16
	chorusStates
	cageBars [16]uint16

	theEnd          int32
	endHighlands    int32
	endMidlands     int32
	smallEndIslands int32
	endBarrens      int32
}

func NewEndGenerator(seed int64) *EndGenerator {
	g := &EndGenerator{seed: seed, state: terrain.NewRandomState(terrain.End, seed), zoomSeed: levelgen.BiomeZoomSeed(seed)}

	g.pillars = endSpikes(seed)

	g.endStoneState = registry.BlockEndStone.DefaultState()
	g.obsidianState = registry.BlockObsidian.DefaultState()
	g.bedrockState = registry.BlockBedrock.DefaultState()
	g.fireState = registry.BlockFire.DefaultState()
	g.chorusStates = newChorusStates()
	g.cageBars = spikeCageBars

	mustBiome := func(name string) int32 {
		return registry.MustID("minecraft:worldgen/biome", name)
	}
	g.theEnd = mustBiome("minecraft:the_end")
	g.endHighlands = mustBiome("minecraft:end_highlands")
	g.endMidlands = mustBiome("minecraft:end_midlands")
	g.smallEndIslands = mustBiome("minecraft:small_end_islands")
	g.endBarrens = mustBiome("minecraft:end_barrens")
	return g
}

func (g *EndGenerator) SeaLevel() int32 {
	return endSeaLevel
}

func endSpikes(seed int64) [endPillarCount]endPillar {
	rng := newLegacyRandom(seed)
	key := rng.nextLong() & 0xFFFF

	shuffle := newLegacyRandom(key)
	var sizes [endPillarCount]int32
	for i := range sizes {
		sizes[i] = int32(i)
	}
	for i := int32(endPillarCount); i > 1; i-- {
		j := shuffle.nextInt(i)
		sizes[i-1], sizes[j] = sizes[j], sizes[i-1]
	}

	var pillars [endPillarCount]endPillar
	for i := range pillars {
		angle := 2 * (-math.Pi + 0.3141592653589793*float64(i))
		size := sizes[i]
		pillars[i] = endPillar{
			x:      int32(math.Floor(endPillarRing * math.Cos(angle))),
			z:      int32(math.Floor(endPillarRing * math.Sin(angle))),
			radius: 2 + size/3,
			top:    76 + 3*size,

			guarded: size == 1 || size == 2,
		}
	}
	return pillars
}

func (g *EndGenerator) Generate(c *Chunk) {
	wcx, wcz := c.x*sectionSize, c.z*sectionSize
	t := g.terrainOf(c.x, c.z)
	g.fillTerrain(c, t)
	r := newEndRegion(g)
	r.protos = map[ChunkPos]*decorProto{}
	g.decorateAround(ChunkPos{X: c.x, Z: c.z}, r.decorateChunk, func(own *decorProto) {
		var dummies []dummyEntity
		for y := range int32(endHeight) {
			if own.blocks[y>>4] == nil {
				continue
			}
			for z := range int32(sectionSize) {
				for x := range int32(sectionSize) {
					if state, ok := own.get(x, y, z); ok {
						c.SetBlock(x, endMinY+y, z, state)
						dummies = appendDummy(dummies, wcx+x, endMinY+y, wcz+z, state)
					}
				}
			}
		}
		for _, entity := range own.entities {
			entity.place(c, endMinY)
		}
		c.promoteDummies(dummies)
	})
	c.SetBiome(g.biomeForChunk(c.x, c.z))
	g.saveStructureStarts(c)
}

func (g *EndGenerator) fillTerrain(c *Chunk, t *endTerrain) {
	for sec := range endHeight / sectionSize {
		words := t[sec*64 : sec*64+64]
		var b *blockWords
		sy := (endMinY-worldMinY)/sectionSize + int32(sec)
		s := &c.sections[sy]
		for w, word := range words {
			for ; word != 0; word &= word - 1 {
				i := w<<6 | bits.TrailingZeros64(word)
				if b == nil {
					b = newBlockWords(airState).put(i, g.endStoneState, false)
				} else {
					word, shift := b.offset(i)
					b.words[word] |= 1 << shift
				}
				x, z := int32(i&15), int32(i>>4&15)
				c.lightDirty[x] |= 1 << z
				if !c.lightOverflow {
					c.markLightCell(x, sy*sectionSize+int32(i>>8), z)
				}
			}
		}
		if b == nil {
			continue
		}
		c.lightBands |= 1 << (sy + 1)
		s.spawn.Store(nil)
		s.blocks.Store(b)
		s.recalcCounts()
	}
}

var podiumTorches = [...]struct {
	dx, dz int32
	facing string
}{{0, -1, "north"}, {0, 1, "south"}, {-1, 0, "west"}, {1, 0, "east"}}

func (g *EndGenerator) GeneratedEntities(pos ChunkPos) []nbt.Compound {
	out := g.endCityEntities(pos)
	var rng *levelgen.WorldgenRandom
	for _, p := range g.pillars {
		if floorDiv(p.x, sectionSize) != pos.X || floorDiv(p.z, sectionSize) != pos.Z {
			continue
		}
		if rng == nil {
			rng = levelgen.NewWorldgenRandom(0)
			seed := rng.SetDecorationSeed(g.seed, pos.X*sectionSize, pos.Z*sectionSize)
			rng.SetFeatureSeed(seed, slotEndSpike.Index, slotEndSpike.Step)
		}
		yaw := rng.NextFloat() * 360
		id := uuid.NewSHA1(uuid.NameSpaceOID, fmt.Appendf(nil, "end_crystal/%d/%d/%d", g.seed, p.x, p.z))
		out = append(out, nbt.Compound{
			"id": nbt.String("minecraft:end_crystal"),
			"Pos": nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{
				nbt.Double(float64(p.x) + 0.5), nbt.Double(p.top + 1), nbt.Double(float64(p.z) + 0.5),
			}},
			"Motion": nbt.List{Elem: nbt.TypeDouble, Items: []nbt.Tag{
				nbt.Double(0), nbt.Double(0), nbt.Double(0),
			}},
			"Rotation": nbt.List{Elem: nbt.TypeFloat, Items: []nbt.Tag{
				nbt.Float(yaw), nbt.Float(0),
			}},
			"UUID":       nbt.UUIDToIntArray(id),
			"ShowBottom": nbt.Byte(1),
		})
	}
	return out
}

func (g *EndGenerator) biomeForChunk(cx, cz int32) int32 {
	switch g.chunkBiome(cx, cz) {
	case levelgen.EndHighlands:
		return g.endHighlands
	case levelgen.EndMidlands:
		return g.endMidlands
	case levelgen.SmallEndIslands:
		return g.smallEndIslands
	case levelgen.EndBarrens:
		return g.endBarrens
	}
	return g.theEnd
}

func EndArrival() SpawnPos {
	return SpawnPos{X: endArrivalX, Y: endArrivalY + 1, Z: endArrivalZ}
}

func EndArrivalPlatform() []BlockChange {
	changes := make([]BlockChange, 0, 100)
	obsidian := registry.BlockObsidian.DefaultState()
	for x := int32(-2); x <= 2; x++ {
		for z := int32(-2); z <= 2; z++ {
			changes = append(changes, BlockChange{X: endArrivalX + x, Y: endArrivalY, Z: endArrivalZ + z, State: obsidian})
			for dy := int32(1); dy <= 3; dy++ {
				changes = append(changes, BlockChange{X: endArrivalX + x, Y: endArrivalY + dy, Z: endArrivalZ + z, State: airState})
			}
		}
	}
	return changes
}

func EndSpikeBoxes(seed int64) [endPillarCount]Box {
	var boxes [endPillarCount]Box
	for i, p := range endSpikes(seed) {
		boxes[i] = Box{MinX: float64(p.x - p.radius), MinY: -2032, MinZ: float64(p.z - p.radius), MaxX: float64(p.x + p.radius), MaxY: 2031, MaxZ: float64(p.z + p.radius)}
	}
	return boxes
}

func EndPodiumMatches(ox, oy, oz int32, at func(int32, int32, int32) uint16) bool {
	matched := true
	PlaceEndPodium(ox, oy, oz, false, func(x, y, z int32, state uint16) {
		if state == bedrockLayoutState && matched {
			matched = registry.BlockOf(at(x, y, z)) == registry.BlockBedrock
		}
	})
	return matched
}

func PlaceEndPodium(ox, oy, oz int32, active bool, set func(int32, int32, int32, uint16)) {
	for dx := int32(-4); dx <= 4; dx++ {
		for dz := int32(-4); dz <= 4; dz++ {
			for y := oy - 1; y <= oy+3; y++ {
				dy := y - oy
				d2 := float64(dx*dx + dy*dy + dz*dz)
				inside := d2 < 2.5*2.5
				if !inside && d2 >= 3.5*3.5 {
					continue
				}
				switch {
				case y < oy && inside:
					set(ox+dx, y, oz+dz, bedrockLayoutState)
				case y < oy:
					set(ox+dx, y, oz+dz, registry.BlockEndStone.DefaultState())
				case y > oy:
					set(ox+dx, y, oz+dz, airState)
				case !inside:
					set(ox+dx, y, oz+dz, bedrockLayoutState)
				case active:
					set(ox+dx, y, oz+dz, registry.BlockEndPortal.DefaultState())
				default:
					set(ox+dx, y, oz+dz, airState)
				}
			}
		}
	}
	for y := range int32(4) {
		set(ox, oy+y, oz, bedrockLayoutState)
	}
	for i, f := range podiumTorches {
		set(ox+f.dx, oy+2, oz+f.dz, podiumTorchStates[i])
	}
}

var podiumTorchStates = func() [4]uint16 {
	var states [4]uint16
	for i, f := range podiumTorches {
		states[i] = registry.MustState("minecraft:wall_torch", map[string]string{"facing": f.facing})
	}
	return states
}()

var spikeCageBars = func() [16]uint16 {
	var states [16]uint16
	for i := range states {
		sides := map[string]string{}
		for bit, name := range [...]string{"north", "south", "west", "east"} {
			sides[name] = strconv.FormatBool(i&(1<<bit) != 0)
		}
		states[i], _ = registry.FindState("minecraft:iron_bars", sides)
	}

	return states
}()
