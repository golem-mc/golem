package world

import (
	"sync/atomic"

	"github.com/golem-mc/golem/internal/server/world/levelgen"
	"github.com/golem-mc/golem/internal/server/world/terrain"
	"github.com/golem-mc/golem/registry"
)

type terrainSource interface {
	cachedTerrain(cx, cz int32) *shapedTerrain
	terrainOf(cx, cz int32, shaped *Chunk) *shapedTerrain
	decor() *decorState
	isAir(state uint16) bool
	biomeIndex(r *decorRegion, x, y, z int32) uint
}

type decorRegion struct {
	src            terrainSource
	g              *NetherGenerator
	minY, height   int32
	live           BlockReader
	placementWorld *World
	obstructed     func(x, y, z int32) bool
	center         *Chunk
	chunks         map[ChunkPos]*shapedTerrain
	near           [decorRegionSpan * decorRegionSpan]*shapedTerrain
	protos         [decorRegionSpan * decorRegionSpan]*decorProto
	biomes         map[ChunkPos]netherQuarts
	biomeCells     *cellReader
	rng            *levelgen.WorldgenRandom
	region         levelgen.RandomSource
	unorderedSet   bool
	nx, nz         int32
	leafLevels     [7]blockPosSet
	tested         []bool
	worldSeed      int64
	geode          *terrain.NoiseStack
}

const decorRegionSpan = 5

func (r *decorRegion) slot(x, z int32) int {
	dx, dz := x>>4-r.center.x+decorRegionSpan/2, z>>4-r.center.z+decorRegionSpan/2
	if dx < 0 || dz < 0 || dx >= decorRegionSpan || dz >= decorRegionSpan {
		return -1
	}
	return int(dz*decorRegionSpan + dx)
}

func newDecorRegion(src terrainSource, c *Chunk, minY, height int32) *decorRegion {
	r := &decorRegion{
		src:    src,
		minY:   minY,
		height: height,
		center: c,
		chunks: map[ChunkPos]*shapedTerrain{},
		rng:    levelgen.NewWorldgenRandom(0),
	}
	r.prefetch()
	return r
}

func (r *decorRegion) prefetch() {
	for i := range r.near {
		cx := r.center.x + int32(i%decorRegionSpan) - decorRegionSpan/2
		cz := r.center.z + int32(i/decorRegionSpan) - decorRegionSpan/2
		if cx == r.center.x && cz == r.center.z {
			r.near[i] = r.src.terrainOf(cx, cz, r.center)
			continue
		}
		if t := r.src.cachedTerrain(cx, cz); t != nil {
			r.near[i] = t
			continue
		}
		r.near[i] = r.src.terrainOf(cx, cz, nil)
	}
}

func (r *decorRegion) get(x, y, z int32) uint16 {
	if y < r.minY || y >= r.minY+r.height {
		return airState
	}
	if r.live != nil {
		return r.live.BlockAt(x, y, z)
	}
	if p := r.existingProto(x, z); p != nil {
		if s, ok := p.get(x, y-r.minY, z); ok {
			return s
		}
	}
	return r.terrainAt(x, y, z)
}

func (r *decorRegion) terrainAt(x, y, z int32) uint16 {
	return r.terrainChunk(x, z).blockAt(x&15, y, z&15)
}

func (r *decorRegion) terrainChunk(x, z int32) *shapedTerrain {
	if i := r.slot(x, z); i >= 0 {
		return r.near[i]
	}
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	c, ok := r.chunks[pos]
	if !ok {
		c = r.src.terrainOf(pos.X, pos.Z, nil)
		r.chunks[pos] = c
	}
	return c
}

func (r *decorRegion) BlockAt(x, y, z int32) uint16 { return r.get(x, y, z) }

func (r *decorRegion) BoolRule(rule GameRuleIndex) bool {
	if w := r.center.generationWorld; w != nil {
		return w.BoolRule(rule)
	}
	return GameRuleTable[rule].DefBool
}

func (r *decorRegion) set(x, y, z int32, state uint16) {
	r.setBlock(x, y, z, state, false)
}

func (r *decorRegion) setKnownShape(x, y, z int32, state uint16) {
	r.setBlock(x, y, z, state, true)
}

func (r *decorRegion) setBlock(x, y, z int32, state uint16, knownShape bool) {
	if y < r.minY || y >= r.minY+r.height || !r.canWrite(treePos{x, y, z}) {
		return
	}
	old := state
	if r.src.decor().lightReplay != nil {
		old = r.get(x, y, z)
	}
	proto := r.protoAt(x, z)
	proto.set(x, y-r.minY, z, state)
	if len(proto.entities) > 0 && !entityBlocks[registry.BlockOf(state)] {
		proto.dropBlockEntity(x&15, y-r.minY, z&15)
	}
	if replay := r.src.decor().lightReplay; replay != nil {
		pos := ChunkPos{X: x >> 4, Z: z >> 4}
		if light, exists := replay[pos]; exists && light.initialized {
			r.src.decor().lightDirty[pos] = true
			if light.sources != nil && !registry.SameLight(old, state) {
				i := (z&15)*16 + x&15
				light.sources[i] = updateSkySourceFloor(r.get, x, y, z, r.minY, light.sources[i])
			}
		}
	}
	if !knownShape {
		switch registry.BlockOf(state) {
		case registry.BlockBrownMushroom, registry.BlockRedMushroom:
			r.markPost(x, y, z)
		case registry.BlockMagmaBlock, registry.BlockSoulSand:
			r.markPost(x, y+1, z)
		}
	}
}

var entityBlocks = registry.BlocksWhere(func(name string) bool {
	_, ok := registry.BlockEntityTypes[name]
	return ok
})

func (r *decorRegion) existingProto(x, z int32) *decorProto {
	if i := r.slot(x, z); i >= 0 {
		return r.protos[i]
	}
	if r.placementWorld != nil {
		return r.src.decor().protos.lookup(ChunkPos{X: x >> 4, Z: z >> 4})
	}
	return nil
}

func (r *decorRegion) protoAt(x, z int32) *decorProto {
	i := r.slot(x, z)
	if i < 0 {
		return r.src.decor().protos.ensure(ChunkPos{X: x >> 4, Z: z >> 4})
	}
	if r.protos[i] == nil {
		r.protos[i] = r.src.decor().protos.ensure(ChunkPos{X: x >> 4, Z: z >> 4})
	}
	return r.protos[i]
}

func absInt32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

func (r *decorRegion) isAir(x, y, z int32) bool { return r.src.isAir(r.get(x, y, z)) }

func (r *decorRegion) motionBlockingHeight(x, z int32) int32 {
	return columnMotionBlocking(r.get, x, z, r.minY, r.minY+r.height-1, 0)
}

func columnMotionBlocking(get func(x, y, z int32) uint16, x, z, bottom, top, empty int32) int32 {
	for y := top; y >= bottom; y-- {
		if motionBlockingByState[get(x, y, z)] {
			return y + 1
		}
	}
	return empty
}

func (r *decorRegion) heightAt(match func(uint16) bool, x, z int32) int32 {
	return r.scanDown(x, z, match)
}

func (r *decorRegion) scanDown(x, z int32, hit func(uint16) bool) int32 {
	p := r.existingProto(x, z)
	t := r.terrainChunk(x, z)
	for y := r.minY + r.height - 1; y >= r.minY; {
		section := (y - worldMinY) / sectionSize
		if t.blocks[section] == nil && (p == nil || p.blocks[(y-r.minY)>>4] == nil) {
			if hit(t.fill[section]) {
				return y + 1
			}
			y = worldMinY + section*sectionSize - 1
			continue
		}
		s, ok := uint16(0), false
		if p != nil {
			s, ok = p.get(x, y-r.minY, z)
		}
		if !ok {
			s = t.blockAt(x&15, y, z&15)
		}
		if hit(s) {
			return y + 1
		}
		y--
	}
	return r.minY
}

func (r *decorRegion) bindProtos(pos ChunkPos) {
	st := &r.src.decor().protos
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			x, z := (pos.X+dx)*sectionSize, (pos.Z+dz)*sectionSize
			i := r.slot(x, z)
			if r.protos[i] == nil {
				r.protos[i] = st.lookup(ChunkPos{X: pos.X + dx, Z: pos.Z + dz})
			}
			if r.protos[i] != nil {
				st.touch(r.protos[i])
			}
		}
	}
}

type placementMod func(r *decorRegion, p [3]int32, next walkNext)

func (r *decorRegion) walk(mods []placementMod, p [3]int32, place func(*decorRegion, [3]int32)) {
	walkNext{r, mods, place}.call(p)
}

type walkNext struct {
	r     *decorRegion
	mods  []placementMod
	place func(*decorRegion, [3]int32)
}

func (w walkNext) call(p [3]int32) {
	if len(w.mods) == 0 {
		w.place(w.r, p)
		return
	}
	w.mods[0](w.r, p, walkNext{w.r, w.mods[1:], w.place})
}

func countMod(n int32) placementMod {
	return func(_ *decorRegion, p [3]int32, next walkNext) {
		for range n {
			next.call(p)
		}
	}
}

func countUniformMod(lo, hi int32) placementMod {
	return func(r *decorRegion, p [3]int32, next walkNext) {
		for range r.rng.NextIntN(hi-lo+1) + lo {
			next.call(p)
		}
	}
}

func inSquareMod(r *decorRegion, p [3]int32, next walkNext) {
	x := r.rng.NextIntN(16) + p[0]
	z := r.rng.NextIntN(16) + p[2]
	next.call([3]int32{x, p[1], z})
}

func heightUniformMod(lo, hi int32) placementMod {
	return func(r *decorRegion, p [3]int32, next walkNext) {
		next.call([3]int32{p[0], r.rng.NextIntN(hi-lo+1) + lo, p[2]})
	}
}

func heightVeryBiasedMod(lo, hi, inner int32) placementMod {
	nextInt := func(r *decorRegion, a, b int32) int32 {
		if a >= b {
			return a
		}
		return r.rng.NextIntN(b-a+1) + a
	}
	return func(r *decorRegion, p [3]int32, next walkNext) {
		if hi-lo-inner+1 <= 0 {
			next.call([3]int32{p[0], lo, p[2]})
			return
		}
		i := nextInt(r, lo+inner, hi)
		j := nextInt(r, lo, i-1)
		next.call([3]int32{p[0], nextInt(r, lo, j-1+inner), p[2]})
	}
}

func heightTriangleMod(lo, hi int32) placementMod {
	return func(r *decorRegion, p [3]int32, next walkNext) {
		rg := hi - lo
		start := rg / 2
		y := lo + r.rng.NextIntN(rg-start+1) + r.rng.NextIntN(start+1)
		next.call([3]int32{p[0], y, p[2]})
	}
}

func heightmapMotionBlockingMod(r *decorRegion, p [3]int32, next walkNext) {
	if y := r.motionBlockingHeight(p[0], p[2]); y > 0 {
		next.call([3]int32{p[0], y, p[2]})
	}
}

func rarityMod(chance int32) placementMod {
	return func(r *decorRegion, p [3]int32, next walkNext) {
		if r.rng.NextFloat() < 1.0/float32(chance) {
			next.call(p)
		}
	}
}

func biomeMod(mask uint64) placementMod {
	return func(r *decorRegion, p [3]int32, next walkNext) {
		if mask&(1<<r.src.biomeIndex(r, p[0], p[1], p[2])) != 0 {
			next.call(p)
		}
	}
}

func triangle(rng *levelgen.WorldgenRandom, n int32) int32 {
	a := rng.NextIntN(n + 1)
	return a - rng.NextIntN(n+1)
}

func offsetMod(xz, y int32) placementMod {
	return func(r *decorRegion, p [3]int32, next walkNext) {
		dx := triangle(r.rng, xz)
		dy := triangle(r.rng, y)
		dz := triangle(r.rng, xz)
		next.call([3]int32{p[0] + dx, p[1] + dy, p[2] + dz})
	}
}

func filterMod(pred func(r *decorRegion, p [3]int32) bool) placementMod {
	return func(r *decorRegion, p [3]int32, next walkNext) {
		if pred(r, p) {
			next.call(p)
		}
	}
}

func (r *decorRegion) placeSpring(fluid uint16, p [3]int32, valid func(uint16) bool, requiresBelow bool, rocks, holes int) bool {
	x, y, z := p[0], p[1], p[2]
	if !valid(r.get(x, y+1, z)) {
		return false
	}
	if requiresBelow && !valid(r.get(x, y-1, z)) {
		return false
	}
	if cur := r.get(x, y, z); !r.src.isAir(cur) && !valid(cur) {
		return false
	}
	var rockCount, holeCount int
	for _, d := range [5][3]int32{{-1, 0, 0}, {1, 0, 0}, {0, 0, -1}, {0, 0, 1}, {0, -1, 0}} {
		s := r.get(x+d[0], y+d[1], z+d[2])
		if valid(s) {
			rockCount++
		}
		if r.src.isAir(s) {
			holeCount++
		}
	}
	if rockCount != rocks || holeCount != holes {
		return false
	}
	r.set(x, y, z, fluid)
	r.scheduleTick(x, y, z)
	return true
}

func (r *decorRegion) scheduleTick(x, y, z int32) {
	ps := r.protoAt(x, z)
	ps.sources = append(ps.sources, posKey{x & 15, y - r.minY, z & 15})
}

func (r *decorRegion) decorateAround(decorate func(nx, nz int32), finish func(own *decorProto)) {
	r.src.decor().decorateAround(ChunkPos{X: r.center.x, Z: r.center.z}, func(pos ChunkPos) {
		r.decorateChunk(pos, decorate)
	}, finish)
}

func (decor *decorState) decorateAround(pos ChunkPos, decorate func(ChunkPos), finish func(*decorProto)) {
	decor.claim(pos)
	defer decor.release(pos)
	st := &decor.protos
	centreFinal := st.final(pos)
	for dx := int32(-1); dx <= 1; dx++ {
		for dz := int32(-1); dz <= 1; dz++ {
			next := ChunkPos{X: pos.X + dx, Z: pos.Z + dz}
			if _, ok := st.flags(next); centreFinal && !ok {
				continue
			}
			decorate(next)
		}
	}
	own := st.ensure(pos)
	finish(own)
	st.touch(own)
	if !own.final {
		own.final = true
		st.markFinal(pos)
		decor.cache.markFinal(pos)
	}
	decor.trim()
}

func (r *decorRegion) decorateChunk(pos ChunkPos, decorate func(nx, nz int32)) {
	if r.src.decor().protos.decorated(pos) {
		return
	}
	r.bindProtos(pos)
	decorate(pos.X, pos.Z)
	r.protoAt(pos.X*sectionSize, pos.Z*sectionSize).decorated = true
}

func (r *decorRegion) regionRandom() levelgen.RandomSource {
	if r.region == nil {
		r.region = levelgen.NewXoroshiroNamedRandom(r.worldSeed, "minecraft:worldgen_region_random").At(r.nx*16, 0, r.nz*16)
	}
	return r.region
}

func (t *shapedTerrain) oceanFloorCeiling() int32 {
	for i := len(t.blocks) - 1; i >= 0; i-- {
		top := worldMinY + int32(i+1)*sectionSize
		b := t.blocks[i]
		if b == nil {
			if oceanFloorByState[t.fill[i]] {
				return top
			}
			continue
		}
		if b.palette == nil {
			return top
		}
		for _, state := range b.palette[:b.used] {
			if oceanFloorByState[uint16(state)] {
				return top
			}
		}
	}
	return worldMinY
}

func (r *decorRegion) oreBoxReachesFloor(xMin, zMin, xMax, zMax, y int32) bool {
	if y <= r.minY {
		return true
	}
	for cx := xMin >> 4; cx <= xMax>>4; cx++ {
		for cz := zMin >> 4; cz <= zMax>>4; cz++ {
			x0, z0 := cx<<4, cz<<4
			t := r.terrainChunk(x0, z0)
			if t.maxOceanFloorY < y {
				continue
			}
			for x := max(xMin, x0); x <= min(xMax, x0+15); x++ {
				for z := max(zMin, z0); z <= min(zMax, z0+15); z++ {
					if r.wgHeightAt(t, hmOceanFloorWG, x, z) >= y {
						return true
					}
				}
			}
		}
	}
	return false
}

func (r *decorRegion) wgHeight(kind heightmapKind, x, z int32) int32 {
	return r.wgHeightAt(r.terrainChunk(x, z), kind, x, z)
}

func (r *decorRegion) wgHeightAt(t *shapedTerrain, kind heightmapKind, x, z int32) int32 {
	slot := &t.wg[kind][x&15|(z&15)<<4]
	if v := atomic.LoadInt32(slot); v != 0 {
		return v - 1 + r.minY
	}
	height := r.minY
	for y := r.minY + r.height - 1; y >= r.minY; {
		section := (y - worldMinY) / sectionSize
		s := t.fill[section]
		uniform := t.blocks[section] == nil
		if !uniform {
			s = t.blockAt(x&15, y, z&15)
		}
		if (kind == hmWorldSurfaceWG && !r.src.isAir(s)) || (kind == hmOceanFloorWG && oceanFloorByState[s]) {
			height = y + 1
			break
		}
		if uniform {
			y = worldMinY + section*sectionSize - 1
		} else {
			y--
		}
	}
	atomic.StoreInt32(slot, height-r.minY+1)
	return height
}

func (r *decorRegion) featuresSkyLight(x, y, z int32) int {
	st := &r.src.decor().protos
	for cx := (x >> 4) - 1; cx <= (x>>4)+1; cx++ {
		for cz := (z >> 4) - 1; cz <= (z>>4)+1; cz++ {
			pos := ChunkPos{X: cx, Z: cz}
			var p *decorProto
			if i := r.slot(cx*16, cz*16); i >= 0 {
				p = r.protos[i]
			}
			if p == nil {
				p = st.lookup(pos)
			}
			if p == nil || !p.decorated {
				continue
			}
			if replay := r.src.decor().lightReplay; replay != nil {
				state, initialized := replay[pos]
				if initialized && state.initialized && state.occupied && y>>4 <= state.top+1 {
					return 0
				}
				continue
			}
			var t *shapedTerrain
			if i := r.slot(cx*16, cz*16); i >= 0 {
				t = r.near[i]
			} else {
				t = r.chunks[pos]
			}
			if t == nil {
				t = r.src.cachedTerrain(cx, cz)
			}
			if t == nil {
				continue
			}
			top, occupied := decorTopSection(p, t, r.minY, r.height)
			if occupied && y>>4 <= top+1 {
				return 0
			}
		}
	}
	return 15
}

func decorTopSection(p *decorProto, t *shapedTerrain, minY, height int32) (int32, bool) {
	for sy := minY + height - 16; sy >= minY; sy -= 16 {
		si := (sy - minY) / 16
		ti := (sy - worldMinY) / 16
		occupied := false
		if p.blocks[si] == nil && t.blocks[ti] == nil {
			occupied = !IsKnownAirState(t.fill[ti])
		} else {
			for dy := int32(0); dy < 16 && !occupied; dy++ {
				for z := int32(0); z < 16 && !occupied; z++ {
					for x := range int32(16) {
						state, ok := p.get(x, sy+dy-minY, z)
						if !ok {
							state = t.blockAt(x, sy+dy, z)
						}
						if !IsKnownAirState(state) {
							occupied = true
							break
						}
					}
				}
			}
		}
		if occupied {
			return sy >> 4, true
		}
	}
	return 0, false
}

func (r *decorRegion) biomeOf(x, y, z int32) registry.Biome {
	switch g := r.src.(type) {
	case *OverworldGenerator:
		return registry.Biome(g.biomeIDs[g.biomeIndex(r, x, y, z)])
	case *NetherGenerator:
		return registry.Biome(g.biomes[r.biomeAt(x, y, z)])
	}
	if r.placementWorld != nil {
		return r.placementWorld.Biome(x, y, z)
	}
	return registry.NoBiome
}
