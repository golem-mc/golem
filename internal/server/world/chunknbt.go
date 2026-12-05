package world

import (
	"fmt"
	"maps"
	"math/bits"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const dataVersion = 5023

var chunkRootKeysModelled = map[string]bool{
	"DataVersion":    true,
	"xPos":           true,
	"yPos":           true,
	"zPos":           true,
	"Status":         true,
	"LastUpdate":     true,
	"InhabitedTime":  true,
	"plugins":        true,
	"sections":       true,
	"Heightmaps":     true,
	"InfiniBurn":     true,
	"lightCorrect":   true,
	"LightData":      true,
	"block_entities": true,
	"entities":       true,
}

// chunkRootKeysNotCarried are root tags deliberately not carried. block_ticks
var chunkRootKeysNotCarried = map[string]bool{
	"block_ticks": true,
	"fluid_ticks": true,
	"isLightOn":   true,
}

// live is the live entities' compounds, read under their own locks without a
func encodeChunkNBTWith(c *Chunk, live []nbt.Tag, ticks chunkTicks) (nbt.Compound, error) {
	sections := make([]nbt.Tag, 0, sectionCount)
	bottomY := int32(worldMinY / sectionSize)
	for i := range c.sections {
		sections = append(sections, encodeSectionNBT(&c.sections[i], bottomY+int32(i)))
	}

	root := nbt.Compound{}
	maps.Copy(root, c.savedRoot())
	root["DataVersion"] = nbt.Int(c.claimedVersion())
	root["xPos"] = nbt.Int(c.x)
	root["yPos"] = nbt.Int(bottomY)
	root["zPos"] = nbt.Int(c.z)
	root["Status"] = nbt.String("minecraft:full")
	root["LastUpdate"] = nbt.Long(c.lastUpdate)
	root["InhabitedTime"] = nbt.Long(c.inhabitedTime)
	if len(c.pluginData) > 0 {
		root["plugins"] = c.pluginData
	}
	root["sections"] = nbt.List{Elem: nbt.TypeCompound, Items: sections}
	root["Heightmaps"] = nbt.Compound{}
	if len(ticks.block) > 0 {
		root["block_ticks"] = encodeSavedTicks(ticks.block)
	}
	if len(ticks.fluid) > 0 {
		root["fluid_ticks"] = encodeSavedTicks(ticks.fluid)
	}
	root["InfiniBurn"] = nbt.String("minecraft:infiniburn_overworld")
	if c.lightCorrect && c.hasLightForms() {
		root["lightCorrect"] = nbt.Byte(1)
		root["LightData"] = nbt.ByteArray(c.lightForm())
	}
	pistonTags := c.encodePistonRides()
	blockEntities := make([]nbt.Tag, 0, len(live)+len(pistonTags)+len(c.carriedBlockEntities.Items))
	if c.claimedVersion() < furnaceBurnTimeVersion {
		for _, entry := range live {
			if compound, ok := entry.(nbt.CompoundTag); ok {
				unfixFurnaceBurnTime(compound)
			}
		}
	}
	blockEntities = append(blockEntities, live...)
	blockEntities = append(blockEntities, pistonTags...)
	blockEntities = append(blockEntities, c.savedCarriedEntries()...)
	if c.claimedVersion() < textComponentVersion {
		blockEntities = flattenBlockEntities(blockEntities)
	}
	if len(blockEntities) > 0 {
		root["block_entities"] = nbt.List{Elem: nbt.TypeCompound, Items: blockEntities}
	}
	if c.carriedEntities.Items != nil {
		root["entities"] = c.carriedEntities
	}
	return root, nil
}

func (c *Chunk) claimedVersion() int32 {
	if c.dataVersion != 0 {
		return c.dataVersion
	}
	return dataVersion
}

func encodeSectionNBT(s *section, y int32) nbt.Compound {
	palette, indices := s.blockPalette()

	paletteEntries := make([]nbt.Tag, len(palette))
	paletteType := nbt.TypeString
	for i, state := range palette {
		paletteEntries[i] = blockPaletteEntry(state)
		if paletteEntries[i].Type() != nbt.TypeString {
			paletteType = nbt.TypeCompound
		}
	}
	blockStates := nbt.Compound{
		"palette": nbt.List{Elem: paletteType, Items: paletteEntries},
	}
	if len(palette) > 1 {
		bits := max(minIndirectBits, bits.Len(uint(len(palette)-1)))
		blockStates["data"] = packLongs(indices, bits)
	}
	if len(indices) == blocksPerSection {
		indexScratch.Put(&indices)
	}

	biomes := nbt.Compound{
		"palette": nbt.List{
			Elem:  nbt.TypeString,
			Items: []nbt.Tag{nbt.String(biomeName(s.biome))},
		},
	}
	if s.biomes != nil {
		var palette [biomesPerSection]int32
		var cellIndices [biomesPerSection]uint16
		cellPalette := palette[:s.biomePalette(&palette, &cellIndices)]
		entries := make([]nbt.Tag, len(cellPalette))
		for i, biome := range cellPalette {
			entries[i] = nbt.String(biomeName(biome))
		}
		biomes = nbt.Compound{"palette": nbt.List{Elem: nbt.TypeString, Items: entries}}
		if len(cellPalette) > 1 {
			biomes["data"] = packLongs(cellIndices[:], bits.Len(uint(len(cellPalette)-1)))
		}
	}

	return nbt.Compound{
		"Y":            nbt.Byte(y),
		"block_states": blockStates,
		"biomes":       biomes,
	}
}

func (s *section) blockPalette() (palette []uint16, indices []uint16) {
	blocks := s.blocks.Load()
	if blocks == nil {
		return []uint16{s.fill}, nil
	}
	return mixedPalette(blocks)
}

func mixedPalette(blocks *blockWords) (palette []uint16, indices []uint16) {
	var states [blocksPerSection]uint16
	blocks.unpack(&states)
	palette, slots := paletteOf(&states)
	defer releasePalette(palette, slots)
	indices = *indexScratch.Get().(*[]uint16)
	for i := range indices {
		indices[i] = slots[states[i]] - 1
	}
	return palette, indices
}

var indexScratch = sync.Pool{New: func() any { s := make([]uint16, blocksPerSection); return &s }}

func paletteOf(states *[blocksPerSection]uint16) ([]uint16, *[1 << 16]uint16) {
	slots := paletteSlots.Get().(*[1 << 16]uint16)
	palette := make([]uint16, 0, 8)
	add := func(state uint16) {
		if slots[state] == 0 {
			palette = append(palette, state)
			slots[state] = uint16(len(palette))
		}
	}
	for _, state := range states {
		add(state)
	}
	return palette, slots
}

func releasePalette(palette []uint16, slots *[1 << 16]uint16) {
	for _, state := range palette {
		slots[state] = 0
	}
	paletteSlots.Put(slots)
}

var paletteSlots = sync.Pool{New: func() any { return new([1 << 16]uint16) }}

func blockPaletteEntry(stateID uint16) nbt.Tag {
	if int(stateID) >= registry.StateCount {
		stateID = airState
	}
	if e := paletteEntryCache[stateID].Load(); e != nil {
		return *e
	}
	entry := buildBlockPaletteEntry(stateID)
	paletteEntryCache[stateID].Store(&entry)
	return entry
}

var paletteEntryCache [registry.StateCount]atomic.Pointer[nbt.Tag]

func buildBlockPaletteEntry(stateID uint16) nbt.Tag {
	return registry.BlockStateCodecTag(stateID)
}

func packLongs(indices []uint16, bitsPerEntry int) nbt.LongArray {
	perLong := 64 / bitsPerEntry
	longs := make(nbt.LongArray, 0, (len(indices)+perLong-1)/perLong)
	for i := 0; i < len(indices); i += perLong {
		var packed uint64
		for j := 0; j < perLong && i+j < len(indices); j++ {
			packed |= uint64(indices[i+j]) << (j * bitsPerEntry)
		}
		longs = append(longs, int64(packed))
	}
	return longs
}

func biomeName(id int32) string {
	reg, ok := registry.Get("minecraft:worldgen/biome")
	if !ok {
		return "minecraft:plains"
	}
	if id < 0 || int(id) >= len(reg.Entries) {
		return reg.Entries[plainsBiome]
	}
	return reg.Entries[id]
}

func biomeID(name string) int32 {
	reg, ok := registry.Get("minecraft:worldgen/biome")
	if !ok {
		return plainsBiome
	}
	id := reg.ID(name)
	if id < 0 {
		return plainsBiome
	}
	return id
}

const chunkDataVersionFloor = 2843

const entityDataVersionFloor = levelChunkFloor

const entityFixesBelow = 2586

const (
	creakingHeartStateVersion = 4294
	testBlockModeVersion      = 4305
	ironChainVersion          = 4541
)

func fixLegacyPalette(palette nbt.List, version int32) {
	if version >= ironChainVersion {
		return
	}
	for _, item := range palette.Items {
		entry, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		nameKey, propsKey := "id", "properties"
		name, ok := nbt.Get[nbt.String](entry, nameKey)
		if !ok {
			nameKey, propsKey = "Name", "Properties"
			name, _ = nbt.Get[nbt.String](entry, nameKey)
		}
		props, _ := nbt.Get[nbt.Compound](entry, propsKey)
		if b, ok := registry.BlockByName(registry.Qualify(string(name))); ok && b.IsWall() {
			fixWallSides(props, version)
		}
		if fix, ok := legacyPaletteFixes[registry.Qualify(string(name))]; ok {
			fix(entry, props, nameKey, version)
		}
	}
}

var legacyPaletteFixes = map[string]func(entry, props nbt.Compound, nameKey string, version int32){
	"minecraft:creaking_heart": func(_, props nbt.Compound, _ string, version int32) {
		if active, ok := props["active"]; ok && version < creakingHeartStateVersion {
			delete(props, "active")
			state := "uprooted"
			if s, _ := active.(nbt.String); s == "true" {
				state = "awake"
			}
			props["creaking_heart_state"] = nbt.String(state)
		}
	},
	"minecraft:test_block": func(_, props nbt.Compound, _ string, version int32) {
		if mode, ok := props["test_block_mode"]; ok && version < testBlockModeVersion {
			delete(props, "test_block_mode")
			props["mode"] = mode
		}
	},
	"minecraft:redstone_wire": func(_, props nbt.Compound, _ string, version int32) { fixRedstoneSides(props, version) },
	"minecraft:crimson_fungi": func(entry, _ nbt.Compound, nameKey string, version int32) {
		if version < fungusRenameVersion {
			entry[nameKey] = nbt.String("minecraft:crimson_fungus")
		}
	},
	"minecraft:warped_fungi": func(entry, _ nbt.Compound, nameKey string, version int32) {
		if version < fungusRenameVersion {
			entry[nameKey] = nbt.String("minecraft:warped_fungus")
		}
	},
	"minecraft:soul_fire_torch":      renameSoulFire("minecraft:soul_torch"),
	"minecraft:soul_fire_wall_torch": renameSoulFire("minecraft:soul_wall_torch"),
	"minecraft:soul_fire_lantern":    renameSoulFire("minecraft:soul_lantern"),
	"minecraft:grass_path": func(entry, _ nbt.Compound, nameKey string, version int32) {
		if version < grassPathRenameVersion {
			entry[nameKey] = nbt.String("minecraft:dirt_path")
		}
	},
	"minecraft:cauldron": func(entry, props nbt.Compound, nameKey string, version int32) {
		if version >= cauldronRenameVersion {
			return
		}
		if level, _ := props["level"].(nbt.String); level == "" || level == "0" {
			delete(entry, "Properties")
			delete(entry, "properties")
		} else {
			entry[nameKey] = nbt.String("minecraft:water_cauldron")
		}
	},
	"minecraft:grass": func(entry, _ nbt.Compound, nameKey string, version int32) {
		if version < grassRenameVersion {
			entry[nameKey] = nbt.String("minecraft:short_grass")
		}
	},
	"minecraft:chain": func(entry, _ nbt.Compound, nameKey string, _ int32) {
		entry[nameKey] = nbt.String("minecraft:iron_chain")
	},
}

func renameSoulFire(name string) func(entry, props nbt.Compound, nameKey string, version int32) {
	return func(entry, _ nbt.Compound, nameKey string, version int32) {
		if version < soulFireRenameVersion {
			entry[nameKey] = nbt.String(name)
		}
	}
}

func checkChunkFormat(root nbt.Compound) error {
	version, _ := nbt.IntField(root, "DataVersion")
	if _, ok := root["Level"]; ok {
		if version < levelChunkFloor {
			return &unsupportedVersionError{version: int32(version)}
		}
		if err := unwrapLevelChunk(root, int32(version)); err != nil {
			return err
		}
	} else if version != 0 && version < chunkDataVersionFloor {
		return &unsupportedVersionError{version: int32(version)}
	}
	if status, ok := nbt.Get[nbt.String](root, "Status"); ok && !strings.Contains(string(status), ":") && (version == 0 || version >= chunkStatusVersion) {
		return fmt.Errorf("chunk status %q has no namespace", status)
	}
	return nil
}

type unsupportedVersionError struct{ version int32 }

func (e *unsupportedVersionError) Error() string {
	return fmt.Sprintf("chunk data version %d is below %d", e.version, chunkDataVersionFloor)
}

func chunkIsFull(root nbt.Compound) (bool, error) {
	if err := checkChunkFormat(root); err != nil {
		return false, err
	}
	fixOldChunkRoot(root)
	status, _ := nbt.Get[nbt.String](root, "Status")
	return string(status) == "minecraft:full", nil
}

func sectionBlockStates(sec nbt.Compound, dataVersion int32) (nbt.Compound, bool) {
	bs, ok := nbt.Get[nbt.Compound](sec, "block_states")
	if ok && dataVersion != 0 {
		palette, _ := nbt.Get[nbt.List](bs, "palette")
		fixLegacyPalette(palette, dataVersion)
	}
	return bs, ok
}

func decodeChunkNBT(root nbt.Compound) (*Chunk, error) {
	if full, err := chunkIsFull(root); !full {
		return nil, err
	}

	x, _ := nbt.IntField(root, "xPos")
	z, _ := nbt.IntField(root, "zPos")
	c := newChunk(int32(x), int32(z))
	c.pluginData, _ = nbt.Get[nbt.Compound](root, "plugins")
	if version, ok := nbt.IntField(root, "DataVersion"); ok && version != 0 {
		c.dataVersion = int32(version)
	}
	if lastUpdate, ok := nbt.Get[nbt.Long](root, "LastUpdate"); ok {
		c.lastUpdate = int64(lastUpdate)
	}
	if inhabited, ok := nbt.Get[nbt.Long](root, "InhabitedTime"); ok {
		c.inhabitedTime = int64(inhabited)
	}

	sections, _ := nbt.Get[nbt.List](root, "sections")
	for _, item := range sections.Items {
		sec, ok := nbt.CompoundView(item)
		if !ok {
			continue
		}
		y, _ := nbt.ByteField(sec, "Y")
		idx := int32(y) - worldMinY/sectionSize
		if idx < 0 || idx >= sectionCount {
			continue
		}
		s := &c.sections[idx]

		if bs, ok := sectionBlockStates(sec, c.dataVersion); ok {
			if err := decodeSectionBlocks(s, bs); err != nil {
				return nil, fmt.Errorf("section %d: %w", int32(y), err)
			}
		}
		if bi, ok := nbt.Get[nbt.Compound](sec, "biomes"); ok {
			decodeSectionBiomes(s, bi)
		}
	}

	var carriedBlockEntities []nbt.Tag
	if be, ok := nbt.Get[nbt.List](root, "block_entities"); ok {
		for _, entry := range be.Items {
			compound, ok := entry.(nbt.CompoundTag)
			if !ok {
				carriedBlockEntities = append(carriedBlockEntities, entry)
				continue
			}
			rebaseBlockEntityPos(compound, c.x, c.z)
			if !fixOldBlockEntity(compound, c.dataVersion) {
				continue
			}
			if c.dataVersion != 0 && c.dataVersion < furnaceBurnTimeVersion {
				fixFurnaceBurnTime(compound)
			}
			if ride, ok := decodePistonRide(compound.Entries()); ok {
				c.setPistonRide(ride)
				continue
			}
			if live, ok := decodeBlockEntity(compound.Entries()); ok {
				c.setBlockEntity(live)
				continue
			}
			filterSavedCarried(compound.Entries())
			carriedBlockEntities = append(carriedBlockEntities, compound.Entries())
		}
	}
	c.carriedBlockEntities = nbt.List{Elem: nbt.TypeCompound, Items: carriedBlockEntities}
	c.countTickingCarried()
	if ent, ok := nbt.Get[nbt.List](root, "entities"); ok {
		c.carriedEntities = ent
	}

	if lightData, ok := nbt.Get[nbt.ByteArray](root, "LightData"); ok {
		if c.decodeLight(lightData) {
			c.lightFormsInit = true
			c.lightCorrect = true
		}
	}

	pos := ChunkPos{X: c.x, Z: c.z}
	for _, t := range decodeSavedTicks(root, "block_ticks", pos) {
		c.loadedTicks = append(c.loadedTicks, loadedTick{savedTick: t})
	}
	for _, t := range decodeSavedTicks(root, "fluid_ticks", pos) {
		c.loadedTicks = append(c.loadedTicks, loadedTick{savedTick: t, fluid: true})
	}

	c.carriedRoot = carryChunkRoot(root)
	if c.dataVersion != 0 && c.dataVersion < oldChunkFixedVersion {
		c.dataVersion = oldChunkFixedVersion
	}

	return c, nil
}

// deliberately dropped ones.
func carryChunkRoot(root nbt.Compound) nbt.Compound {
	carried := nbt.Compound{}
	for name, tag := range root {
		if chunkRootKeysModelled[name] || chunkRootKeysNotCarried[name] {
			continue
		}
		carried[name] = tag
	}
	return carried
}

func blockStatesLayout(bs nbt.Compound) (stateIDs []uint16, data nbt.LongArray, bitsPerEntry int, err error) {
	palette, _ := nbt.Get[nbt.List](bs, "palette")
	if len(palette.Items) == 0 {
		return nil, nil, 0, nil
	}
	stateIDs = make([]uint16, len(palette.Items))
	for i, entry := range palette.Items {
		id, ok := resolveBlockState(entry)
		if !ok {
			return nil, nil, 0, fmt.Errorf("unknown block state in palette entry %d", i)
		}
		stateIDs[i] = id
	}
	data, _ = nbt.Get[nbt.LongArray](bs, "data")
	if len(data) == 0 {
		return stateIDs, nil, 0, nil
	}
	bitsPerEntry = max(minIndirectBits, bits.Len(uint(len(stateIDs)-1)))
	perLong := 64 / bitsPerEntry
	if need := (blocksPerSection + perLong - 1) / perLong; len(data) < need {
		return nil, nil, 0, fmt.Errorf("block_states data holds %d longs, %d entries at %d bits per entry need %d",
			len(data), blocksPerSection, bitsPerEntry, need)
	}
	return stateIDs, data, bitsPerEntry, nil
}

func blockStatesAt(bs nbt.Compound, cells []int, out []uint16) error {
	stateIDs, data, bitsPerEntry, err := blockStatesLayout(bs)
	if err != nil {
		return err
	}
	for i, cell := range cells {
		switch {
		case len(stateIDs) == 0:
			out[i] = airState
		case len(data) == 0:
			out[i] = stateIDs[0]
		default:
			perLong := 64 / bitsPerEntry
			word := uint64(data[cell/perLong]) >> (cell % perLong * bitsPerEntry)
			out[i] = airState
			if idx := int(word & (1<<bitsPerEntry - 1)); idx < len(stateIDs) {
				out[i] = stateIDs[idx]
			}
		}
	}
	return nil
}

func decodeSectionBlocks(s *section, bs nbt.Compound) error {
	stateIDs, data, bitsPerEntry, err := blockStatesLayout(bs)
	if err != nil || len(stateIDs) == 0 {
		return err
	}
	if len(data) == 0 {
		s.setAll(stateIDs[0])
		return nil
	}
	perLong := 64 / bitsPerEntry

	counts := make([]uint32, len(stateIDs))
	blocks := adoptPackedBlocks(stateIDs, data, bitsPerEntry, counts)
	if blocks == nil {
		clear(counts)
		blocks = newBlockWords(stateIDs[0])
		mask := uint64(1)<<bitsPerEntry - 1
		i := 0
		for _, long := range data {
			word := uint64(long)
			for j := 0; j < perLong && i < blocksPerSection; j++ {
				pIdx := int(word & mask)
				word >>= bitsPerEntry
				state := uint16(airState)
				if pIdx < len(stateIDs) {
					state = stateIDs[pIdx]
					counts[pIdx]++
				}
				blocks = blocks.put(i, state, false)
				i++
			}
			if i == blocksPerSection {
				break
			}
		}
	}
	s.fill = stateIDs[0]
	s.spawn.Store(nil)
	s.tickMask.Store(nil)
	s.blocks.Store(blocks)
	s.ticking, s.emitting, s.rods, s.eggs, s.portals, s.pois = 0, 0, 0, 0, 0, 0
	s.sculk = nil
	s.touches.Store(0)
	s.shapes.Store(0)
	s.colliding, s.comparators, s.crossings = 0, 0, 0
	var sculkCounts [sculkCellKinds]int
	var touches, shapes int32
	for pIdx, state := range stateIDs {
		if n := int(counts[pIdx]); n > 0 {
			if kind := s.countState(state, n, &touches, &shapes); kind != noSculkCell {
				sculkCounts[kind] += n
			}
		}
	}
	s.touches.Store(touches)
	s.shapes.Store(shapes)
	if sculkCounts != [sculkCellKinds]int{} {
		s.indexDecodedSculkCells(blocks, sculkCounts)
	}
	return nil
}

func adoptPackedBlocks(stateIDs []uint16, data nbt.LongArray, bitsPerEntry int, counts []uint32) *blockWords {
	if bitsPerEntry > maxIndirectBits {
		return nil
	}
	b := makeBlockWords(bitsPerEntry)
	for _, state := range stateIDs {
		if b.paletteSlot(state) != b.used {
			return nil
		}
		b.palette[b.used] = uint32(state)
		b.indexSlot(state, b.used)
		b.used++
	}
	words := data[:len(b.words)]
	mask, n := b.mask, len(stateIDs)
	cell := 0
	for w, long := range words {
		word := uint64(long)
		take := min(b.perWord, blocksPerSection-cell)
		for range take {
			pIdx := int(word & mask)
			if pIdx >= n {
				return nil
			}
			counts[pIdx]++
			word >>= bitsPerEntry
		}
		if take < b.perWord {
			long &= int64(1)<<(take*bitsPerEntry) - 1
		}
		b.words[w] = uint64(long)
		cell += take
	}
	return b
}

func packedIndices(data nbt.LongArray, bitsPerEntry, count int) []uint16 {
	perLong := 64 / bitsPerEntry
	mask := uint64(1)<<bitsPerEntry - 1
	indices := make([]uint16, count)
	for i := range count {
		longIdx, bitIdx := i/perLong, (i%perLong)*bitsPerEntry
		if longIdx >= len(data) {
			break
		}
		indices[i] = uint16(uint64(data[longIdx]) >> bitIdx & mask)
	}
	return indices
}

func decodeSectionBiomes(s *section, bi nbt.Compound) {
	palette, _ := nbt.Get[nbt.List](bi, "palette")
	ids := make([]int32, 0, len(palette.Items))
	for _, entry := range palette.Items {
		name, _ := entry.(nbt.String)
		ids = append(ids, biomeID(string(name)))
	}
	if len(ids) == 0 {
		return
	}

	s.biome = ids[0]
	data, hasData := nbt.Get[nbt.LongArray](bi, "data")
	if len(ids) == 1 || !hasData || len(data) == 0 {
		s.biomes = nil
		return
	}

	cells := make([]int32, biomesPerSection)
	for i := range cells {
		cells[i] = ids[0]
	}
	for i, pIdx := range packedIndices(data, bits.Len(uint(len(ids)-1)), biomesPerSection) {
		if int(pIdx) < len(ids) {
			cells[i] = ids[pIdx]
		}
	}
	if uniform(cells, ids[0]) {
		s.biomes = nil
		return
	}
	s.biomes = cells
}

func uniform(cells []int32, biome int32) bool {
	for _, cell := range cells {
		if cell != biome {
			return false
		}
	}
	return true
}

func resolveBlockState(entry nbt.Tag) (id uint16, ok bool) {
	switch entry.(type) {
	case nbt.CompoundTag, nbt.String:
	default:
		return airState, false
	}
	name, overrides := registry.BlockStateOf(entry)
	id, ok = registry.FindState(name, overrides)
	if !ok {
		return id, false
	}
	have := registry.StateProps(id)
	for k, v := range overrides {
		if have[k] != v {
			return airState, false
		}
	}
	return id, true
}

func (c *Chunk) String() string {
	return fmt.Sprintf("chunk(%d,%d)", c.x, c.z)
}

func rebaseBlockEntityPos(entry nbt.CompoundTag, cx, cz int32) {
	x, _ := nbt.Get[nbt.Int](entry.Entries(), "x")
	z, _ := nbt.Get[nbt.Int](entry.Entries(), "z")
	if int32(x)>>4 == cx && int32(z)>>4 == cz {
		return
	}
	entry.Set("x", nbt.Int(cx<<4|int32(x)&15))
	entry.Set("z", nbt.Int(cz<<4|int32(z)&15))
}
