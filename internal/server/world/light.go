package world

import (
	"math"
	"math/bits"
	"slices"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const lightRadius = 15

const (
	skyLayer   = 0
	blockLayer = 1
)

func lightSectionOf(y int32) int {
	return int(floorDiv(y-worldMinY, sectionSize)) + 1
}

func lightLocalY(y int32) int32 {
	return (y - worldMinY) - int32(lightSectionOf(y)-1)*sectionSize
}

func lightNibbleIndex(lx, ly, lz int32) (i int, high bool) {
	i = blockIndex(lx, ly, lz)
	return i / 2, i&1 != 0
}

func lightNibble(s *[lightArrayLen]byte, lx, ly, lz int32) uint8 {
	i, high := lightNibbleIndex(lx, ly, lz)
	return lightNibbleAt(s, i, high)
}

func lightNibbleAt(s *[lightArrayLen]byte, i int, high bool) uint8 {
	if s == nil {
		return 0
	}
	if high {
		return s[i] >> 4
	}
	return s[i] & 0x0F
}

func (c *Chunk) lightGet(layer *[lightSections]*[lightArrayLen]byte, lx, y, lz int32) uint8 {
	si := lightSectionOf(y)
	if si < 0 || si >= lightSections {
		return 0
	}
	s := layer[si]
	if s == nil {
		return 0
	}
	return lightNibble(s, lx, lightLocalY(y), lz)
}

func (c *Chunk) lightSet(layer int, lx, y, lz int32, v uint8) {
	si := lightSectionOf(y)
	if si < 0 || si >= lightSections {
		return
	}
	if v == 0 && c.lightLayer(layer)[si] == nil {
		return
	}
	s := c.writableLight(layer, si)
	i, high := lightNibbleIndex(lx, lightLocalY(y), lz)
	if high {
		s[i] = (s[i] & 0x0F) | ((v & 0x0F) << 4)
	} else {
		s[i] = (s[i] & 0xF0) | (v & 0x0F)
	}
}

func (c *Chunk) lightLayer(layer int) *[lightSections]*[lightArrayLen]byte {
	if layer == skyLayer {
		return &c.skyLight
	}
	return &c.blockLight
}

func (c *Chunk) writableLight(layer, si int) *[lightArrayLen]byte {
	return writableLight(c.lightLayer(layer), &c.lightBorrowed[layer], si)
}

const allLightSections uint32 = 1<<lightSections - 1

var lightArrays = sync.Pool{New: func() any { return new([lightArrayLen]byte) }}

func newLightArray(from *[lightArrayLen]byte) *[lightArrayLen]byte {
	a := lightArrays.Get().(*[lightArrayLen]byte)
	*a = *from
	return a
}

func writableLight(arrs *[lightSections]*[lightArrayLen]byte, borrowed *uint32, si int) *[lightArrayLen]byte {
	s, bit := arrs[si], uint32(1)<<si
	if s != nil && *borrowed&bit == 0 {
		return s
	}
	if s == nil {
		s = &darkSection
	}
	s = newLightArray(s)
	arrs[si] = s
	*borrowed &^= bit
	return s
}

func (c *Chunk) skyLightBelow(lx, y, lz int32, top int) uint8 {
	si, ly := lightSectionOf(y), lightLocalY(y)
	if si < 0 {
		si, ly = 0, 0
	}
	for ; si < top; si++ {
		if s := c.skyLight[si]; s != nil {
			return lightNibble(s, lx, ly, lz)
		}
		ly = 0
	}
	return 15
}

func (w *World) lightTopSection() int {
	return lightSectionOf(w.dim.minY + w.dim.height)
}

func (w *World) SkyLightAt(x, y, z int32) uint8 {
	if !w.dim.skyLight {
		return 0
	}
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return 0
	}
	return w.chunkSkyLightAt(loaded.chunk, x&15, y, z&15)
}

// chunkSkyLightAt reads a loaded chunk with World.mu held.
func (w *World) chunkSkyLightAt(c *Chunk, lx, y, lz int32) uint8 {
	if !w.dim.skyLight {
		return 0
	}
	if y >= w.dim.minY+w.dim.height {
		return 15
	}
	if y < w.dim.minY {
		return c.skyLightBelow(lx, y, lz, w.lightTopSection())
	}
	return c.lightGet(&c.skyLight, lx, y, lz)
}

func (w *World) BlockLightAt(x, y, z int32) uint8 {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return 0
	}
	return w.chunkBlockLightAt(loaded.chunk, x&15, y, z&15)
}

// chunkBlockLightAt reads a loaded chunk with World.mu held.
func (w *World) chunkBlockLightAt(c *Chunk, lx, y, lz int32) uint8 {
	if y < w.dim.minY || y >= w.dim.minY+w.dim.height {
		return 0
	}
	return c.lightGet(&c.blockLight, lx, y, lz)
}

func (w *World) rawBrightnessAt(x, y, z int32, skyDarken int) uint8 {
	pos := ChunkPos{X: x >> 4, Z: z >> 4}
	w.mu.RLock()
	loaded, ok := w.chunks[pos]
	if !ok {
		w.mu.RUnlock()
		return 0
	}
	c := loaded.chunk
	lx, lz := x&15, z&15
	block := w.chunkBlockLightAt(c, lx, y, lz)
	sky := w.chunkSkyLightAt(c, lx, y, lz)
	w.mu.RUnlock()
	return uint8(max(int(block), int(sky)-skyDarken))
}

func lightArrayEmpty(a *[lightArrayLen]byte) bool {
	return a == nil || *a == darkSection
}

func lightArrayFull(a *[lightArrayLen]byte) bool {
	return *a == fullSection
}

func (c *Chunk) encodeLightForm(omitFullFrom int, f lightFilter, pos *ChunkPos) []byte {
	var m lightMasks
	for i := range lightSections {
		sky := c.skyLight[i]
		switch {
		case lightArrayEmpty(sky):
			m.emptySky |= 1 << i
		case i >= omitFullFrom && lightArrayFull(sky):
		default:
			m.sky |= 1 << i
		}
		if lightArrayEmpty(c.blockLight[i]) {
			m.emptyBlock |= 1 << i
		} else {
			m.block |= 1 << i
		}
	}
	return m.filter(f).encode(c.skyLight[:], c.blockLight[:], pos)
}

type lightFilter struct{ sky, block uint64 }

var allLight = lightFilter{^uint64(0), ^uint64(0)}

func (m lightMasks) filter(f lightFilter) lightMasks {
	return lightMasks{m.sky & f.sky, m.block & f.block, m.emptySky & f.sky, m.emptyBlock & f.block}
}

type lightMasks struct{ sky, block, emptySky, emptyBlock uint64 }

func (m lightMasks) encode(sky, block []*[lightArrayLen]byte, pos *ChunkPos) []byte {
	if pos != nil && m.sky|m.block|m.emptySky|m.emptyBlock == 0 {
		return nil
	}
	var b protocol.Buffer
	b.Grow(64 + (bits.OnesCount64(m.sky)+bits.OnesCount64(m.block))*(2+lightArrayLen))
	if pos != nil {
		b.PutVarInt(pos.X)
		b.PutVarInt(pos.Z)
	}
	b.PutBitSet([]uint64{m.sky})
	b.PutBitSet([]uint64{m.block})
	b.PutBitSet([]uint64{m.emptySky})
	b.PutBitSet([]uint64{m.emptyBlock})
	putLightArrays(&b, m.sky, sky)
	putLightArrays(&b, m.block, block)
	return b.Bytes()
}

func putLightArrays(b *protocol.Buffer, mask uint64, arrays []*[lightArrayLen]byte) {
	b.PutVarInt(int32(bits.OnesCount64(mask)))
	for i, arr := range arrays {
		if mask&(1<<i) != 0 {
			b.PutBytes(arr[:])
		}
	}
}

func (c *Chunk) encodeLight() []byte { return c.encodeLightForm(lightSections, allLight, nil) }

func (c *Chunk) encodeChunkLight() []byte {
	top := len(c.sections) - 1
	for top >= 0 && c.sections[top].isUniform(airState) {
		top--
	}
	return c.encodeLightForm(top+3, allLight, nil)
}

func (c *Chunk) decodeLight(data []byte) bool {
	r := protocol.NewReader(data)
	skyMask := r.ReadBitSet()
	blockMask := r.ReadBitSet()
	r.ReadBitSet()
	r.ReadBitSet()
	if r.Err() != nil {
		return false
	}

	nSky := r.ReadVarInt()
	for i := range lightSections {
		if skyMask&(1<<i) == 0 {
			continue
		}
		if nSky <= 0 {
			return false
		}
		nSky--
		raw := r.ReadBytes(lightArrayLen)
		if len(raw) != lightArrayLen {
			return false
		}
		c.loadLightArray(skyLayer, i, (*[lightArrayLen]byte)(raw))
	}

	nBlock := r.ReadVarInt()
	for i := range lightSections {
		if blockMask&(1<<i) == 0 {
			continue
		}
		if nBlock <= 0 {
			return false
		}
		nBlock--
		raw := r.ReadBytes(lightArrayLen)
		if len(raw) != lightArrayLen {
			return false
		}
		c.loadLightArray(blockLayer, i, (*[lightArrayLen]byte)(raw))
	}

	return r.Err() == nil
}

func (c *Chunk) loadLightArray(layer, si int, a *[lightArrayLen]byte) {
	var shared *[lightArrayLen]byte
	switch *a {
	case darkSection:
		shared = &darkSection
	case fullSection:
		shared = &fullSection
	default:
		c.lightLayer(layer)[si] = newLightArray(a)
		c.lightBorrowed[layer] &^= 1 << si
		return
	}
	c.lightLayer(layer)[si] = shared
	c.lightBorrowed[layer] |= 1 << si
}

func (w *World) LightPacket(pos ChunkPos) []byte {
	w.mu.RLock()
	defer w.mu.RUnlock()
	loaded, ok := w.chunks[pos]
	if !ok {
		return nil
	}
	var b protocol.Buffer
	b.PutVarInt(pos.X)
	b.PutVarInt(pos.Z)
	b.PutRaw(loaded.chunk.lightForm())
	return b.Bytes()
}

func (c *Chunk) hasLightForms() bool {
	c.lightFormsMu.Lock()
	defer c.lightFormsMu.Unlock()
	return c.lightFormsInit || c.lightEncoded != nil
}

// w.mu for writing.
func (c *Chunk) invalidateLightForms() {
	c.lightFormsInit = true
	c.lightEncoded, c.chunkLightEncoded = nil, nil
}

// if out of date. The caller holds w.mu, read or write, so the arrays are not
func (c *Chunk) lightForm() []byte {
	return c.encodedLightForm(&c.lightEncoded, c.encodeLight)
}

func (c *Chunk) chunkLightForm() []byte {
	return c.encodedLightForm(&c.chunkLightEncoded, c.encodeChunkLight)
}

func (c *Chunk) encodedLightForm(slot *[]byte, encode func() []byte) []byte {
	c.lightFormsMu.Lock()
	defer c.lightFormsMu.Unlock()
	if *slot != nil || !c.lightFormsInit {
		return *slot
	}
	form := encode()
	if c.lightFormsRetained {
		*slot = form
	}
	return form
}

// --- Engine ---

func floorDiv(a, b int32) int32 {
	q := a / b
	if (a^b) < 0 && a%b != 0 {
		q--
	}
	return q
}

type lightCtx struct {
	w     *World
	cache [16]struct {
		c      *Chunk
		cx, cz int32
	}
	cacheValid uint16
	// world, lit without w.mu with everything around unloaded.
	alone        *Chunk
	trackTouched bool
	touchedBuf   [4]*Chunk
	touchedCount int
	touched      []*Chunk
	lastTouched  *Chunk
	extra        *Chunk
	// chunks' arrays, so a run under the read lock leaves the world untouched;
	cow   map[*Chunk]*lightOverlay
	lastC *Chunk
	lastO *lightOverlay
}

type lightOverlay struct {
	layers   [2][lightSections]*[lightArrayLen]byte
	borrowed [2]uint32
}

func (ctx *lightCtx) layer(c *Chunk, layer int) *[lightSections]*[lightArrayLen]byte {
	if ctx.cow == nil {
		return c.lightLayer(layer)
	}
	return &ctx.overlay(c).layers[layer]
}

func (ctx *lightCtx) writable(c *Chunk, layer, si int) *[lightArrayLen]byte {
	if ctx.cow == nil {
		return c.writableLight(layer, si)
	}
	o := ctx.overlay(c)
	return writableLight(&o.layers[layer], &o.borrowed[layer], si)
}

func (ctx *lightCtx) readLayer(c *Chunk, layer int) *[lightSections]*[lightArrayLen]byte {
	if ctx.cow != nil {
		if ctx.lastC == c {
			return &ctx.lastO.layers[layer]
		}
		if o := ctx.cow[c]; o != nil {
			ctx.lastC, ctx.lastO = c, o
			return &o.layers[layer]
		}
	}
	return c.lightLayer(layer)
}

func (ctx *lightCtx) overlay(c *Chunk) *lightOverlay {
	if ctx.lastC == c {
		return ctx.lastO
	}
	o := ctx.cow[c]
	if o == nil {
		o = &lightOverlay{
			layers:   [2][lightSections]*[lightArrayLen]byte{c.skyLight, c.blockLight},
			borrowed: [2]uint32{allLightSections, allLightSections},
		}
		ctx.cow[c] = o
	}
	ctx.lastC, ctx.lastO = c, o
	return o
}

func (ctx *lightCtx) chunkAt(cx, cz int32) *Chunk {
	if ctx.extra != nil && cx == ctx.extra.x && cz == ctx.extra.z {
		return ctx.extra
	}
	if ctx.alone != nil {
		if cx == ctx.alone.x && cz == ctx.alone.z {
			return ctx.alone
		}
		return nil
	}
	loaded, ok := ctx.w.chunks[ChunkPos{cx, cz}]
	if !ok {
		return nil
	}
	return loaded.chunk
}

func (ctx *lightCtx) resolve(x, z int32) (*Chunk, bool) {
	cx, cz := x>>4, z>>4
	slot := uint((cx&3)<<2 | (cz & 3))
	e := &ctx.cache[slot]
	if ctx.cacheValid&(1<<slot) != 0 && e.cx == cx && e.cz == cz {
		return e.c, e.c != nil
	}
	c := ctx.chunkAt(cx, cz)
	e.c, e.cx, e.cz = c, cx, cz
	ctx.cacheValid |= 1 << slot
	return c, c != nil
}

func (ctx *lightCtx) blockAt(x, y, z int32) (uint16, bool) {
	c, ok := ctx.resolve(x, z)
	if !ok {
		return airState, false
	}
	return c.sharedBlockAt(x&15, y, z&15), true
}

func (ctx *lightCtx) getLight(layer int, x, y, z int32) uint8 {
	c, ok := ctx.resolve(x, z)
	if !ok {
		return 0
	}
	return c.lightGet(ctx.readLayer(c, layer), x&15, y, z&15)
}

func (ctx *lightCtx) writeLightNibble(c *Chunk, layer, si, i int, high bool, v uint8) {
	s := ctx.writable(c, layer, si)
	if high {
		s[i] = s[i]&0x0F | v<<4
	} else {
		s[i] = s[i]&0xF0 | v&0x0F
	}
	ctx.touch(c)
}

func (ctx *lightCtx) touch(c *Chunk) {
	if !ctx.trackTouched || c == ctx.lastTouched {
		return
	}
	ctx.lastTouched = c
	if slices.Contains(ctx.touchedChunks(), c) {
		return
	}
	if ctx.touched == nil {
		if ctx.touchedCount < len(ctx.touchedBuf) {
			ctx.touchedBuf[ctx.touchedCount] = c
			ctx.touchedCount++
			return
		}
		ctx.touched = make([]*Chunk, len(ctx.touchedBuf), 2*len(ctx.touchedBuf))
		copy(ctx.touched, ctx.touchedBuf[:])
	}
	ctx.touched = append(ctx.touched, c)
}

func (ctx *lightCtx) touchedChunks() []*Chunk {
	if ctx.touched != nil {
		return ctx.touched
	}
	return ctx.touchedBuf[:ctx.touchedCount]
}

func spread(v uint8, dir int, fromState, nbState uint16) uint8 {
	if registry.LightFacesSeal(fromState, dir, nbState) {
		return 0
	}
	damp := max(registry.LightDampening(nbState), 1)
	if int(v) <= damp {
		return 0
	}
	return v - uint8(damp)
}

type lightEntry struct {
	x, y, z      int32
	v            uint8
	layer        uint8
	statePlusOne uint16
}

type lightQueue struct {
	entries []lightEntry
	head    int
}

var lightQueues = sync.Pool{New: func() any { return new(lightQueue) }}

func (q *lightQueue) release() {
	q.entries, q.head = q.entries[:0], 0
	lightQueues.Put(q)
}

func (q *lightQueue) push(x, y, z int32, v uint8, layer int) {
	q.pushWithState(x, y, z, v, layer, 0)
}

func (q *lightQueue) pushWithState(x, y, z int32, v uint8, layer int, statePlusOne uint16) {
	if len(q.entries) == cap(q.entries) && q.head > 0 && q.head >= len(q.entries)-q.head {
		n := copy(q.entries, q.entries[q.head:])
		q.entries, q.head = q.entries[:n], 0
	}
	q.entries = append(q.entries, lightEntry{x, y, z, v, uint8(layer), statePlusOne})
}

func (q *lightQueue) pop() (lightEntry, bool) {
	if q.head >= len(q.entries) {
		return lightEntry{}, false
	}
	e := q.entries[q.head]
	q.head++
	return e, true
}

func (w *World) wipeLightBox(minX, minZ, maxX, maxZ int32) {
	minCx, minCz := floorDiv(minX, sectionSize), floorDiv(minZ, sectionSize)
	maxCx, maxCz := floorDiv(maxX, sectionSize), floorDiv(maxZ, sectionSize)
	for cx := minCx; cx <= maxCx; cx++ {
		for cz := minCz; cz <= maxCz; cz++ {
			loaded, ok := w.chunks[ChunkPos{cx, cz}]
			if !ok {
				continue
			}
			c := loaded.chunk
			cminX, cmaxX := cx*16, cx*16+15
			cminZ, cmaxZ := cz*16, cz*16+15
			fullX := cminX >= minX && cmaxX <= maxX
			fullZ := cminZ >= minZ && cmaxZ <= maxZ
			lx0, lx1 := max(minX, cminX)-cminX, min(maxX, cmaxX)-cminX
			lz0, lz1 := max(minZ, cminZ)-cminZ, min(maxZ, cmaxZ)-cminZ
			for sy := range lightSections {
				if fullX && fullZ {
					c.skyLight[sy] = nil
					c.blockLight[sy] = nil
					continue
				}
				if sy == 0 || sy == lightSections-1 {
					continue
				}
				for layer := range 2 {
					if c.lightLayer(layer)[sy] != nil {
						clearNibbleBox(c.writableLight(layer, sy), lx0, lx1, lz0, lz1)
					}
				}
			}
		}
	}
}

func clearNibbleBox(s *[lightArrayLen]byte, lx0, lx1, lz0, lz1 int32) {
	setNibbleBox(s, lx0, lx1, lz0, lz1, 0)
}

func setNibbleBox(s *[lightArrayLen]byte, lx0, lx1, lz0, lz1 int32, v uint8) {
	both := v&0x0F | v<<4
	for ly := range int32(sectionSize) {
		for lz := lz0; lz <= lz1; lz++ {
			half := blockIndex(0, ly, lz) / 2
			x0, x1 := lx0, lx1
			if x0&1 == 1 {
				s[half+int(x0)/2] = s[half+int(x0)/2]&0x0F | v<<4
				x0++
			}
			if x1&1 == 0 && x1 >= x0 {
				s[half+int(x1)/2] = s[half+int(x1)/2]&0xF0 | v&0x0F
				x1--
			}
			for i := half + int(x0)/2; i <= half+int(x1)/2 && x1 > x0; i++ {
				s[i] = both
			}
		}
	}
}

func (ctx *lightCtx) fillSkyColumns(minX, minZ, maxX, maxZ int32, q *lightQueue) {
	const worldTop = worldMinY + worldHeight
	const noColumn = worldMinY - 1
	width, depth := maxX-minX+1, maxZ-minZ+1
	floorCount := int(width * depth)
	var floorBuf [sectionSize * sectionSize]int32
	var floors []int32
	if floorCount <= len(floorBuf) {
		floors = floorBuf[:floorCount]
	} else {
		floors = make([]int32, floorCount)
	}
	for i := range floors {
		floors[i] = noColumn
	}

	minCx, minCz := floorDiv(minX, sectionSize), floorDiv(minZ, sectionSize)
	maxCx, maxCz := floorDiv(maxX, sectionSize), floorDiv(maxZ, sectionSize)
	for cx := minCx; cx <= maxCx; cx++ {
		for cz := minCz; cz <= maxCz; cz++ {
			c := ctx.chunkAt(cx, cz)
			if c == nil {
				continue
			}
			lx0 := max(cx*16, minX) - cx*16
			lx1 := min(cx*16+15, maxX) - cx*16
			lz0 := max(cz*16, minZ) - cz*16
			lz1 := min(cz*16+15, maxZ) - cz*16
			startY := int32(worldTop)
			for startY > worldMinY && c.sections[(startY-worldMinY)/sectionSize-1].isUniform(airState) {
				startY -= sectionSize
			}
			whole := lx0 == 0 && lx1 == 15 && lz0 == 0 && lz1 == 15
			for y := startY; y < worldTop; y += sectionSize {
				si := lightSectionOf(y)
				if whole {
					c.skyLight[si] = &fullSection
					c.lightBorrowed[skyLayer] |= 1 << si
					continue
				}
				setNibbleBox(c.writableLight(skyLayer, si), lx0, lx1, lz0, lz1, 15)
			}
			for lx := lx0; lx <= lx1; lx++ {
				for lz := lz0; lz <= lz1; lz++ {
					wx, wz := cx*16+lx, cz*16+lz
					floor := startY
					var topState uint16 = airState
					for y := startY - 1; y >= worldMinY; y-- {
						state := c.sharedBlockAt(lx, y, lz)
						if (state != airState || topState != airState) &&
							(registry.LightDampening(state) != 0 || registry.LightFacesSeal(topState, dirDown, state)) {
							break
						}
						c.lightSet(skyLayer, lx, y, lz, 15)
						floor = y
						topState = state
					}
					floors[(wx-minX)*depth+(wz-minZ)] = floor
				}
			}
			si := lightSections - 1
			if c.skyLight[si] == nil {
				c.skyLight[si] = &fullSection
				c.lightBorrowed[skyLayer] |= 1 << si
			}
		}
	}

	sides := [4][2]int32{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for i := range width {
		x := minX + i
		for j := range depth {
			z := minZ + j
			floor := floors[i*depth+j]
			if floor == noColumn {
				continue
			}
			below := floor
			var outside [4]struct {
				c      *Chunk
				arr    *[lightSections]*[lightArrayLen]byte
				lx, lz int32
			}
			n := 0
			for _, d := range sides {
				ni, nj := i+d[0], j+d[1]
				if ni < 0 || ni >= width || nj < 0 || nj >= depth {
					nx, okx := stepped(x, d[0])
					nz, okz := stepped(z, d[1])
					if !okx || !okz {
						continue
					}
					if c, ok := ctx.resolve(nx, nz); ok {
						outside[n].c, outside[n].arr = c, ctx.layer(c, skyLayer)
						outside[n].lx, outside[n].lz = nx&15, nz&15
						n++
					}
					continue
				}
				if f := floors[ni*depth+nj]; f != noColumn {
					below = max(below, f)
				}
			}
			top := int32(worldTop)
			if n == 0 {
				top = min(top, max(floor+1, below))
			}
			for y := floor; y < top; y++ {
				seed := y == floor || y < below
				if !seed {
					for i := 0; !seed && i < n; i++ {
						o := &outside[i]
						seed = o.c.lightGet(o.arr, o.lx, y, o.lz) < 14
					}
				}
				if seed {
					q.push(x, y, z, 15, skyLayer|allDirs)
				}
			}
		}
	}
}

func (ctx *lightCtx) scanEmitters(minX, minZ, maxX, maxZ int32, q *lightQueue) {
	minCx, minCz := floorDiv(minX, sectionSize), floorDiv(minZ, sectionSize)
	maxCx, maxCz := floorDiv(maxX, sectionSize), floorDiv(maxZ, sectionSize)
	for cx := minCx; cx <= maxCx; cx++ {
		for cz := minCz; cz <= maxCz; cz++ {
			c := ctx.chunkAt(cx, cz)
			if c == nil {
				continue
			}
			var emitting [sectionCount]int
			n := 0
			for si := range c.sections {
				if c.sections[si].emitting > 0 {
					emitting[n] = si
					n++
				}
			}
			if n == 0 {
				continue
			}
			lx0 := max(cx*16, minX) - cx*16
			lx1 := min(cx*16+15, maxX) - cx*16
			lz0 := max(cz*16, minZ) - cz*16
			lz1 := min(cz*16+15, maxZ) - cz*16
			for lx := lx0; lx <= lx1; lx++ {
				for lz := lz0; lz <= lz1; lz++ {
					wx, wz := cx*16+lx, cz*16+lz
					for _, si := range emitting[:n] {
						y0 := worldMinY + int32(si)*sectionSize
						for y := y0; y < y0+sectionSize; y++ {
							state := c.sharedBlockAt(lx, y, lz)
							e := uint8(registry.LightEmission(state))
							if e == 0 {
								continue
							}
							if c.lightGet(&c.blockLight, lx, y, lz) < e {
								c.lightSet(blockLayer, lx, y, lz, e)
								q.pushWithState(wx, y, wz, e, blockLayer|allDirs, state+1)
							}
						}
					}
				}
			}
		}
	}
}

func (ctx *lightCtx) seedShell(minX, minZ, maxX, maxZ int32, q *lightQueue) {
	shades := lightShades{}
	west, east, north, south := boxSides(minX, minZ, maxX, maxZ)
	for i := range maxZ - minZ + 1 {
		z := minZ + i
		if west {
			ctx.seedAcross(minX-1, z, minX, z, dirEast, q, shades)
		}
		if east {
			ctx.seedAcross(maxX+1, z, maxX, z, dirWest, q, shades)
		}
	}
	for i := range maxX - minX + 1 {
		x := minX + i
		if north {
			ctx.seedAcross(x, minZ-1, x, minZ, dirSouth, q, shades)
		}
		if south {
			ctx.seedAcross(x, maxZ+1, x, maxZ, dirNorth, q, shades)
		}
	}
}

func boxSides(minX, minZ, maxX, maxZ int32) (west, east, north, south bool) {
	return minX > math.MinInt32, maxX < math.MaxInt32, minZ > math.MinInt32, maxZ < math.MaxInt32
}

func stepped(v, d int32) (int32, bool) {
	s := v + d
	return s, (s < v) == (d < 0)
}

func addClamped(v, d int32) int32 {
	return int32(min(max(int64(v)+int64(d), math.MinInt32), math.MaxInt32))
}

type lightShades map[*Chunk]*chunkShades

type chunkShades struct {
	sky, block [lightSections]uint8
}

const (
	shadeMixed = iota + 1
	shadeDark
	shadeFull
)

var (
	darkSection [lightArrayLen]byte
	fullSection = func() (a [lightArrayLen]byte) {
		for i := range a {
			a[i] = 0xFF
		}
		return a
	}()
)

func (s lightShades) of(c *Chunk) *chunkShades {
	if cs, ok := s[c]; ok {
		return cs
	}
	cs := &chunkShades{}
	for i := range lightSections {
		cs.sky[i] = shadeOf(c.skyLight[i])
		cs.block[i] = shadeOf(c.blockLight[i])
	}
	s[c] = cs
	return cs
}

func shadeOf(a *[lightArrayLen]byte) uint8 {
	switch {
	case lightArrayEmpty(a):
		return shadeDark
	case *a == fullSection:
		return shadeFull
	}
	return shadeMixed
}

func (ctx *lightCtx) seedAcross(ox, oz, ix, iz, dir int32, q *lightQueue, shades lightShades) {
	oc, ok := ctx.resolve(ox, oz)
	if !ok {
		return
	}
	ic, ok := ctx.resolve(ix, iz)
	if !ok {
		return
	}
	olx, olz, ilx, ilz := ox&15, oz&15, ix&15, iz&15
	outer, inner := shades.of(oc), shades.of(ic)
	for y := int32(worldMinY); y < worldMinY+worldHeight; y++ {
		if lightLocalY(y) == 0 {
			si := lightSectionOf(y)
			if outer.block[si] == shadeDark && (outer.sky[si] == shadeDark || inner.sky[si] == shadeFull) {
				y += sectionSize - 1
				continue
			}
		}
		sky := oc.lightGet(&oc.skyLight, olx, y, olz)
		block := oc.lightGet(&oc.blockLight, olx, y, olz)
		if sky <= 1 && block <= 1 {
			continue
		}
		outerState := oc.sharedBlockAt(olx, y, olz)
		state := ic.sharedBlockAt(ilx, y, ilz)
		if spread(sky, int(dir), outerState, state) > ic.lightGet(&ic.skyLight, ilx, y, ilz) {
			q.pushWithState(ox, y, oz, sky, skyLayer|allDirs, outerState+1)
		}
		if spread(block, int(dir), outerState, state) > ic.lightGet(&ic.blockLight, ilx, y, ilz) {
			q.pushWithState(ox, y, oz, block, blockLayer|allDirs, outerState+1)
		}
	}
}

// inflow. The caller holds the world write lock.
func (w *World) relightBox(minX, minZ, maxX, maxZ int32) {
	minCx, minCz := floorDiv(minX, sectionSize), floorDiv(minZ, sectionSize)
	maxCx, maxCz := floorDiv(maxX, sectionSize), floorDiv(maxZ, sectionSize)
	type chunkSnapshot struct {
		pos  ChunkPos
		had  bool
		ring bool
	}
	var snapshots []chunkSnapshot
	for cx := minCx; cx <= maxCx; cx++ {
		for cz := minCz; cz <= maxCz; cz++ {
			pos := ChunkPos{cx, cz}
			loaded, ok := w.chunks[pos]
			if !ok {
				continue
			}
			snapshots = append(snapshots, chunkSnapshot{pos, loaded.chunk.hasLightForms(), false})
		}
	}
	if len(snapshots) == 0 {
		return
	}
	snapset := make(map[ChunkPos]bool, len(snapshots))
	for _, s := range snapshots {
		snapset[s.pos] = true
	}
	expandMinCx := floorDiv(addClamped(minX, -lightRadius), sectionSize)
	expandMaxCx := floorDiv(addClamped(maxX, lightRadius), sectionSize)
	expandMinCz := floorDiv(addClamped(minZ, -lightRadius), sectionSize)
	expandMaxCz := floorDiv(addClamped(maxZ, lightRadius), sectionSize)
	for cx := expandMinCx; cx <= expandMaxCx; cx++ {
		for cz := expandMinCz; cz <= expandMaxCz; cz++ {
			pos := ChunkPos{cx, cz}
			if snapset[pos] {
				continue
			}
			loaded, ok := w.chunks[pos]
			if !ok {
				continue
			}
			snapshots = append(snapshots, chunkSnapshot{pos, loaded.chunk.hasLightForms(), true})
			snapset[pos] = true
		}
	}

	w.wipeLightBox(minX, minZ, maxX, maxZ)

	q := lightQueues.Get().(*lightQueue)
	defer q.release()
	ctx := &lightCtx{w: w, trackTouched: true}
	ctx.fillSkyColumns(minX, minZ, maxX, maxZ, q)
	ctx.scanEmitters(minX, minZ, maxX, maxZ, q)
	ctx.seedShell(minX, minZ, maxX, maxZ, q)

	ctx.runIncreases(q)

	for _, snap := range snapshots {
		loaded := w.chunks[snap.pos]
		if snap.ring && snap.had && !slices.Contains(ctx.touchedChunks(), loaded.chunk) {
			loaded.chunk.lightCorrect = true
			loaded.chunk.lightGen++
			continue
		}
		loaded.chunk.invalidateLightForms()
		loaded.chunk.lightCorrect = true
		loaded.chunk.lightGen++
	}
}

// neighbours unloaded: the bulk of the work, without w.mu, so prepared chunks
func (w *World) lightAlone(c *Chunk) {
	c.lightDirty = [sectionSize]uint16{}
	c.lightCells, c.lightOverflow = nil, false
	c.lightBands = 0
	c.skyLight = [lightSections]*[lightArrayLen]byte{}
	c.blockLight = [lightSections]*[lightArrayLen]byte{}
	minX, minZ := c.x*16, c.z*16
	q := lightQueues.Get().(*lightQueue)
	defer q.release()
	ctx := &lightCtx{w: w, alone: c}
	ctx.fillSkyColumns(minX, minZ, minX+15, minZ+15, q)
	ctx.scanEmitters(minX, minZ, minX+15, minZ+15, q)
	ctx.runIncreases(q)
}

func (ctx *lightCtx) joinBorders(pos ChunkPos) {
	minX, minZ := pos.X*16, pos.Z*16
	maxX, maxZ := minX+15, minZ+15
	q := lightQueues.Get().(*lightQueue)
	defer q.release()
	ctx.seedShell(minX, minZ, maxX, maxZ, q)
	shades := lightShades{}
	west, east, north, south := boxSides(minX, minZ, maxX, maxZ)
	for i := range int32(sectionSize) {
		z := minZ + i
		if west {
			ctx.seedAcross(minX, z, minX-1, z, dirWest, q, shades)
		}
		if east {
			ctx.seedAcross(maxX, z, maxX+1, z, dirEast, q, shades)
		}
	}
	for i := range int32(sectionSize) {
		x := minX + i
		if north {
			ctx.seedAcross(x, minZ, x, minZ-1, dirNorth, q, shades)
		}
		if south {
			ctx.seedAcross(x, maxZ, x, maxZ+1, dirSouth, q, shades)
		}
	}
	ctx.runIncreases(q)
}
