package world

import (
	"math"
	"sync"

	"github.com/golem-mc/golem/registry"
)

func CollisionFull(state uint16) bool {
	return registry.CollisionShapeFull(state)
}

type CollisionBox struct {
	MinX, MinY, MinZ float64
	MaxX, MaxY, MaxZ float64
}

var collisionBoxes [65536][]CollisionBox
var collisionTops [65536]float64
var collisionTablesOnce sync.Once

var collisionScaffolding [65536]bool

var collisionScaffoldingUnstable [65536]bool

var collisionApprox [65536]bool

var collisionMoving [65536]bool

var collisionShulker [65536]bool

var collisionPlain [65536]bool

var collisionPossible [65536]bool

func MayCollide(state uint16) bool {
	collisionTablesOnce.Do(initCollisionTables)
	return collisionPossible[state]
}

func PlainCollision(state uint16) (boxes []CollisionBox, ok bool) {
	collisionTablesOnce.Do(initCollisionTables)
	return collisionBoxes[state], collisionPlain[state]
}

func CollisionBoxes(state uint16) []CollisionBox {
	if state == airState {
		return nil
	}
	collisionTablesOnce.Do(initCollisionTables)
	return collisionBoxes[state]
}

var (
	scaffoldingStable = []CollisionBox{
		{MinY: 14.0 / 16, MaxX: 1, MaxY: 1, MaxZ: 1},
		{MaxX: 2.0 / 16, MaxY: 1, MaxZ: 2.0 / 16},
		{MinX: 14.0 / 16, MaxX: 1, MaxY: 1, MaxZ: 2.0 / 16},
		{MaxX: 2.0 / 16, MaxY: 1, MinZ: 14.0 / 16, MaxZ: 1},
		{MinX: 14.0 / 16, MaxX: 1, MaxY: 1, MinZ: 14.0 / 16, MaxZ: 1},
	}
	scaffoldingUnstableBottom = []CollisionBox{{MaxX: 1, MaxY: 2.0 / 16, MaxZ: 1}}
)

func BodyAbove(bodyBottom, top float64) bool {
	const above = float64(float32(1e-5))
	return bodyBottom > top-above
}

func ScaffoldingBoxes(state uint16, cellY int32, bodyBottom float64) (boxes []CollisionBox, ok bool) {
	collisionTablesOnce.Do(initCollisionTables)
	if !collisionScaffolding[state] {
		return nil, false
	}
	if BodyAbove(bodyBottom, float64(cellY)+1) {
		return scaffoldingStable, true
	}
	if collisionScaffoldingUnstable[state] && BodyAbove(bodyBottom, float64(cellY)) {
		return scaffoldingUnstableBottom, true
	}
	return nil, true
}

func CollisionTop(state uint16) float64 {
	if state == airState {
		return 0
	}
	collisionTablesOnce.Do(initCollisionTables)
	return collisionTops[state]
}

func initCollisionTables() {
	for id := range collisionBoxes {
		boxes, approx := resolveCollisionBoxes(uint16(id))
		collisionApprox[id] = approx
		collisionBoxes[id] = boxes
		collisionPlain[id] = offsetKind[id] == 0 && inUnitCell(boxes)
		var top float64
		for _, b := range boxes {
			top = max(top, b.MaxY)
		}
		collisionTops[id] = top
		if id >= registry.StateCount {
			continue
		}
		b := registry.BlockOf(uint16(id))
		collisionScaffolding[id] = b == registry.BlockScaffolding
		if collisionScaffolding[id] {
			p := registry.StateProps(uint16(id))
			collisionScaffoldingUnstable[id] = p["distance"] != "0" && p["bottom"] == "true"
		}
		collisionMoving[id] = b == registry.BlockMovingPiston
		collisionShulker[id] = b.IsShulkerBox()
		collisionPossible[id] = len(boxes) != 0 || collisionScaffolding[id] || collisionMoving[id] || collisionShulker[id] || b == registry.BlockPowderSnow || b == registry.BlockLava
		collisionPlain[id] = collisionPlain[id] && !collisionScaffolding[id] && !collisionMoving[id] && !collisionShulker[id] && b != registry.BlockPowderSnow && b != registry.BlockLava
	}
}

func inUnitCell(boxes []CollisionBox) bool {
	for _, b := range boxes {
		if b.MinX < 0 || b.MinY < 0 || b.MinZ < 0 || b.MaxX > 1 || b.MaxY > 1 || b.MaxZ > 1 {
			return false
		}
	}
	return true
}

func resolveCollisionBoxes(state uint16) ([]CollisionBox, bool) {
	_, props, ok := registry.BlockStateName(state)
	if !ok {
		return nil, false
	}
	// Table decides whether a state collides; some families model fluid-only shapes.
	h := registry.CollisionHeight(state)
	if h == 0 {
		return nil, false
	}
	if geo, modelled := modelledGeometry(state, registry.BlockOf(state), registry.ParseStateProps(props)); modelled && len(geo) > 0 {
		out := make([]CollisionBox, len(geo))
		for i, b := range geo {
			out[i] = CollisionBox{MinX: b.x0, MinY: b.y0, MinZ: b.z0, MaxX: b.x1, MaxY: b.y1, MaxZ: b.z1}
		}
		return out, false
	}
	if boxes, ok := registry.BlockShapeBoxes(state); ok {
		out := make([]CollisionBox, len(boxes))
		for i, b := range boxes {
			out[i] = CollisionBox{
				MinX: float64(b[0]) / 32, MinY: float64(b[1]) / 32, MinZ: float64(b[2]) / 32,
				MaxX: float64(b[3]) / 32, MaxY: float64(b[4]) / 32, MaxZ: float64(b[5]) / 32,
			}
		}
		return out, false
	}
	return []CollisionBox{{MaxX: 1, MaxY: h, MaxZ: 1}}, !registry.CollisionFlat(state)
}

func CollisionOffset(state uint16, x, z int32) (dx, dz float64) {
	return collisionOffset(state, x, z)
}

func (w *World) BoxCollides(minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	const eps = 1e-7
	minCX := int32(math.Floor(minX-eps)) - 1
	maxCX := int32(math.Floor(maxX+eps)) + 1
	minCY := int32(math.Floor(minY-eps)) - 1
	maxCY := int32(math.Floor(maxY+eps)) + 1
	minCZ := int32(math.Floor(minZ-eps)) - 1
	maxCZ := int32(math.Floor(maxZ+eps)) + 1
	var scratch [walkCells]uint16
	cells := w.BlocksIn(minCX, minCY, minCZ, maxCX, maxCY, maxCZ, scratch[:0])
	ny, nz := int(maxCY-minCY+1), int(maxCZ-minCZ+1)
	for y := minCY; y <= maxCY; y++ {
		for z := minCZ; z <= maxCZ; z++ {
			for x := minCX; x <= maxCX; x++ {
				state := cells[int(x-minCX)*ny*nz+int(y-minCY)*nz+int(z-minCZ)]
				if IsMovingPiston(state) {
					for _, b := range w.MovingPistonBoxes(x, y, z) {
						if b.MinX+float64(x) < maxX && b.MaxX+float64(x) > minX &&
							b.MinY+float64(y) < maxY && b.MaxY+float64(y) > minY &&
							b.MinZ+float64(z) < maxZ && b.MaxZ+float64(z) > minZ {
							return true
						}
					}
					continue
				}
				if IsShulkerBoxShape(state) {
					for _, b := range w.ShulkerBoxBoxes(state, x, y, z) {
						if b.MinX+float64(x) < maxX && b.MaxX+float64(x) > minX &&
							b.MinY+float64(y) < maxY && b.MaxY+float64(y) > minY &&
							b.MinZ+float64(z) < maxZ && b.MaxZ+float64(z) > minZ {
							return true
						}
					}
					continue
				}
				if StateCollides(state, x, y, z, minX, minY, minZ, maxX, maxY, maxZ) {
					return true
				}
			}
		}
	}
	return false
}

func StateCollides(state uint16, x, y, z int32, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	collisionTablesOnce.Do(initCollisionTables)
	if collisionScaffolding[state] && minY <= float64(y)+1-1e-5 {
		return false
	}
	ox, oz := collisionOffset(state, x, z)
	return BoxesCross(CollisionBoxes(state), float64(x)+ox, float64(y), float64(z)+oz, minX, minY, minZ, maxX, maxY, maxZ)
}

func BoxesCross(boxes []CollisionBox, fx, fy, fz, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	for _, b := range boxes {
		if b.MinX+fx < maxX && b.MaxX+fx > minX &&
			b.MinY+fy < maxY && b.MaxY+fy > minY &&
			b.MinZ+fz < maxZ && b.MaxZ+fz > minZ {
			return true
		}
	}
	return false
}

var powderSnowFalling = []CollisionBox{{MaxX: 1, MaxY: float64(float32(0.9)), MaxZ: 1}}

func PowderSnowFalling(fall float64) []CollisionBox {
	if fall > 2.5 {
		return powderSnowFalling
	}
	return nil
}

func (w *World) CollidesAnew(from, to [6]float64) bool {
	collisionTablesOnce.Do(initCollisionTables)
	const shrink = float64(float32(1e-5))
	f, n := from, to
	for i := range 3 {
		f[i] += shrink
		f[i+3] -= shrink
		n[i] += shrink
		n[i+3] -= shrink
	}
	const eps = 1e-7
	minCX := int32(math.Floor(n[0]-eps)) - 1
	maxCX := int32(math.Floor(n[3]+eps)) + 1
	minCY := int32(math.Floor(n[1]-eps)) - 1
	maxCY := int32(math.Floor(n[4]+eps)) + 1
	minCZ := int32(math.Floor(n[2]-eps)) - 1
	maxCZ := int32(math.Floor(n[5]+eps)) + 1
	var scratch [walkCells]uint16
	cells := w.BlocksIn(minCX, minCY, minCZ, maxCX, maxCY, maxCZ, scratch[:0])
	ny, nz := int(maxCY-minCY+1), int(maxCZ-minCZ+1)
	for y := minCY; y <= maxCY; y++ {
		for z := minCZ; z <= maxCZ; z++ {
			for x := minCX; x <= maxCX; x++ {
				state := cells[int(x-minCX)*ny*nz+int(y-minCY)*nz+int(z-minCZ)]
				// Allow sneaking down through scaffolding and moves that rounded-up shapes would block.
				if state == airState || collisionScaffolding[state] || collisionApprox[state] {
					continue
				}
				if StateCollides(state, x, y, z, n[0], n[1], n[2], n[3], n[4], n[5]) &&
					!StateCollides(state, x, y, z, f[0], f[1], f[2], f[3], f[4], f[5]) {
					return true
				}
			}
		}
	}
	return false
}

const walkCells = 192

func (w *World) CollisionEmpty(x, y, z int32) bool {
	return len(CollisionBoxes(w.BlockAt(x, y, z))) == 0
}

func (w *World) SpawnYOffset(x, y, z int32, movedUp bool, halfWidth float64) float64 {
	const eps = 1e-7
	floor, dist := float64(y), -1.0
	if movedUp {
		floor, dist = floor-1, -2
	}
	feet := float64(y) + 1
	cx, cz := float64(x)+0.5, float64(z)+0.5
	minX, maxX := cx-halfWidth+eps, cx+halfWidth-eps
	minZ, maxZ := cz-halfWidth+eps, cz+halfWidth-eps
	for cy := int32(math.Floor(floor)) - 1; cy <= y; cy++ {
		fy := float64(cy)
		state := w.BlockAt(x, cy, z)
		ox, oz := collisionOffset(state, x, z)
		for _, b := range CollisionBoxes(state) {
			bottom, top := b.MinY+fy, b.MaxY+fy
			if top <= floor || bottom >= feet {
				continue
			}
			if b.MinX+float64(x)+ox >= maxX || b.MaxX+float64(x)+ox <= minX ||
				b.MinZ+float64(z)+oz >= maxZ || b.MaxZ+float64(z)+oz <= minZ {
				continue
			}
			if top <= feet+eps {
				dist = max(dist, top-feet)
			}
		}
	}
	return 1 + dist
}
