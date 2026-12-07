package world

import (
	"math/bits"
	"slices"
	"sync"

	"github.com/golem-mc/golem/registry"
)

var randomlyTickingStates = func() *[1 << 16]bool {
	m := new([1 << 16]bool)
	for s := range uint16(registry.StateCount) {
		m[s] = ticksInState(registry.BlockOf(s), s)
	}
	return m
}()

func ticksInState(b registry.Block, s uint16) bool {
	age, _ := registry.StateInt(s, registry.PropAge)
	switch randomTickKinds[b] {
	case rtNone:
		return false
	case rtLeaves:
		distance, _ := registry.StateInt(s, registry.PropDistance)
		return distance == 7 && !registry.StateBool(s, registry.PropPersistent)
	case rtCrop:
		return age < int(cropMaxAge[b])
	case rtNetherWart:
		return age < netherWartMaxAge
	case rtCocoa:
		return age < cocoaMaxAge
	case rtBerryBush:
		return age < berryBushMaxAge
	case rtPitcherCrop:
		return registry.StateValue(s, registry.PropHalf) == "lower" && age < 4
	case rtBamboo:
		stage, _ := registry.StateInt(s, registry.PropStage)
		return stage == 0
	case rtChorusFlower:
		return age < chorusAgeMax
	case rtPlantHead:
		return age < plantHeadMaxAge
	case rtRedstoneOre:
		return registry.StateBool(s, registry.PropLit)
	}
	return true
}

type randomTickKind uint8

const (
	rtNone randomTickKind = iota
	rtLeaves
	rtSpreadingDirt
	rtNylium
	rtFarmland
	rtSugarCane
	rtCactus
	rtLava
	rtMangrovePropagule
	rtBambooSapling
	rtBamboo
	rtSapling
	rtIce
	rtSnowLayer
	rtChorusFlower
	rtNetherWart
	rtCocoa
	rtBerryBush
	rtPlantHead
	rtMushroom
	rtVine
	rtBuddingAmethyst
	rtRedstoneOre
	rtTurtleEgg
	rtNetherPortal
	rtDriedGhast
	rtPointedDripstone
	rtSulfurSpike
	rtEyeblossom
	rtPottedEyeblossom
	rtCopper
	rtCrop
	rtTorchflowerCrop
	rtPitcherCrop
	rtStem
)

var randomTickKinds = func() *[registry.BlockCount]randomTickKind {
	t := new([registry.BlockCount]randomTickKind)
	for _, name := range registry.BlockTags["minecraft:leaves"] {
		if b, ok := registry.BlockByName(name); ok {
			t[b] = rtLeaves
		}
	}
	for b, k := range map[registry.Block]randomTickKind{
		registry.BlockGrassBlock:             rtSpreadingDirt,
		registry.BlockMycelium:               rtSpreadingDirt,
		registry.BlockCrimsonNylium:          rtNylium,
		registry.BlockWarpedNylium:           rtNylium,
		registry.BlockFarmland:               rtFarmland,
		registry.BlockSugarCane:              rtSugarCane,
		registry.BlockCactus:                 rtCactus,
		registry.BlockLava:                   rtLava,
		registry.BlockMangrovePropagule:      rtMangrovePropagule,
		registry.BlockBambooSapling:          rtBambooSapling,
		registry.BlockBamboo:                 rtBamboo,
		registry.BlockIce:                    rtIce,
		registry.BlockSnow:                   rtSnowLayer,
		registry.BlockChorusFlower:           rtChorusFlower,
		registry.BlockNetherWart:             rtNetherWart,
		registry.BlockCocoa:                  rtCocoa,
		registry.BlockSweetBerryBush:         rtBerryBush,
		registry.BlockBrownMushroom:          rtMushroom,
		registry.BlockRedMushroom:            rtMushroom,
		registry.BlockVine:                   rtVine,
		registry.BlockBuddingAmethyst:        rtBuddingAmethyst,
		registry.BlockRedstoneOre:            rtRedstoneOre,
		registry.BlockDeepslateRedstoneOre:   rtRedstoneOre,
		registry.BlockTurtleEgg:              rtTurtleEgg,
		registry.BlockNetherPortal:           rtNetherPortal,
		registry.BlockDriedGhast:             rtDriedGhast,
		registry.BlockPointedDripstone:       rtPointedDripstone,
		registry.BlockSulfurSpike:            rtSulfurSpike,
		registry.BlockClosedEyeblossom:       rtEyeblossom,
		registry.BlockOpenEyeblossom:         rtEyeblossom,
		registry.BlockPottedClosedEyeblossom: rtPottedEyeblossom,
		registry.BlockPottedOpenEyeblossom:   rtPottedEyeblossom,
		registry.BlockTorchflowerCrop:        rtTorchflowerCrop,
		registry.BlockPitcherCrop:            rtPitcherCrop,
		registry.BlockMelonStem:              rtStem,
		registry.BlockPumpkinStem:            rtStem,
	} {
		t[b] = k
	}
	for b := range registry.Block(registry.BlockCount) {
		switch {
		case saplingBlocks[b]:
			t[b] = rtSapling
		case plantHeadBlocks[b]:
			t[b] = rtPlantHead
		case copperNext[b] != registry.BlockAir:
			t[b] = rtCopper
		case cropMaxAge[b] > 0:
			t[b] = rtCrop
		}
	}
	return t
}()

func randomlyTicking(state uint16) bool {
	return randomlyTickingStates[state]
}

func packChunkKey(c ChunkPos) uint64 {
	return uint64(uint32(c.X)^0x80000000)<<32 | uint64(uint32(c.Z)^0x80000000)
}

func unpackChunkKey(k uint64) ChunkPos {
	return ChunkPos{X: int32(uint32(k>>32) ^ 0x80000000), Z: int32(uint32(k) ^ 0x80000000)}
}

func (p *Physics) RandomTick(gameTime int64, chunks []ChunkPos, speed, maxSnowHeight int) ([]BlockChange, []Decay) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.now = gameTime
	if speed <= 0 {
		return nil, nil
	}

	keys := p.randomTickKeys[:0]
	for _, c := range chunks {
		keys = append(keys, packChunkKey(c))
	}
	if !slices.IsSorted(keys) {
		slices.Sort(keys)
	}
	p.randomTickKeys = keys

	var changes []BlockChange
	var decays []Decay
	// World read lock is held across the loop, released only around visits.
	p.w.mu.RLock()
	for _, key := range keys {
		pos := unpackChunkKey(key)
		for range speed {
			if p.rng.Intn(precipitationDie) != 0 {
				continue
			}
			x, _, z := p.blockRandomPos(pos.X*sectionSize, 0, pos.Z*sectionSize)
			p.w.mu.RUnlock()
			p.tickPrecipitation(x, z, int32(maxSnowHeight), &changes)
			p.w.mu.RLock()
		}
		var sections uint32
		var c *Chunk
		if loaded, ok := p.w.loadedAt(pos); ok {
			c = loaded.chunk
			sections = c.randomTickSections
		}
		for ; sections != 0; sections &= sections - 1 {
			si := bits.TrailingZeros32(sections)
			baseY := worldMinY + int32(si)*sectionSize
			// Returned view is valid only until the read lock is dropped.
			read := func() (blocks *blockWords, fill uint16, mask *randomTickMask, all bool) {
				if c == nil {
					return nil, airState, nil, false
				}
				sec := &c.sections[si]
				blocks = sec.blocks.Load()
				return blocks, sec.fill, sec.tickCells(blocks), sec.ticking >= blocksPerSection
			}
			blocks, fill, mask, all := read()
			for range speed {
				x, y, z := p.blockRandomPos(pos.X*sectionSize, baseY, pos.Z*sectionSize)
				i := int((y&15)*256 + (z&15)*16 + x&15)
				if mask != nil && !mask.ticks(i) {
					continue
				}
				state := fill
				if blocks != nil {
					state = blocks.get(i)
				}
				if !all && !randomlyTicking(state) {
					continue
				}
				p.w.mu.RUnlock()
				p.randomVisit(x, y, z, state, &changes, &decays)
				p.w.mu.RLock()
				c = nil
				if loaded, ok := p.w.loadedAt(pos); ok {
					c = loaded.chunk
				}
				blocks, fill, mask, all = read()
			}
		}
	}
	p.w.mu.RUnlock()
	return changes, decays
}

func (p *Physics) randomVisit(x, y, z int32, state uint16, changes *[]BlockChange, decays *[]Decay) {
	switch randomTickKinds[registry.BlockOf(state)] {
	case rtLeaves:
		p.leafDecay(x, y, z, state, changes, decays)
	case rtSpreadingDirt:
		p.spreadTick(x, y, z, state, changes)
	case rtNylium:
		p.nyliumTick(x, y, z, state, changes)
	case rtFarmland:
		p.farmlandTick(x, y, z, state, changes)
	case rtSugarCane:
		p.caneTick(x, y, z, state, changes)
	case rtCactus:
		p.cactusTick(x, y, z, state, changes)
	case rtLava:
		p.lavaTick(x, y, z, changes)
		p.lavaTick(x, y, z, changes)
	case rtMangrovePropagule:
		p.mangrovePropaguleTick(x, y, z, state, changes)
	case rtBambooSapling:
		p.bambooSaplingTick(x, y, z, changes)
	case rtBamboo:
		p.bambooStalkTick(x, y, z, state, changes)
	case rtSapling:
		p.saplingTick(x, y, z, state, changes)
	case rtIce:
		p.iceRandomTick(x, y, z, state, changes)
	case rtSnowLayer:
		p.snowLayerRandomTick(x, y, z, changes)
	case rtChorusFlower:
		p.chorusFlowerTick(x, y, z, state, changes)
	case rtNetherWart:
		p.netherWartTick(x, y, z, state, changes)
	case rtCocoa:
		p.cocoaTick(x, y, z, state, changes)
	case rtBerryBush:
		p.berryBushTick(x, y, z, state, changes)
	case rtPlantHead:
		p.plantHeadTick(x, y, z, state, changes)
	case rtMushroom:
		p.mushroomTick(x, y, z, state, changes)
	case rtVine:
		p.vineRandomTick(x, y, z, state, changes)
	case rtBuddingAmethyst:
		p.buddingAmethystTick(x, y, z, changes)
	case rtRedstoneOre:
		p.redstoneOreRandomTick(x, y, z, state, changes)
	case rtTurtleEgg:
		p.turtleEggRandomTick(x, y, z, state, changes)
	case rtNetherPortal:
		p.portalTicks = append(p.portalTicks, PortalTick{X: x, Y: y, Z: z})
	case rtDriedGhast:
		p.driedGhastRandomTick(x, y, z, state)
	case rtPointedDripstone:
		p.pointedDripstoneRandomTick(x, y, z, state, changes)
	case rtSulfurSpike:
		p.speleothemRandomTick(x, y, z, state, changes)
	case rtEyeblossom:
		p.eyeblossomRandomTick(x, y, z, state, changes)
	case rtPottedEyeblossom:
		p.pottedEyeblossomRandomTick(x, y, z, state, changes)
	case rtCopper:
		p.copperOxidationTick(x, y, z, state, changes)
	case rtCrop:
		p.cropTick(x, y, z, state, changes)
	case rtTorchflowerCrop:
		p.torchflowerCropTick(x, y, z, state, changes)
	case rtPitcherCrop:
		p.pitcherCropTick(x, y, z, changes)
	case rtStem:
		p.stemTick(x, y, z, state, changes)
	}
}

func (p *Physics) blockRandomPos(x, y, z int32) (int32, int32, int32) {
	r := int32(p.rng.Uint32()) >> 2
	return x + r&15, y + (r>>4)&15, z + (r>>8)&15
}

type PortalTick struct {
	X, Y, Z int32
}

func (p *Physics) TakePortalTicks() []PortalTick {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := p.portalTicks
	p.portalTicks = nil
	return out
}

func SortChunkPositions(chunks []ChunkPos) {
	keys, _ := sortKeyPool.Get().(*[]uint64)
	if keys == nil {
		keys = new([]uint64)
	}
	*keys = SortChunkPositionsWith(chunks, *keys)
	sortKeyPool.Put(keys)
}

var sortKeyPool sync.Pool

func SortChunkPositionsWith(chunks []ChunkPos, keys []uint64) []uint64 {
	keys = keys[:0]
	for _, p := range chunks {
		keys = append(keys, uint64(uint32(p.X)^1<<31)<<32|uint64(uint32(p.Z)^1<<31))
	}
	slices.Sort(keys)
	for i, k := range keys {
		chunks[i] = ChunkPos{X: int32(uint32(k>>32) ^ 1<<31), Z: int32(uint32(k) ^ 1<<31)}
	}
	return keys
}
