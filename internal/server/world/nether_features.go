package world

//go:generate go run ../../../tools/gen nether-features

import (
	"container/list"
	_ "embed"
	"strings"
	"sync"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/registry"
)

const netherGenHeight = 256

const netherMaxGenY = netherTop - 1

const shapedTerrainCap = 4096

type shapedTerrain struct {
	fluidUpdates   []posKey
	fill           [sectionCount]uint16
	blocks         [sectionCount]*blockWords
	maxOceanFloorY int32
	wg             [2][256]int32
}

func (t *shapedTerrain) blockAt(x, y, z int32) uint16 {
	if !contains(y) {
		return airState
	}
	y -= worldMinY
	if b := t.blocks[y/sectionSize]; b != nil {
		return b.get(blockIndex(x, y%sectionSize, z))
	}
	return t.fill[y/sectionSize]
}

func (t *shapedTerrain) keep(c *Chunk, clone bool) {
	t.fluidUpdates = append([]posKey(nil), c.pendingGenerated...)
	for i := range c.sections {
		t.fill[i] = c.sections[i].fill
		b := c.sections[i].blocks.Load()
		if clone && b != nil {
			b = b.clone()
		}
		t.blocks[i] = b
	}
	t.maxOceanFloorY = t.oceanFloorCeiling()
}

func (t *shapedTerrain) restore(c *Chunk) {
	c.pendingGenerated = append(c.pendingGenerated[:0], t.fluidUpdates...)
	for i := range c.sections {
		s := &c.sections[i]
		s.fill = t.fill[i]
		var b *blockWords
		if t.blocks[i] != nil {
			b = t.blocks[i].clone()
		}
		s.spawn.Store(nil)
		s.blocks.Store(b)
		s.recalcCounts()
	}
}

type terrainEntry struct {
	pos    ChunkPos
	t      *shapedTerrain
	ready  chan struct{}
	finals uint32
	elem   *list.Element
}

type shapedTerrainCache struct {
	mu          sync.Mutex
	byPos       map[ChunkPos]*terrainEntry
	lru         list.List
	cap         int
	compressing map[ChunkPos]*terrainEntry
	cold        map[ChunkPos]*coldTerrain
	coldLRU     list.List
	coldBytes   int
}

// takeBack: callers hold c.mu.
func (c *shapedTerrainCache) takeBack(pos ChunkPos) *terrainEntry {
	e := c.compressing[pos]
	if e != nil {
		delete(c.compressing, pos)
		e.elem = c.lru.PushFront(e)
		c.byPos[pos] = e
	}
	return e
}

func (c *shapedTerrainCache) cached(pos ChunkPos) *shapedTerrain {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.byPos[pos]
	if e == nil && c.compressing[pos] != nil {
		e = c.takeBack(pos)
	}
	if e != nil {
		select {
		case <-e.ready:
			c.lru.MoveToFront(e.elem)
			return e.t
		default:
		}
	}
	return nil
}

func (c *shapedTerrainCache) of(pos ChunkPos, shaped *Chunk, limit chan struct{}, shape func(*Chunk)) *shapedTerrain {
	c.mu.Lock()
	if c.byPos == nil {
		c.byPos = map[ChunkPos]*terrainEntry{}
	}
	e := c.byPos[pos]
	if e == nil {
		e = c.takeBack(pos)
	}
	if e != nil {
		c.lru.MoveToFront(e.elem)
		c.mu.Unlock()
		<-e.ready
		return e.t
	}
	e = &terrainEntry{pos: pos, ready: make(chan struct{})}
	e.elem = c.lru.PushFront(e)
	c.byPos[pos] = e
	cold := c.cold[pos]
	if cold != nil {
		e.finals = cold.finals
		c.removeCold(cold)
	}
	c.mu.Unlock()
	var t *shapedTerrain
	if cold != nil && shaped == nil {
		t = inflateTerrain(cold)
	}
	switch {
	case t != nil:
	case shaped != nil:
		t = &shapedTerrain{}
		t.keep(shaped, true)
	default:
		t = &shapedTerrain{}
		if limit != nil {
			limit <- struct{}{}
		}
		chunk := newChunk(pos.X, pos.Z)
		shape(chunk)
		t.keep(chunk, false)
		if limit != nil {
			<-limit
		}
	}
	c.mu.Lock()
	e.t = t
	close(e.ready)
	victims := c.evict()
	c.mu.Unlock()
	c.spill(victims)
	return t
}

func (c *shapedTerrainCache) remove(e *terrainEntry) {
	delete(c.byPos, e.pos)
	c.lru.Remove(e.elem)
}

func (c *shapedTerrainCache) evict() (victims []*terrainEntry) {
	limit := c.cap
	if limit == 0 {
		limit = shapedTerrainCap
	}
	for elem := c.lru.Back(); elem != nil && len(c.byPos) > limit; {
		e := elem.Value.(*terrainEntry)
		elem = elem.Prev()
		select {
		case <-e.ready:
			c.remove(e)
			if c.compressing == nil {
				c.compressing = map[ChunkPos]*terrainEntry{}
			}
			c.compressing[e.pos] = e
			victims = append(victims, e)
		default:
		}
	}
	return victims
}

func (c *shapedTerrainCache) markFinal(pos ChunkPos) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for dx := int32(-2); dx <= 2; dx++ {
		for dz := int32(-2); dz <= 2; dz++ {
			p := ChunkPos{X: pos.X + dx, Z: pos.Z + dz}
			bit := uint32(1) << ((2-dz)*5 + 2 - dx)
			if e := c.byPos[p]; e != nil {
				e.finals |= bit
				if e.finals == 1<<25-1 {
					c.remove(e)
				}
			} else if e := c.compressing[p]; e != nil {
				e.finals |= bit
				if e.finals == 1<<25-1 {
					delete(c.compressing, p)
				}
			} else if e := c.cold[p]; e != nil {
				e.finals |= bit
				if e.finals == 1<<25-1 {
					c.removeCold(e)
				}
			}
		}
	}
}

func (g *NetherGenerator) cachedTerrain(cx, cz int32) *shapedTerrain {
	return g.cache.cached(ChunkPos{X: cx, Z: cz})
}

func (g *NetherGenerator) terrainOf(cx, cz int32, shaped *Chunk) *shapedTerrain {
	return g.cache.of(ChunkPos{X: cx, Z: cz}, shaped, g.shapers, func(c *Chunk) {
		g.buildTerrain(c, true)
	})
}

func newNetherRegion(g *NetherGenerator, c *Chunk) *decorRegion {
	r := newDecorRegion(g, c, 0, netherGenHeight)
	r.g = g
	r.biomes = map[ChunkPos]netherQuarts{}
	return r
}

func (g *NetherGenerator) decor() *decorState { return &g.decorState }

func (g *NetherGenerator) biomeIndex(r *decorRegion, x, y, z int32) uint {
	return uint(r.biomeAt(x, y, z))
}

func (r *decorRegion) biomeAt(x, y, z int32) levelgen.NetherBiome {
	qx, _, qz := levelgen.ZoomedQuart(r.g.zoomSeed, x, y, z)
	return r.quartBiome(qx, qz)
}

func (r *decorRegion) quartBiome(qx, qz int32) levelgen.NetherBiome {
	key := ChunkPos{X: qx >> 2, Z: qz >> 2}
	q, ok := r.biomes[key]
	if !ok {
		q = r.g.quartBiomes(key.X, key.Z)
		r.biomes[key] = q
	}
	return q[(qx&3)+1][(qz&3)+1]
}

func (g *NetherGenerator) decorateNether(c *Chunk) {
	r := newNetherRegion(g, c)
	r.decorateAround(r.decorate, r.finish)
}

func (g *NetherGenerator) DecorateInOrder(seq []ChunkPos) {
	for _, pos := range seq {
		c := newChunk(pos.X, pos.Z)
		g.buildTerrain(c, true)
		r := newNetherRegion(g, c)
		g.claimAll()
		r.decorateChunk(pos, r.decorate)
		g.releaseAll()
	}
}

func (r *decorRegion) finish(own *decorProto) {
	c := r.center
	r.reconnectShapes(own)
	var dummies []dummyEntity
	for y := range int32(netherGenHeight) {
		if own.blocks[y>>4] == nil {
			continue
		}
		for z := range int32(sectionSize) {
			for x := range int32(sectionSize) {
				if s, ok := own.get(x, y, z); ok {
					c.SetBlock(x, y, z, s)
					dummies = appendDummy(dummies, c.x*sectionSize+x, y, c.z*sectionSize+z, s)
				}
			}
		}
	}
	for _, k := range own.sources {
		c.scheduleGenerated(k[0], k[1], k[2])
	}
	own.transferFluidTicks(c, 0)
	for _, be := range own.entities {
		be.place(c, 0)
	}
	c.promoteDummies(dummies)
}

func (r *decorRegion) decorate(nx, nz int32) {
	r.nx, r.nz = nx, nz
	var possible uint8
	for qx := (nx - 1) * 4; qx < (nx+2)*4; qx++ {
		for qz := (nz - 1) * 4; qz < (nz+2)*4; qz++ {
			possible |= 1 << r.quartBiome(qx, qz)
		}
	}
	ox, oz := nx*sectionSize, nz*sectionSize
	seed := r.rng.SetDecorationSeed(r.g.seed, ox, oz)
	bastionDone, fortressDone := false, false
	for i := range r.g.placed {
		f := &r.g.placed[i]
		if !bastionDone && f.feature.Slot.Step >= bastionStep {
			bastionDone = true
			r.placeSurfaceStructures(seed, nx, nz)
		}
		if !fortressDone && f.feature.Slot.Step >= fortressWritingStep {
			fortressDone = true
			r.placeFortress(seed, nx, nz)
			r.placeFossils(nx, nz)
		}
		if f.feature.Biomes&possible == 0 {
			continue
		}
		r.rng.SetFeatureSeed(seed, f.feature.Slot.Index, f.feature.Slot.Step)
		r.walk(f.mods, [3]int32{ox, 0, oz}, f.place)
	}
	if !bastionDone {
		r.placeSurfaceStructures(seed, nx, nz)
	}
	if !fortressDone {
		r.placeFortress(seed, nx, nz)
		r.placeFossils(nx, nz)
	}
}

type netherPlaced struct {
	feature levelgen.NetherFeature
	mods    []placementMod
	place   func(r *decorRegion, p [3]int32)
}

func (g *NetherGenerator) initNetherFeatures() {
	var (
		lo4, hi4   = int32(4), int32(netherMaxGenY - 4)
		lo10, hi10 = int32(10), int32(netherMaxGenY - 10)
	)
	air := func(r *decorRegion, p [3]int32) bool { return r.isAir(p[0], p[1], p[2]) }
	patchOffset := offsetMod(7, 3)
	airFilter := filterMod(air)
	ground := func(state uint16) placementMod {
		return filterMod(func(r *decorRegion, p [3]int32) bool {
			return air(r, p) && r.get(p[0], p[1]-1, p[2]) == state
		})
	}
	netherrackOnly := func(s uint16) bool { return s == registry.BlockNetherrack.DefaultState() }
	delta := deltaConfig{
		contents: registry.BlockLava.DefaultState(), rim: registry.BlockMagmaBlock.DefaultState(),
		size:    func(rng *levelgen.WorldgenRandom) int32 { return rng.NextIntN(5) + 3 },
		rimSize: func(rng *levelgen.WorldgenRandom) int32 { return rng.NextIntN(3) },
	}
	deltaSprings := map[uint16]bool{
		registry.BlockNetherrack.DefaultState(): true, registry.BlockSoulSand.DefaultState(): true, registry.BlockGravel.DefaultState(): true,
		registry.BlockMagmaBlock.DefaultState(): true, registry.BlockBlackstone.DefaultState(): true,
	}
	deltaSpring := func(s uint16) bool { return deltaSprings[s] }
	baseStone := func(s uint16) bool {
		return s == registry.BlockNetherrack.DefaultState() || s == registry.BlockBasalt.DefaultState() || s == registry.BlockBlackstone.DefaultState()
	}
	setIf := func(state uint16, survives func(r *decorRegion, p [3]int32) bool) func(*decorRegion, [3]int32) {
		return func(r *decorRegion, p [3]int32) {
			if survives(r, p) {
				r.set(p[0], p[1], p[2], state)
			}
		}
	}
	fireSurvives := func(r *decorRegion, p [3]int32) bool {
		return registry.FaceSturdy(r.get(p[0], p[1]-1, p[2]), dirUp, registry.SupportFull)
	}
	mushroomSurvives := func(r *decorRegion, p [3]int32) bool {
		return placementSurvives(r, registry.BlockBrownMushroom.DefaultState(), p[0], p[1], p[2])
	}
	ore := func(state uint16, size int32) func(*decorRegion, [3]int32) {
		cfg := &oreConfig{size: size, targets: []oreTarget{{
			test: func(_ *registry.BlockTagLookup, s uint16, _ int32) bool { return netherrackOnly(s) }, state: state,
		}}}
		return func(r *decorRegion, p [3]int32) { r.placeOre(p, cfg) }
	}
	scattered := func(size int32) func(*decorRegion, [3]int32) {
		cfg := &oreConfig{size: size, discard: 1, targets: []oreTarget{{
			test: func(_ *registry.BlockTagLookup, s uint16, _ int32) bool { return baseStone(s) }, state: registry.BlockAncientDebris.DefaultState(),
		}}}
		return func(r *decorRegion, p [3]int32) { r.placeScatteredOre(p, cfg) }
	}
	blobs := func(state uint16) func(*decorRegion, [3]int32) {
		cfg := &replaceBlobsConfig{target: registry.BlockNetherrack.DefaultState(), state: state, radius: func(rng *levelgen.WorldgenRandom) int32 { return rng.NextIntN(5) + 3 }}
		return func(r *decorRegion, p [3]int32) { r.placeReplaceBlobs(p, cfg) }
	}
	spring := func(valid func(uint16) bool, requiresBelow bool, rocks, holes int) func(*decorRegion, [3]int32) {
		return func(r *decorRegion, p [3]int32) {
			r.placeSpring(registry.BlockLava.DefaultState(), p, valid, requiresBelow, rocks, holes)
		}
	}
	crimsonRoots := func(b placementMod) ([]placementMod, func(*decorRegion, [3]int32)) {
		mods := []placementMod{heightUniformMod(0, netherMaxGenY), b, countMod(96), patchOffset, airFilter}
		return mods, func(r *decorRegion, p [3]int32) {
			if netherPlantSupport(r.get(p[0], p[1]-1, p[2])) {
				r.set(p[0], p[1], p[2], registry.BlockCrimsonRoots.DefaultState())
			}
		}
	}

	type def func(biome placementMod) ([]placementMod, func(*decorRegion, [3]int32))
	band := func(count placementMod, lo, hi int32, place func(*decorRegion, [3]int32)) def {
		return func(b placementMod) ([]placementMod, func(*decorRegion, [3]int32)) {
			return []placementMod{count, inSquareMod, heightUniformMod(lo, hi), b}, place
		}
	}
	patch := func(count, height placementMod, filter placementMod, place func(*decorRegion, [3]int32)) def {
		return func(b placementMod) ([]placementMod, func(*decorRegion, [3]int32)) {
			head := []placementMod{inSquareMod, height, b, countMod(96), patchOffset, filter}
			if count != nil {
				head = append([]placementMod{count}, head...)
			}
			return head, place
		}
	}
	single := func(height placementMod, place func(*decorRegion, [3]int32)) def {
		return func(b placementMod) ([]placementMod, func(*decorRegion, [3]int32)) {
			return []placementMod{inSquareMod, height, b}, place
		}
	}
	layered := func(count int32, place func(*decorRegion, [3]int32)) def {
		return func(b placementMod) ([]placementMod, func(*decorRegion, [3]int32)) {
			return []placementMod{countOnEveryLayerMod(count), b}, place
		}
	}
	fireCount := countUniformMod(0, 5)
	fireHeight := heightUniformMod(lo4, hi4)
	soulBase := func(r *decorRegion, p [3]int32) bool {
		s := r.get(p[0], p[1]-1, p[2])
		return s == registry.BlockSoulSoil.DefaultState() || s == registry.BlockSoulSand.DefaultState()
	}
	defs := map[string]def{
		"minecraft:spring_open":          band(countMod(8), lo4, hi4, spring(netherrackOnly, false, 4, 1)),
		"minecraft:spring_closed":        band(countMod(16), lo10, hi10, spring(netherrackOnly, false, 5, 0)),
		"minecraft:spring_closed_double": band(countMod(32), lo10, hi10, spring(netherrackOnly, false, 5, 0)),
		"minecraft:spring_delta":         band(countMod(16), lo4, hi4, spring(deltaSpring, true, 4, 1)),

		"minecraft:patch_fire":      patch(fireCount, fireHeight, ground(registry.BlockNetherrack.DefaultState()), setIf(registry.BlockFire.DefaultState(), fireSurvives)),
		"minecraft:patch_soul_fire": patch(fireCount, fireHeight, ground(registry.BlockSoulSoil.DefaultState()), setIf(registry.BlockSoulFire.DefaultState(), soulBase)),

		"minecraft:ore_magma":         band(countMod(4), 27, 36, ore(registry.BlockMagmaBlock.DefaultState(), 33)),
		"minecraft:ore_soul_sand":     band(countMod(12), 0, 31, ore(registry.BlockSoulSand.DefaultState(), 12)),
		"minecraft:ore_gravel_nether": band(countMod(2), 5, 41, ore(registry.BlockGravel.DefaultState(), 33)),
		"minecraft:ore_blackstone":    band(countMod(2), 5, 31, ore(registry.BlockBlackstone.DefaultState(), 33)),
		"minecraft:ore_gold_nether":   band(countMod(10), lo10, hi10, ore(registry.BlockNetherGoldOre.DefaultState(), 10)),
		"minecraft:ore_quartz_nether": band(countMod(16), lo10, hi10, ore(registry.BlockNetherQuartzOre.DefaultState(), 14)),
		"minecraft:ore_gold_deltas":   band(countMod(20), lo10, hi10, ore(registry.BlockNetherGoldOre.DefaultState(), 10)),
		"minecraft:ore_quartz_deltas": band(countMod(32), lo10, hi10, ore(registry.BlockNetherQuartzOre.DefaultState(), 14)),
		"minecraft:basalt_blobs":      band(countMod(75), 0, netherMaxGenY, blobs(registry.BlockBasalt.DefaultState())),
		"minecraft:blackstone_blobs":  band(countMod(25), 0, netherMaxGenY, blobs(registry.BlockBlackstone.DefaultState())),

		"minecraft:delta": layered(40, func(r *decorRegion, p [3]int32) { r.placeDelta(p, &delta) }),
		"minecraft:small_basalt_columns": layered(4, func(r *decorRegion, p [3]int32) {
			g.placeBasaltColumns(r, p, 1, 4, 1, 1)
		}),
		"minecraft:large_basalt_columns": layered(2, func(r *decorRegion, p [3]int32) {
			g.placeBasaltColumns(r, p, 5, 10, 2, 3)
		}),

		"minecraft:patch_crimson_roots": crimsonRoots,
		"minecraft:crimson_fungi": layered(8, func(r *decorRegion, p [3]int32) {
			placeHugeFungus(r, p, g.fungusConfig(registry.BlockCrimsonNylium.DefaultState(), registry.BlockCrimsonStem.DefaultState(), registry.BlockNetherWartBlock.DefaultState(), true))
		}),
		"minecraft:warped_fungi": layered(8, func(r *decorRegion, p [3]int32) {
			placeHugeFungus(r, p, g.fungusConfig(registry.BlockWarpedNylium.DefaultState(), registry.BlockWarpedStem.DefaultState(), registry.BlockWarpedWartBlock.DefaultState(), false))
		}),

		"minecraft:ore_debris_small":         single(heightUniformMod(8, netherMaxGenY-8), scattered(2)),
		"minecraft:ore_ancient_debris_large": single(heightTriangleMod(8, 24), scattered(3)),

		"minecraft:brown_mushroom_nether": patch(rarityMod(2), heightUniformMod(0, netherMaxGenY), airFilter, setIf(registry.BlockBrownMushroom.DefaultState(), mushroomSurvives)),
		"minecraft:red_mushroom_nether":   patch(rarityMod(2), heightUniformMod(0, netherMaxGenY), airFilter, setIf(registry.BlockRedMushroom.DefaultState(), mushroomSurvives)),
		"minecraft:brown_mushroom_normal": patch(rarityMod(256), heightmapMotionBlockingMod, airFilter, setIf(registry.BlockBrownMushroom.DefaultState(), mushroomSurvives)),
		"minecraft:red_mushroom_normal":   patch(rarityMod(512), heightmapMotionBlockingMod, airFilter, setIf(registry.BlockRedMushroom.DefaultState(), mushroomSurvives)),
	}
	jsonFeatures := netherJSONFeatures()
	for _, f := range levelgen.NetherFeatures {
		if doc, ok := jsonFeatures[f.Name]; ok {
			mods, place := compilePlaced(doc, uint64(f.Biomes), true)
			g.placed = append(g.placed, netherPlaced{feature: f, mods: mods, place: func(r *decorRegion, p [3]int32) { place(r, p) }})
			continue
		}
		if d, ok := defs[f.Name]; ok {
			mods, place := d(biomeMod(uint64(f.Biomes)))
			g.placed = append(g.placed, netherPlaced{feature: f, mods: mods, place: place})
		}
	}
}

//go:embed nether_features.txt
var netherFeatureData string

func netherJSONFeatures() map[string]jobj {
	out := map[string]jobj{}
	for line := range strings.SplitSeq(netherFeatureData, "\n") {
		if name, doc, ok := strings.Cut(line, "\t"); ok {
			out["minecraft:"+name] = parseJSON(doc)
		}
	}
	return out
}
