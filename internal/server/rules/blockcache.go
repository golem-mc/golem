package rules

import (
	"math"
	"slices"
	"sync"

	"github.com/golem-mc/golem/registry"
)

type CachedBlocks struct {
	r          BlockReader
	ox, oy, oz int32
	side       int32

	states []uint32
}

var cachedBlocksPool = sync.Pool{New: func() any { return new(CachedBlocks) }}

func NewCachedBlocks(r BlockReader, cx, cy, cz, reach float64) *CachedBlocks {
	c := cachedBlocksPool.Get().(*CachedBlocks)
	half := int32(math.Ceil(reach)) + 2
	c.r, c.side = r, 2*half+1
	c.ox, c.oy, c.oz = int32(math.Floor(cx))-half, int32(math.Floor(cy))-half, int32(math.Floor(cz))-half
	n := int(c.side * c.side * c.side)
	if cap(c.states) < n {
		c.states = make([]uint32, n)
	} else {
		c.states = c.states[:n]
		clear(c.states)
	}
	return c
}

func (c *CachedBlocks) Release() {
	c.r = nil
	cachedBlocksPool.Put(c)
}

func (c *CachedBlocks) BlockAt(x, y, z int32) uint16 {
	dx, dy, dz := x-c.ox, y-c.oy, z-c.oz
	if uint32(dx) >= uint32(c.side) || uint32(dy) >= uint32(c.side) || uint32(dz) >= uint32(c.side) {
		return c.r.BlockAt(x, y, z)
	}
	i := (dy*c.side+dz)*c.side + dx
	if v := c.states[i]; v != 0 {
		return uint16(v - 1)
	}
	s := c.r.BlockAt(x, y, z)
	c.states[i] = uint32(s) + 1
	return s
}

type PrefilledBlocks struct {
	ox, oy, oz    int32
	sx, sy, sz    int32
	states        []uint16
	colliders     []sightCollider
	colliderY     []bool
	colliderCount int
}

var prefilledBlocksPool = sync.Pool{New: func() any { return new(PrefilledBlocks) }}

func NewPrefilledBlocks(r BlockReader, minX, minY, minZ, maxX, maxY, maxZ int32) *PrefilledBlocks {
	p := prefilledBlocksPool.Get().(*PrefilledBlocks)
	sx, sy, sz := maxX-minX+1, maxY-minY+1, maxZ-minZ+1
	p.ox, p.oy, p.oz = minX, minY, minZ
	p.sx, p.sy, p.sz = sx, sy, sz
	n := int(sx) * int(sy) * int(sz)
	if cap(p.states) < n {
		p.states = make([]uint16, n)
		p.colliders = make([]sightCollider, n)
	} else {
		p.states = p.states[:n]
		p.colliders = p.colliders[:n]
	}
	if cap(p.colliderY) < int(sy) {
		p.colliderY = make([]bool, sy)
	} else {
		p.colliderY = p.colliderY[:sy]
	}
	p.colliderCount = 0
	i := 0
	for dy := range sy {
		y := minY + dy
		layerColliders := 0
		for dz := range sz {
			z := minZ + dz
			for dx := range sx {
				state := r.BlockAt(minX+dx, y, z)
				p.states[i] = state
				collider := sightColliderOf(state)
				p.colliders[i] = collider
				if collider != sightEmpty {
					layerColliders++
				}
				i++
			}
		}
		p.colliderY[dy] = layerColliders != 0
		p.colliderCount += layerColliders
	}
	return p
}

func (p *PrefilledBlocks) Release() {
	if cap(p.states) <= 1<<18 {
		prefilledBlocksPool.Put(p)
	}
}

func (p *PrefilledBlocks) BlockAt(x, y, z int32) uint16 {
	if !p.containsCell(x, y, z) {
		return 0
	}
	return p.states[p.cellIndex(x, y, z)]
}

func (p *PrefilledBlocks) fullColliderAt(x, y, z int32) bool {
	return p.containsCell(x, y, z) && p.colliders[p.cellIndex(x, y, z)] == sightFull
}

func (p *PrefilledBlocks) containsCell(x, y, z int32) bool {
	dx, dy, dz := x-p.ox, y-p.oy, z-p.oz
	return uint32(dx) < uint32(p.sx) && uint32(dy) < uint32(p.sy) && uint32(dz) < uint32(p.sz)
}

func (p *PrefilledBlocks) cellIndex(x, y, z int32) int {
	return (int(y-p.oy)*int(p.sz)+int(z-p.oz))*int(p.sx) + int(x-p.ox)
}

func (p *PrefilledBlocks) hasColliderInY(loY, hiY int32) bool {
	lo := max(0, int64(loY)-int64(p.oy))
	hi := min(int64(p.sy)-1, int64(hiY)-int64(p.oy))
	return p.colliderCount != 0 && lo <= hi && slices.Contains(p.colliderY[lo:hi+1], true)
}

type sightCollider uint8

const (
	sightEmpty sightCollider = iota
	sightFull
	sightPartial
)

func sightColliderOf(state uint16) sightCollider {
	if registry.CollisionTop(state) == 0 {
		return sightEmpty
	}
	if registry.CollisionShapeFull(state) {
		return sightFull
	}
	return sightPartial
}
