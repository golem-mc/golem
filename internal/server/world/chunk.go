package world

import (
	"maps"
	"math/bits"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
)

const (
	sectionSize      = 16
	blocksPerSection = sectionSize * sectionSize * sectionSize

	minIndirectBits = 4
	maxIndirectBits = 8
	directBits      = 16

	minBiomeBits     = 1
	maxBiomeBits     = 3
	biomesPerSection = 4 * 4 * 4
)

var (
	plainsBiome     = registry.MustID("minecraft:worldgen/biome", "minecraft:plains")
	biomeDirectBits = func() int {
		reg, _ := registry.Get("minecraft:worldgen/biome")
		return bits.Len(uint(max(len(reg.Entries), 2) - 1))
	}()
)

type Chunk struct {
	generatedEntities []nbt.Compound
	generationWorld   *World

	x, z int32

	sections [sectionCount]section
	// shared is set, under the world's write lock, when the chunk joins a
	shared bool
	biome  int32

	dataVersion int32
	// under the same world lock as the counts.
	randomTickSections uint32

	inhabitedTime int64

	// pluginData is private saved data, guarded by the world lock.
	pluginData nbt.Compound

	// do not allocate a full BlockEntity; guarded by World.mu.
	pistonRides          map[int64]pistonRide
	pistonHandles        map[int64]*PistonBlockEntity
	carriedBlockEntities nbt.List
	// entry drops it (removeCarriedBlockEntity). Guarded by World.mu.
	hiveTicks       map[[3]int32]int32
	carriedHandles  map[int64]*CarriedBlockEntity
	tickingCarried  int
	carriedEntities nbt.List
	carriedRoot     nbt.Compound
	liveStarts      map[string]func() nbt.Compound

	loadedTicks []loadedTick

	lastUpdate  int64
	entities    map[int64]*BlockEntity
	entityOrder []int64
	// carriedBlockEntities and hiveTicks, guarded by World.mu.
	entityGen uint64

	pendingGenerated []posKey

	encoded []byte
	// packetMu serializes packet snapshots, taken before World.mu and never
	packetMu   sync.Mutex
	packet     chunkPacketCache
	heightmaps []byte
	stale      bool
	// writes counts stale marks, so a form built under the read lock is kept
	writes uint64

	// the write lock, so a shadow reads the live arrays with no lock.
	skyLight          [lightSections]*[lightArrayLen]byte
	blockLight        [lightSections]*[lightArrayLen]byte
	lightEncoded      []byte
	chunkLightEncoded []byte
	// w.mu only for reading. Cache reads also take lightFormsMu; writes hold
	lightFormsInit     bool
	lightFormsMu       sync.Mutex
	lightFormsRetained bool
	lightCorrect       bool
	rewriteOnLoad      bool
	lightBorrowed      [2]uint32
	lightGen           uint64
	lightDirty         [sectionSize]uint16
	lightCells         []uint32
	lightOverflow      bool
	lightBands         uint32
}

func (c *Chunk) X() int32 { return c.x }

func (c *Chunk) Z() int32 { return c.z }

func (c *Chunk) BiomeAt(x, y, z int32) int32 {
	if !contains(y) || x < 0 || x >= sectionSize || z < 0 || z >= sectionSize {
		return c.biome
	}
	local := y - worldMinY
	return c.sections[local/sectionSize].cellBiome(biomeCell(x, local%sectionSize, z))
}

type section struct {
	fill      uint16
	spawn     atomic.Pointer[spawnCollision]
	tickMask  atomic.Pointer[randomTickMask]
	blocks    atomic.Pointer[blockWords]
	biome     int32
	biomes    []int32
	biomeGrid atomic.Pointer[biomeSnapshot] // immutable raw cells for lock-free zoom reads

	ticking  int
	emitting int
	// sculk indexes listeners and catalysts under the world lock on shared chunks.
	sculk     *sectionSculkCells
	colliding int
	rods      int
	eggs      int
	portals   int
	pois      int
	// touches is read through the near cache without the world lock.
	touches atomic.Int32
	shapes  atomic.Int32
	// comparators is guarded by the world lock once the chunk is shared.
	comparators int32
	crossings   int32
}

func newChunk(x, z int32) *Chunk {
	c := &Chunk{x: x, z: z, biome: plainsBiome}
	for i := range c.sections {
		c.sections[i].fill = airState
		c.sections[i].biome = plainsBiome
	}
	return c
}

func blockIndex(x, y, z int32) int {
	return int(y<<8 | z<<4 | x)
}

func biomeCell(x, y, z int32) int {
	return int(y>>2<<4 | z>>2<<2 | x>>2)
}

func contains(y int32) bool {
	return y >= worldMinY && y < worldMinY+worldHeight
}

func (c *Chunk) SetBlock(x, y, z int32, state uint16) {
	if !contains(y) || x < 0 || x >= sectionSize || z < 0 || z >= sectionSize {
		return
	}
	y -= worldMinY
	s, i := &c.sections[y/sectionSize], blockIndex(x, y%sectionSize, z)
	c.setIndexed(s, i, x, y, z, state, registry.SameLight(s.at(i), state))
}

func (c *Chunk) setIndexed(s *section, i int, x, y, z int32, state uint16, sameLight bool) {
	if !sameLight {
		c.lightDirty[x] |= 1 << z
		c.markLightCell(x, y, z)
	}
	wasTicking := c.shared && s.ticking > 0
	s.set(i, state, c.shared)
	if c.shared && (s.ticking > 0) != wasTicking {
		c.setRandomTickSection(y/sectionSize, s.ticking > 0)
	}
}

func (c *Chunk) setRandomTickSection(si int32, ticking bool) {
	if ticking {
		c.randomTickSections |= 1 << si
	} else {
		c.randomTickSections &^= 1 << si
	}
}

func (c *Chunk) rebuildRandomTickSections() {
	c.randomTickSections = 0
	for i := range c.sections {
		if c.sections[i].ticking > 0 {
			c.randomTickSections |= 1 << i
		}
	}
}

func (c *Chunk) scheduleGenerated(x, y, z int32) {
	c.pendingGenerated = append(c.pendingGenerated, posKey{x, y, z})
}

func (c *Chunk) BlockAt(x, y, z int32) uint16 {
	ly := uint32(y - worldMinY)
	if ly >= worldHeight || uint32(x|z) >= sectionSize {
		return airState
	}
	s := &c.sections[ly>>4]
	if b := s.blocks.Load(); b != nil {
		return b.get(int(ly&15<<8 | uint32(z)<<4 | uint32(x)))
	}
	return s.fill
}

// sharedBlockAt is BlockAt for a reader holding no lock on a shared chunk's
func (c *Chunk) sharedBlockAt(x, y, z int32) uint16 {
	ly := uint32(y - worldMinY)
	if ly >= worldHeight {
		return airState
	}
	s := &c.sections[ly>>4]
	if b := s.blocks.Load(); b != nil {
		return b.load(int(ly&15<<8 | uint32(z)<<4 | uint32(x)))
	}
	return s.fill
}

func (c *Chunk) Fill(fromY, toY int32, state uint16) {
	fromY = max(fromY, worldMinY)
	toY = min(toY, worldMinY+worldHeight)

	for y := fromY; y < toY; {
		si := (y - worldMinY) / sectionSize
		s := &c.sections[si]
		baseY := worldMinY + si*sectionSize
		endY := min(toY, baseY+sectionSize)
		if y == baseY && endY-y == sectionSize && !c.shared {
			s.setAll(state)
			y = endY
			continue
		}
		for ; y < endY; y++ {
			for z := range int32(sectionSize) {
				for x := range int32(sectionSize) {
					s.set(blockIndex(x, y-baseY, z), state, c.shared)
				}
			}
		}
		if c.shared {
			c.setRandomTickSection(si, s.ticking > 0)
		}
	}
}

func (c *Chunk) SetBiome(biome int32) {
	c.biome = biome
	for i := range c.sections {
		c.sections[i].biome = biome
		c.sections[i].biomes = nil
		c.sections[i].biomeGrid.Store(nil)
	}
}

func (c *Chunk) SetCellBiome(x, y, z int32, biome int32) {
	if !contains(y) || x < 0 || x >= sectionSize || z < 0 || z >= sectionSize {
		return
	}
	local := y - worldMinY
	c.sections[local/sectionSize].setCell(biomeCell(x, local%sectionSize, z), biome)
}

func (s *section) at(i int) uint16 {
	if b := s.blocks.Load(); b != nil {
		return b.get(i)
	}
	return s.fill
}

func (s *section) isUniform(state uint16) bool {
	return s.blocks.Load() == nil && s.fill == state
}

func (s *section) set(i int, state uint16, shared bool) {
	old := s.at(i)
	if old == state {
		return
	}
	if cache := s.spawn.Load(); cache != nil && spawnCollisionBits(old) != spawnCollisionBits(state) {
		if cache == &spawnAll || cache == &spawnNone {
			s.spawn.Store(nil)
		} else if shift := 2 * (i & 31); cache[i>>5].Load()>>shift&3 != 0 {
			word := cache[i>>5].Load()
			cache[i>>5].Store(word&^(3<<shift) | spawnCollisionBits(state)<<shift)
		}
	}
	if b := s.blocks.Load(); b != nil {
		if next := b.put(i, state, shared); next != b {
			s.blocks.Store(next)
		}
	} else {
		// Filled before it is stored, so a lock-free reader that loads the
		b = newBlockWords(s.fill)
		b = b.put(i, state, false)
		s.blocks.Store(b)
	}
	if newTick, oldTick := randomlyTicking(state), randomlyTicking(old); newTick != oldTick {
		if m := s.tickMask.Load(); m != nil {
			m.flip(i)
		}
		if newTick {
			s.ticking++
		} else {
			s.ticking--
		}
	}
	if registry.LightEmission(state) > 0 {
		s.emitting++
	}
	if registry.LightEmission(old) > 0 {
		s.emitting--
	}
	if MayCollide(state) {
		s.colliding++
	}
	if MayCollide(old) {
		s.colliding--
	}
	if isLightningRod(state) {
		s.rods++
	}
	if isLightningRod(old) {
		s.rods--
	}
	if IsTurtleEgg(state) {
		s.eggs++
	}
	if IsTurtleEgg(old) {
		s.eggs--
	}
	block, oldBlock := registry.BlockOf(state), registry.BlockOf(old)
	if kind, was := sculkCellKindOf(block), sculkCellKindOf(oldBlock); kind != was {
		s.updateSculkCell(uint16(i), kind, was)
	}
	switch block {
	case registry.BlockNetherPortal:
		s.portals++
	case registry.BlockComparator:
		s.comparators++
	}
	if isCrossingBlock[block] {
		s.crossings++
	}
	if isCrossingBlock[oldBlock] {
		s.crossings--
	}
	switch oldBlock {
	case registry.BlockNetherPortal:
		s.portals--
	case registry.BlockComparator:
		s.comparators--
	}
	if registry.IsPOI(state) {
		s.pois++
	}
	if registry.IsPOI(old) {
		s.pois--
	}
	if isTouchBlock[block] {
		s.touches.Add(1)
	}
	if isTouchBlock[oldBlock] {
		s.touches.Add(-1)
	}
	if shape, was := isShapeBlock[block], isShapeBlock[oldBlock]; shape != was {
		if shape {
			s.shapes.Add(1)
		} else {
			s.shapes.Add(-1)
		}
	}
}

func (s *section) setAll(state uint16) {
	s.spawn.Store(nil)
	s.fill = state
	s.blocks.Store(nil)
	s.recalcCounts()
}

func (s *section) recalcCounts() {
	s.tickMask.Store(nil)
	s.ticking, s.emitting, s.rods, s.eggs, s.portals, s.pois = 0, 0, 0, 0, 0, 0
	s.sculk = nil
	s.touches.Store(0)
	s.shapes.Store(0)
	s.colliding, s.comparators, s.crossings = 0, 0, 0
	var touches, shapes int32
	var sculk [sculkCellKinds]int
	blocks := s.blocks.Load()
	switch {
	case blocks == nil:
		if kind := s.countState(s.fill, blocksPerSection, &touches, &shapes); kind != noSculkCell {
			cells := make([]uint16, blocksPerSection)
			for i := range cells {
				cells[i] = uint16(i)
			}
			*s.sculkList(kind) = cells
		}
	case blocks.palette == nil:
		for i := range blocksPerSection {
			if kind := s.countState(blocks.get(i), 1, &touches, &shapes); kind != noSculkCell {
				cells := s.sculkList(kind)
				*cells = append(*cells, uint16(i))
			}
		}
	default:
		var freq [1 << maxIndirectBits]uint16
		i := 0
		for _, word := range blocks.words {
			for j := 0; j < blocks.perWord && i < blocksPerSection; j++ {
				freq[word&blocks.mask]++
				word >>= blocks.bits
				i++
			}
		}
		for slot := range min(blocks.used, len(freq)) {
			if n := freq[slot]; n > 0 {
				if kind := s.countState(uint16(blocks.palette[slot]), int(n), &touches, &shapes); kind != noSculkCell {
					sculk[kind] += int(n)
				}
			}
		}
		if sculk != [sculkCellKinds]int{} {
			s.indexDecodedSculkCells(blocks, sculk)
		}
	}
	s.touches.Store(touches)
	s.shapes.Store(shapes)
}

func (s *section) countState(state uint16, n int, touches, shapes *int32) sculkCellKind {
	if randomlyTicking(state) {
		s.ticking += n
	}
	if registry.LightEmission(state) > 0 {
		s.emitting += n
	}
	if MayCollide(state) {
		s.colliding += n
	}
	if isLightningRod(state) {
		s.rods += n
	}
	if IsTurtleEgg(state) {
		s.eggs += n
	}
	block := registry.BlockOf(state)
	switch block {
	case registry.BlockNetherPortal:
		s.portals += n
	case registry.BlockComparator:
		s.comparators += int32(n)
	}
	if isCrossingBlock[block] {
		s.crossings += int32(n)
	}
	if registry.IsPOI(state) {
		s.pois += n
	}
	if isTouchBlock[block] {
		*touches += int32(n)
	}
	if isShapeBlock[block] {
		*shapes += int32(n)
	}
	return sculkCellKindOf(block)
}

var scratchBuffers = sync.Pool{New: func() any { return new(protocol.Buffer) }}

func scratchBuffer() *protocol.Buffer {
	b := scratchBuffers.Get().(*protocol.Buffer)
	b.Reset()
	return b
}

func (s *section) encode(b *protocol.Buffer) {
	if blocks := s.blocks.Load(); blocks == nil {
		var nonAir, fluids int16
		if s.fill != airState {
			nonAir = blocksPerSection
		}
		if registry.FluidStates[s.fill] {
			fluids = blocksPerSection
		}
		b.PutI16(nonAir)
		b.PutI16(fluids)
		b.PutU8(0)
		b.PutVarInt(int32(s.fill))
	} else {
		var states [blocksPerSection]uint16
		blocks.unpack(&states)
		var nonAir, fluids int16
		for _, state := range states {
			if state != airState {
				nonAir++
			}
			if registry.FluidStates[state] {
				fluids++
			}
		}
		b.PutI16(nonAir)
		b.PutI16(fluids)
		putBlockStates(b, &states)
	}
	s.putBiomes(b)
}

func putBlockStates(b *protocol.Buffer, states *[blocksPerSection]uint16) {
	palette, slots := paletteOf(states)
	defer releasePalette(palette, slots)
	switch {
	case len(palette) == 1:
		b.PutU8(0)
		b.PutVarInt(int32(palette[0]))
	case len(palette) <= 1<<maxIndirectBits:
		entryBits := max(minIndirectBits, bits.Len(uint(len(palette)-1)))
		b.PutU8(uint8(entryBits))
		b.PutVarInt(int32(len(palette)))
		for _, state := range palette {
			b.PutVarInt(int32(state))
		}
		if entryBits == 4 {
			const entriesPerWord = 64 / 4
			for i := 0; i < len(states); i += entriesPerWord {
				group := states[i : i+entriesPerWord]
				var word uint64
				for _, g := range slices.Backward(group) {
					word = word<<4 | uint64(slots[g]-1)
				}
				b.PutI64(int64(word))
			}
			return
		}
		putPacked(b, entryBits, blocksPerSection, func(i int) uint64 { return uint64(slots[states[i]] - 1) })
	default:
		b.PutU8(directBits)
		putPacked(b, directBits, blocksPerSection, func(i int) uint64 { return uint64(states[i]) })
	}
}

func (s *section) cellBiome(cell int) int32 {
	if s.biomes == nil {
		return s.biome
	}
	return s.biomes[cell]
}

func (s *section) setCell(cell int, biome int32) {
	if s.biomes == nil {
		if biome == s.biome {
			return
		}
		s.biomes = make([]int32, biomesPerSection)
		for i := range s.biomes {
			s.biomes[i] = s.biome
		}
	}
	s.biomes[cell] = biome
	s.biomeGrid.Store(nil)
}

func (s *section) putBiomes(b *protocol.Buffer) {
	if s.biomes == nil {
		b.PutU8(0)
		b.PutVarInt(s.biome)
		return
	}

	var paletteBuf [biomesPerSection]int32
	var index [biomesPerSection]uint16
	palette := paletteBuf[:s.biomePalette(&paletteBuf, &index)]
	if len(palette) <= 1<<maxBiomeBits {
		entryBits := max(minBiomeBits, bits.Len(uint(len(palette)-1)))
		b.PutU8(uint8(entryBits))
		b.PutVarInt(int32(len(palette)))
		for _, biome := range palette {
			b.PutVarInt(biome)
		}
		putPacked(b, entryBits, len(s.biomes), func(i int) uint64 {
			return uint64(index[i])
		})
		return
	}

	b.PutU8(uint8(biomeDirectBits))
	putPacked(b, biomeDirectBits, len(s.biomes), func(i int) uint64 {
		return uint64(s.biomes[i])
	})
}

func (s *section) biomePalette(palette *[biomesPerSection]int32, index *[biomesPerSection]uint16) int {
	var slots [registry.BiomeCount]uint8
	n := 0
	for cell, biome := range s.biomes {
		var slot int
		if uint32(biome) < registry.BiomeCount {
			if slots[biome] == 0 {
				palette[n] = biome
				n++
				slots[biome] = uint8(n)
			}
			slot = int(slots[biome]) - 1
		} else {
			slot = slices.Index(palette[:n], biome)
			if slot < 0 {
				slot = n
				palette[n] = biome
				n++
			}
		}
		index[cell] = uint16(slot)
	}
	return n
}

func putPacked(b *protocol.Buffer, entryBits, count int, at func(int) uint64) {
	perLong := 64 / entryBits
	for i := 0; i < count; i += perLong {
		var packed uint64
		for j := 0; j < perLong && i+j < count; j++ {
			packed |= at(i+j) << (j * entryBits)
		}
		b.PutI64(int64(packed))
	}
}

func (c *Chunk) structuresTag(key string) nbt.Compound {
	if c.carriedRoot == nil {
		c.carriedRoot = nbt.Compound{}
	}
	structures, ok := nbt.Get[nbt.Compound](c.carriedRoot, "structures")
	if !ok {
		structures = nbt.Compound{}
		c.carriedRoot["structures"] = structures
	}
	tag, ok := nbt.Get[nbt.Compound](structures, key)
	if !ok {
		tag = nbt.Compound{}
		structures[key] = tag
	}
	return tag
}

func (c *Chunk) setStructureStart(id string, start nbt.Compound) {
	c.structuresTag("starts")[id] = start
}

func (c *Chunk) setLiveStructureStart(id string, start func() nbt.Compound) {
	c.setStructureStart(id, start())
	if c.liveStarts == nil {
		c.liveStarts = map[string]func() nbt.Compound{}
	}
	c.liveStarts[id] = start
}

func (c *Chunk) savedRoot() nbt.Compound {
	if len(c.liveStarts) == 0 {
		return c.carriedRoot
	}
	structureView, _ := nbt.Get[nbt.Compound](c.carriedRoot, "structures")
	structures := maps.Clone(structureView)
	startsView, _ := nbt.Get[nbt.Compound](structures, "starts")
	starts := maps.Clone(startsView)
	for id, start := range c.liveStarts {
		starts[id] = start()
	}
	structures["starts"] = starts
	root := maps.Clone(c.carriedRoot)
	root["structures"] = structures
	return root
}

func (c *Chunk) setStructureReferences(id string, refs []int64) {
	c.structuresTag("References")[id] = nbt.LongArray(refs)
}

func (c *Chunk) GeneratedTicks() [][3]int32 {
	var out [][3]int32
	for _, p := range c.pendingGenerated {
		out = append(out, [3]int32{c.x*16 + p[0], p[1], c.z*16 + p[2]})
	}
	return out
}

func (c *Chunk) BlockEntitiesNBT() []nbt.Compound {
	var out []nbt.Compound
	all := append(encodeBlockEntities(c.blockEntities()), c.encodePistonRides()...)
	all = append(all, c.savedCarriedEntries()...)
	for _, tag := range all {
		if compound, ok := nbt.CompoundView(tag); ok {
			out = append(out, compound)
		}
	}
	return out
}

func (c *Chunk) StructureStarts() []string {
	structures, _ := nbt.Get[nbt.Compound](c.carriedRoot, "structures")
	starts, _ := nbt.Get[nbt.Compound](structures, "starts")
	var out []string
	for id, tag := range starts {
		if start, ok := nbt.CompoundView(tag); ok {
			if x, _ := nbt.IntField(start, "ChunkX"); x == c.x {
				if z, _ := nbt.IntField(start, "ChunkZ"); z == c.z {
					out = append(out, id)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}
