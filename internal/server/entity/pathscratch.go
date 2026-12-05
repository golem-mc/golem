package entity

import "sync"

type pathScratch struct {
	walked   map[Waypoint]float64
	cameFrom map[Waypoint]Waypoint
	maluses  map[Waypoint]float64
	nodeGrid[pathCell]
	open   frontier
	blocks blockCache
	tiny   bool
}

// Malus and node stamps are independent because either can be set first.
type pathCell struct {
	floor                   float64
	geometryEpoch           uint32
	geometryFlags           uint8
	walked, malus           float64
	parent                  Waypoint
	walkedEpoch, malusEpoch uint32
}

const (
	floorKnown uint8 = 1 << iota
	traversableKnown
	traversableValue
	columnOpenKnown
	columnOpenValue
)

func (s *pathScratch) geometry(c Waypoint) *pathCell {
	n := s.inside(c)
	if n == nil {
		return nil
	}
	n.prepareGeometry(s.epoch)
	return n
}

func (s *pathScratch) geometryInside(c Waypoint) *pathCell {
	n := s.cell(c)
	n.prepareGeometry(s.epoch)
	return n
}

func (n *pathCell) prepareGeometry(epoch uint32) {
	if n.geometryEpoch != epoch {
		n.geometryFlags, n.geometryEpoch = 0, epoch
	}
}

type nodeGrid[N any] struct {
	cells  []N
	origin Waypoint
	side   int32
	epoch  uint32
}

const nodeGridMaxRange = 16

func (g *nodeGrid[N]) prepare(from Waypoint, maxRange int32) {
	g.side = 0
	if maxRange < 0 || maxRange > nodeGridMaxRange {
		return
	}
	g.side = 2*maxRange + 1
	g.origin = Waypoint{from.X - maxRange, from.Y - maxRange, from.Z - maxRange}
	n := int(g.side * g.side * g.side)
	if len(g.cells) < n {
		g.cells = make([]N, n)
	}
	g.epoch++
	if g.epoch == 0 {
		clear(g.cells)
		g.epoch = 1
	}
}

func (g *nodeGrid[N]) inside(c Waypoint) *N {
	x, y, z := uint32(c.X-g.origin.X), uint32(c.Y-g.origin.Y), uint32(c.Z-g.origin.Z)
	side := uint32(g.side)
	if max(x, y, z) >= side {
		return nil
	}
	return &g.cells[(x*side+y)*side+z]
}

func (g *nodeGrid[N]) cell(c Waypoint) *N {
	return &g.cells[((c.X-g.origin.X)*g.side+c.Y-g.origin.Y)*g.side+c.Z-g.origin.Z]
}

func (s *pathScratch) cost(c Waypoint) (float64, bool) {
	if s.side == 0 {
		v, ok := s.walked[c]
		return v, ok
	}
	n := s.cell(c)
	return n.walked, n.walkedEpoch == s.epoch
}

func (s *pathScratch) visit(c, parent Waypoint, cost float64) bool {
	if s.side == 0 {
		if old, ok := s.walked[c]; ok && old <= cost {
			return false
		}
		s.walked[c], s.cameFrom[c] = cost, parent
		return true
	}
	n := s.cell(c)
	if n.walkedEpoch == s.epoch && n.walked <= cost {
		return false
	}
	n.walked, n.parent, n.walkedEpoch = cost, parent, s.epoch
	return true
}

func (s *pathScratch) malus(w World, f *footprint, c Waypoint) float64 {
	if s.side == 0 {
		if v, ok := s.maluses[c]; ok {
			return v
		}
		v := cellMalus(w, *f, c.X, c.Y, c.Z)
		s.maluses[c] = v
		return v
	}
	n := s.cell(c)
	if n.malusEpoch != s.epoch {
		n.malus = cellMalus(w, *f, c.X, c.Y, c.Z)
		n.malusEpoch = s.epoch
	}
	return n.malus
}

const (
	scratchHint = 1024
	tinyHint    = 64
	scratchKeep = 16 * scratchHint
	tinyReach   = 4
)

var (
	pathScratchPool = sync.Pool{New: func() any { return newPathScratch(false) }}
	tinyScratchPool = sync.Pool{New: func() any { return newPathScratch(true) }}
)

type MobPathScratch struct {
	normal, tiny *pathScratch
	swim         *swimScratch
	calls        int
}

// Unlike vanilla, the range is Chebyshev and an unstandable start cannot reach the target.
func (p *MobPathScratch) findPath(w World, f footprint, from, to Waypoint, maxRange, reachRange int32) ([]Waypoint, bool) {
	path, reached := p.findPathToAny(w, f, from, []Waypoint{to}, maxRange, reachRange)
	return path, reached >= 0
}

// It returns the index of the first target the search reached, or -1.
func (p *MobPathScratch) findPathToAny(w World, f footprint, from Waypoint, targets []Waypoint, maxRange, reachRange int32) ([]Waypoint, int) {
	var distance int32
	for _, to := range targets {
		distance = max(distance, manhattan(from, to))
	}
	if p == nil {
		s := getPathScratch(distance)
		defer s.release()
		return s.search(w, f, from, targets, maxRange, reachRange)
	}
	p.calls++
	slot := &p.normal
	tiny := distance <= tinyReach
	if tiny {
		slot = &p.tiny
	}
	if *slot == nil {
		*slot = newPathScratch(tiny)
	}
	s := *slot
	defer func() {
		if !s.fits() {
			fresh := newPathScratch(s.tiny)
			fresh.cells, fresh.epoch = s.cells, s.epoch
			*slot = fresh
			return
		}
		s.reset()
	}()
	return s.search(w, f, from, targets, maxRange, reachRange)
}

func newPathScratch(tiny bool) *pathScratch {
	hint := scratchHint
	if tiny {
		hint = tinyHint
	}
	return &pathScratch{
		walked:   make(map[Waypoint]float64, hint),
		cameFrom: make(map[Waypoint]Waypoint, hint),
		maluses:  make(map[Waypoint]float64, hint),
		blocks:   blockCache{sections: make(map[cacheKey]*cacheSection)},
		tiny:     tiny,
	}
}

func getPathScratch(distance int32) *pathScratch {
	if distance <= tinyReach {
		return tinyScratchPool.Get().(*pathScratch)
	}
	return pathScratchPool.Get().(*pathScratch)
}

func (s *pathScratch) reset() {
	clear(s.walked)
	clear(s.cameFrom)
	clear(s.maluses)
	s.open = s.open[:0]
	s.blocks.reset()
}

func (s *pathScratch) fits() bool {
	grown := max(len(s.walked), len(s.maluses))
	if s.tiny {
		return grown <= tinyHint
	}
	return grown <= scratchKeep
}

func (s *pathScratch) release() {
	keep := s.fits()
	s.reset()
	switch {
	case !keep:
	case s.tiny:
		tinyScratchPool.Put(s)
	default:
		pathScratchPool.Put(s)
	}
}

const (
	cacheShift = 3
	cacheSide  = 1 << cacheShift
	cacheMask  = cacheSide - 1
	cacheCells = cacheSide * cacheSide * cacheSide
)

type cacheKey uint64

func sectionKey(x, y, z int32) cacheKey {
	const m = 1<<21 - 1
	return cacheKey(uint64(x>>cacheShift)&m | uint64(y>>cacheShift)&m<<21 | uint64(z>>cacheShift)&m<<42)
}

func sectionWay(x, y, z int32) int32 {
	return ((x ^ y ^ z) >> cacheShift) & (cacheWays - 1)
}

type cacheSection [cacheCells]uint16

const cacheWays = 16

type cacheWay struct {
	key     cacheKey
	section *cacheSection
}

type blockCache struct {
	World
	sections map[cacheKey]*cacheSection
	ways     [cacheWays]cacheWay
	free     []*cacheSection
	buf      []uint16
}

func (c *blockCache) BlockAt(x, y, z int32) uint16 {
	key := sectionKey(x, y, z)
	way := &c.ways[sectionWay(x, y, z)]
	section := way.section
	if section == nil || way.key != key {
		section = c.section(key, x, y, z)
		way.key, way.section = key, section
	}
	return section[(x&cacheMask)<<(2*cacheShift)|(y&cacheMask)<<cacheShift|z&cacheMask]
}

func (c *blockCache) section(key cacheKey, x, y, z int32) *cacheSection {
	if s, ok := c.sections[key]; ok {
		return s
	}
	var s *cacheSection
	if n := len(c.free); n > 0 {
		s, c.free = c.free[n-1], c.free[:n-1]
	} else {
		s = new(cacheSection)
	}
	x0, y0, z0 := x&^cacheMask, y&^cacheMask, z&^cacheMask
	c.buf = c.BlocksIn(x0, y0, z0, x0+cacheMask, y0+cacheMask, z0+cacheMask, c.buf)
	copy(s[:], c.buf)
	c.sections[key] = s
	return s
}

func (c *blockCache) reset() {
	for _, s := range c.sections {
		c.free = append(c.free, s)
	}
	clear(c.sections)
	c.ways = [cacheWays]cacheWay{}
	c.World = nil
}

func (f *frontier) push(c openCell) {
	*f = append(*f, c)
	h := *f
	i := len(h) - 1
	for i > 0 {
		parent := (i - 1) / 2
		if !h.Less(i, parent) {
			break
		}
		h.Swap(i, parent)
		i = parent
	}
}

func (f *frontier) pop() openCell {
	h := *f
	top, n := h[0], len(h)-1
	h[0] = h[n]
	h = h[:n]
	for i := 0; ; {
		child := 2*i + 1
		if child >= n {
			break
		}
		if child+1 < n && h.Less(child+1, child) {
			child++
		}
		if !h.Less(child, i) {
			break
		}
		h.Swap(i, child)
		i = child
	}
	*f = h
	return top
}
