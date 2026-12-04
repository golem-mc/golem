package world

import (
	"math/bits"
	"slices"

	"github.com/golem-mc/golem/registry"
)

// maxLightCells caps the cells a chunk remembers between relights; past it the
// chunk relights whole columns.
const maxLightCells = 512

// emitFlag marks a queue entry that lights its cell to the entry's value
// instead of spreading the cell's own.
const emitFlag uint8 = 0x80

// lightCell is a block whose write the light engine reads differently.
type lightCell struct{ x, y, z int32 }

// markLightCell records a write at section-local x, z and y counted from the
// world's bottom.
func (c *Chunk) markLightCell(x, y, z int32) {
	c.lightBands |= 1 << (y/sectionSize + 1)
	if c.lightOverflow {
		return
	}
	cell := uint32(x) | uint32(z)<<4 | uint32(y)<<8
	// vanilla: LightEngine.checkBlock queues each position once. Bound the
	// search so marking distinct cells stays cheap.
	if slices.Contains(c.lightCells[max(0, len(c.lightCells)-4):], cell) {
		return
	}
	if len(c.lightCells) >= maxLightCells {
		c.lightOverflow = true
		return
	}
	c.lightCells = append(c.lightCells, cell)
}

// dropLightCells forgets the cells in the local column box, whose marks were
// just cleared.
func (c *Chunk) dropLightCells(lx0, lx1, lz0, lz1 int32) {
	c.lightCells = slices.DeleteFunc(c.lightCells, func(p uint32) bool {
		lx, lz := int32(p&15), int32(p>>4&15)
		return lx >= lx0 && lx <= lx1 && lz >= lz0 && lz <= lz1
	})
	if c.lightDirty == ([sectionSize]uint16{}) {
		c.lightCells, c.lightOverflow = nil, false
		c.lightBands = 0
	}
}

// dirtyCells returns the cells written in the box since the last relight
// covering them, false when a mark has no cell behind it and the box must
// relight whole columns. The caller holds w.mu.
func (w *World) dirtyCells(minX, minZ, maxX, maxZ int32) ([]lightCell, bool) {
	var cells []lightCell
	for cx := floorDiv(minX, sectionSize); cx <= floorDiv(maxX, sectionSize); cx++ {
		for cz := floorDiv(minZ, sectionSize); cz <= floorDiv(maxZ, sectionSize); cz++ {
			loaded, ok := w.chunks[ChunkPos{cx, cz}]
			if !ok {
				continue
			}
			c := loaded.chunk
			lx0, lx1 := max(minX-cx*16, 0), min(maxX-cx*16, 15)
			lz0, lz1 := max(minZ-cz*16, 0), min(maxZ-cz*16, 15)
			mask := uint16(0xFFFF<<lz0) & uint16(0xFFFF>>(15-lz1))
			var covered [sectionSize]uint16
			for _, p := range c.lightCells {
				lx, lz := int32(p&15), int32(p>>4&15)
				if lx < lx0 || lx > lx1 || lz < lz0 || lz > lz1 {
					continue
				}
				covered[lx] |= 1 << lz
				cells = append(cells, lightCell{cx*16 + lx, int32(p>>8) + worldMinY, cz*16 + lz})
			}
			for lx := lx0; lx <= lx1; lx++ {
				marked := c.lightDirty[lx] & mask
				if marked&^covered[lx] != 0 || (marked != 0 && c.lightOverflow) {
					return nil, false
				}
			}
		}
	}
	return cells, true
}

// cellsBox is the smallest column box holding every cell.
func cellsBox(cells []lightCell) (minX, minZ, maxX, maxZ int32) {
	minX, minZ, maxX, maxZ = cells[0].x, cells[0].z, cells[0].x, cells[0].z
	for _, c := range cells[1:] {
		minX, maxX = min(minX, c.x), max(maxX, c.x)
		minZ, maxZ = min(minZ, c.z), max(maxZ, c.z)
	}
	return
}

// allDirs is every direction bit of a queue entry's layer byte: bit dir+1
// says the entry propagates along dir.
// vanilla: LightEngine.QueueEntry
const allDirs = 0x7E

func dirBit(dir int32) int { return 2 << dir }

type lightNeighbor struct{ dx, dy, dz, dir int32 }

var lightNeighbors = [dirCount]lightNeighbor{
	dirDown:  {0, -1, 0, dirDown},
	dirUp:    {0, 1, 0, dirUp},
	dirNorth: {0, 0, -1, dirNorth},
	dirSouth: {0, 0, 1, dirSouth},
	dirWest:  {-1, 0, 0, dirWest},
	dirEast:  {1, 0, 0, dirEast},
}

// relightCells restores the fixpoint after the cells changed, touching only
// light that depended on them: the old blocks' light is removed, then spread
// back from whatever still holds it. The caller has exclusive use of the world's light.
// vanilla: LightEngine.runLightUpdates, BlockLightEngine.checkNode, SkyLightEngine.checkNode
func (w *World) relightCells(cells []lightCell) {
	ctx := &lightCtx{w: w, trackTouched: true}
	dq := lightQueues.Get().(*lightQueue)
	defer dq.release()
	iq := lightQueues.Get().(*lightQueue)
	defer iq.release()

	if len(cells) == 1 {
		cl := cells[0]
		ctx.updateSkySources(cl.x, cl.y, cl.z, dq, iq)
	} else if len(cells) > 1 {
		ctx.updateSkyColumns(cells, dq, iq)
	}
	for _, cl := range cells {
		ctx.checkCell(cl, dq, iq)
	}
	ctx.runDecreases(dq, iq)
	ctx.runIncreases(iq)

	// touched holds the chunks a cell was written in; the cells' own chunks
	// follow, whose light the run may have left unchanged.
	written := len(ctx.touchedChunks())
	for _, cl := range cells {
		if c, ok := ctx.resolve(cl.x, cl.z); ok {
			ctx.touch(c)
		}
	}
	for i, c := range ctx.touchedChunks() {
		c.lightCorrect = true
		c.lightGen++
		if i >= written && c.hasLightForms() {
			continue
		}
		c.invalidateLightForms()
	}
}

func (ctx *lightCtx) updateSkyColumns(cells []lightCell, dq, iq *lightQueue) {
	w := ctx.w
	if w.lightColumnTops == nil {
		w.lightColumnTops = make(map[[2]int32]int32, len(cells))
	}
	tops := w.lightColumnTops
	columns := w.lightColumns[:0]
	for _, cl := range cells {
		col := [2]int32{cl.x, cl.z}
		y, seen := tops[col]
		if !seen {
			columns = append(columns, col)
		}
		if !seen || cl.y > y {
			tops[col] = cl.y
		}
	}
	// Keep the first-seen column order when populating the queues.
	for _, col := range columns {
		ctx.updateSkySources(col[0], tops[col], col[1], dq, iq)
	}
	clear(tops)
	w.lightColumns = columns[:0]
}

// putLight sets the cell to v, lower or higher than it held.
func (ctx *lightCtx) putLight(layer int, x, y, z int32, v uint8) {
	c, ok := ctx.resolve(x, z)
	if !ok {
		return
	}
	si := lightSectionOf(y)
	if si < 0 || si >= lightSections {
		return
	}
	i, high := lightNibbleIndex(x&15, lightLocalY(y), z&15)
	if lightNibbleAt(ctx.readLayer(c, layer)[si], i, high) == v {
		return
	}
	ctx.writeLightNibble(c, layer, si, i, high, v)
}

func (ctx *lightCtx) updateSkySources(x, top, z int32, dq, iq *lightQueue) {
	c, ok := ctx.resolve(x, z)
	if !ok || !contains(top) {
		return
	}
	lx, lz := x&15, z&15
	sky := ctx.layer(c, skyLayer)
	var topState uint16 = airState
	if contains(top + 1) {
		if c.lightGet(sky, lx, top+1, lz) != 15 {
			return
		}
		topState = c.sharedBlockAt(lx, top+1, lz)
	}
	newFloor := top + 1
	for newFloor > worldMinY {
		y := newFloor - 1
		local := y - worldMinY
		if topState == airState && c.sections[local/sectionSize].isUniform(airState) {
			newFloor = y - (local & (sectionSize - 1))
			continue
		}
		state := c.sharedBlockAt(lx, y, lz)
		if (state != airState || topState != airState) &&
			(registry.LightDampening(state) != 0 || registry.LightFacesSeal(topState, dirDown, state)) {
			break
		}
		newFloor = y
		topState = state
	}
	oldFloor := top + 1
	for oldFloor > worldMinY {
		y := oldFloor - 1
		section := sky[lightSectionOf(y)]
		localY := (y - worldMinY) & (sectionSize - 1)
		if section == &fullSection {
			oldFloor = y - localY
			continue
		}
		if lightNibble(section, lx, localY, lz) != 15 {
			break
		}
		oldFloor = y
	}
	for y := oldFloor; y < newFloor; y++ {
		ctx.putLight(skyLayer, x, y, z, 0)
		mask := allDirs &^ dirBit(dirUp)
		if y == newFloor-1 {
			mask = allDirs
		}
		dq.push(x, y, z, 15, skyLayer|mask)
	}
	for y := newFloor; y < oldFloor; y++ {
		ctx.putLight(skyLayer, x, y, z, 15)
		if y == newFloor || ctx.sideDimmer(x, y, z, 14) {
			iq.push(x, y, z, 15, skyLayer|allDirs&^dirBit(dirUp))
		}
	}
}

// sideDimmer reports a loaded side neighbour holding sky light below v.
func (ctx *lightCtx) sideDimmer(x, y, z int32, v uint8) bool {
	for _, n := range lightNeighbors[2:] {
		nx, nz := x+n.dx, z+n.dz
		if _, ok := ctx.resolve(nx, nz); ok && ctx.getLight(skyLayer, nx, y, nz) < v {
			return true
		}
	}
	return false
}

// checkCell queues the light work for a cell whose block changed.
func (ctx *lightCtx) checkCell(cl lightCell, dq, iq *lightQueue) {
	state, ok := ctx.blockAt(cl.x, cl.y, cl.z)
	if !ok || !contains(cl.y) {
		return
	}
	emission := uint8(registry.LightEmission(state))
	old := ctx.getLight(blockLayer, cl.x, cl.y, cl.z)
	if emission < old {
		ctx.putLight(blockLayer, cl.x, cl.y, cl.z, 0)
		dq.push(cl.x, cl.y, cl.z, old, blockLayer|allDirs)
	} else {
		ctx.pullIn(cl, blockLayer, iq)
	}
	if emission > 0 {
		iq.push(cl.x, cl.y, cl.z, emission, blockLayer|allDirs|int(emitFlag))
	}

	old = ctx.getLight(skyLayer, cl.x, cl.y, cl.z)
	switch {
	case old == 15: // a sky source, which the column pass settled
		dq.push(cl.x, cl.y, cl.z, 15, skyLayer|allDirs&^dirBit(dirUp))
		iq.push(cl.x, cl.y, cl.z, 15, skyLayer|allDirs&^dirBit(dirUp))
	case old > 0:
		ctx.putLight(skyLayer, cl.x, cl.y, cl.z, 0)
		dq.push(cl.x, cl.y, cl.z, old, skyLayer|allDirs)
	default:
		ctx.pullIn(cl, skyLayer, iq)
	}
}

// pullIn queues each lit neighbour of the cell to spread into it.
func (ctx *lightCtx) pullIn(cl lightCell, layer int, iq *lightQueue) {
	for _, n := range lightNeighbors {
		nx, ny, nz := cl.x+n.dx, cl.y+n.dy, cl.z+n.dz
		if !contains(ny) {
			continue
		}
		if v := ctx.getLight(layer, nx, ny, nz); v > 0 {
			iq.push(nx, ny, nz, v, layer|dirBit(n.dir^1))
		}
	}
}

// runDecreases clears the light from dq's cells (each entry holds the level
// cleared): a neighbour holding less is cleared in turn, one holding as much is
// queued in iq to spread back.
// vanilla: BlockLightEngine.propagateDecrease
func (ctx *lightCtx) runDecreases(dq, iq *lightQueue) {
	for {
		e, ok := dq.pop()
		if !ok {
			return
		}
		layer := int(e.layer & 1)
		source, _ := ctx.resolve(e.x, e.z)
		cx, cz := e.x>>4, e.z>>4
		for _, n := range lightNeighbors {
			nx, ny, nz := e.x+n.dx, e.y+n.dy, e.z+n.dz
			if !contains(ny) || int(e.layer)&dirBit(n.dir) == 0 {
				continue
			}
			c := source
			if nx>>4 != cx || nz>>4 != cz {
				c, _ = ctx.resolve(nx, nz)
			}
			if c == nil {
				continue
			}
			lx, ly, lz := nx&15, ny-worldMinY, nz&15
			si := int(ly/sectionSize) + 1 // light has one section below the world
			i, high := lightNibbleIndex(lx, ly%sectionSize, lz)
			to := lightNibbleAt(ctx.readLayer(c, layer)[si], i, high)
			if to == 0 {
				continue
			}
			if to >= e.v {
				iq.push(nx, ny, nz, to, layer|dirBit(n.dir^1))
				continue
			}
			ctx.writeLightNibble(c, layer, si, i, high, 0)
			if layer == skyLayer {
				dq.push(nx, ny, nz, to, layer|allDirs&^dirBit(n.dir^1))
				continue
			}
			emission := uint8(registry.LightEmission(c.sharedBlockAt(lx, ny, lz)))
			if emission < to {
				dq.push(nx, ny, nz, to, layer|allDirs&^dirBit(n.dir^1))
			}
			if emission > 0 {
				iq.push(nx, ny, nz, emission, layer|allDirs|int(emitFlag))
			}
		}
	}
}

// runIncreases spreads iq's light, skipping entries whose cell no longer holds
// the queued level.
// vanilla: LightEngine.propagateIncreases
func (ctx *lightCtx) runIncreases(iq *lightQueue) {
	for {
		e, ok := iq.pop()
		if !ok {
			return
		}
		layer := int(e.layer & 1)
		source, _ := ctx.resolve(e.x, e.z)
		var held uint8
		if source != nil {
			held = source.lightGet(ctx.readLayer(source, layer), e.x&15, e.y, e.z&15)
		}
		if e.layer&emitFlag != 0 && held < e.v {
			ctx.putLight(layer, e.x, e.y, e.z, e.v)
			held = e.v
		}
		if held != e.v {
			continue
		}
		if e.v <= 1 {
			continue
		}
		fromState := e.statePlusOne - 1
		cx, cz := e.x>>4, e.z>>4
		start := 0
		if e.statePlusOne == 0 {
			// Boundary and decrease seeds often enable just one direction.
			// Visit enabled bits in neighbour order until the source block is needed.
			for dirs := (e.layer & allDirs) >> 1; dirs != 0; dirs &= dirs - 1 {
				k := bits.TrailingZeros8(dirs)
				n := lightNeighbors[k]
				nx, ny, nz := e.x+n.dx, e.y+n.dy, e.z+n.dz
				if !contains(ny) {
					continue
				}
				c := source
				if nx>>4 != cx || nz>>4 != cz {
					c, _ = ctx.resolve(nx, nz)
				}
				if c == nil {
					continue
				}
				lx, ly, lz := nx&15, ny-worldMinY, nz&15
				si := int(ly/sectionSize) + 1
				i, high := lightNibbleIndex(lx, ly%sectionSize, lz)
				old := lightNibbleAt(ctx.readLayer(c, layer)[si], i, high)
				if old >= e.v-1 {
					continue
				}
				// An emission written into an unloaded cell leaves source nil.
				fromState = airState
				if source != nil {
					fromState = source.sharedBlockAt(e.x&15, e.y, e.z&15)
				}
				ctx.raise(iq, e, layer, n, c, fromState, si, i, high, old)
				start = k + 1
				break
			}
			if start == 0 {
				continue
			}
		}
		for _, n := range lightNeighbors[start:] {
			nx, ny, nz := e.x+n.dx, e.y+n.dy, e.z+n.dz
			if !contains(ny) || int(e.layer)&dirBit(n.dir) == 0 {
				continue
			}
			c := source
			if nx>>4 != cx || nz>>4 != cz {
				c, _ = ctx.resolve(nx, nz)
			}
			if c == nil {
				continue
			}
			lx, ly, lz := nx&15, ny-worldMinY, nz&15
			si := int(ly/sectionSize) + 1 // light has one section below the world
			i, high := lightNibbleIndex(lx, ly%sectionSize, lz)
			old := lightNibbleAt(ctx.readLayer(c, layer)[si], i, high)
			// A neighbour holding e.v-1 or more cannot be raised: spread gives at most e.v-1.
			if old >= e.v-1 {
				continue
			}
			nbState := c.sharedBlockAt(lx, ny, lz)
			cand := spread(e.v, int(n.dir), fromState, nbState)
			if cand <= old {
				continue
			}
			ctx.writeLightNibble(c, layer, si, i, high, cand)
			// A level-1 cell spreads nothing, so it is written but not queued.
			if cand > 1 {
				iq.pushWithState(nx, ny, nz, cand, layer|allDirs&^dirBit(n.dir^1), nbState+1)
			}
		}
	}
}

// raise lights the neighbour n of e (in chunk c, nibble si/i/high holding old)
// when e's light spreads into it, queueing it to spread on.
func (ctx *lightCtx) raise(iq *lightQueue, e lightEntry, layer int, n lightNeighbor, c *Chunk, fromState uint16, si, i int, high bool, old uint8) {
	nx, ny, nz := e.x+n.dx, e.y+n.dy, e.z+n.dz
	nbState := c.sharedBlockAt(nx&15, ny, nz&15)
	cand := spread(e.v, int(n.dir), fromState, nbState)
	if cand <= old {
		return
	}
	ctx.writeLightNibble(c, layer, si, i, high, cand)
	// A level-1 cell spreads nothing, so it is written but not queued.
	if cand > 1 {
		iq.pushWithState(nx, ny, nz, cand, layer|allDirs&^dirBit(n.dir^1), nbState+1)
	}
}
