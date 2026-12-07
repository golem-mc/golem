package world

import (
	"math"
	"strconv"
	"strings"
	"sync"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func SegmentAABB(x, y, z, dx, dy, dz, minX, minY, minZ, maxX, maxY, maxZ float64) (float64, int32, bool) {
	const epsilon = 1e-9
	tEnter := 0.0
	tLeave := 1.0
	crossed := -1
	axis := func(i int, p, d, lo, hi float64) bool {
		if p >= lo-epsilon && p <= hi+epsilon {
			if d > 0 {
				if exit := (hi - p) / d; exit < tLeave {
					tLeave = exit
				}
			} else if d < 0 {
				if exit := (lo - p) / d; exit < tLeave {
					tLeave = exit
				}
			}
			return tEnter <= tLeave
		}
		if (p < lo && d <= 0) || (p > hi && d >= 0) {
			return false
		}
		cross := lo
		if p > hi {
			cross = hi
		}
		if enter := (cross - p) / d; enter > tEnter {
			tEnter = enter
			crossed = i
		}
		if d > 0 {
			if exit := (hi - p) / d; exit < tLeave {
				tLeave = exit
			}
		} else {
			if exit := (lo - p) / d; exit < tLeave {
				tLeave = exit
			}
		}
		return tEnter <= tLeave
	}
	if !axis(0, x, dx, minX, maxX) || !axis(1, y, dy, minY, maxY) || !axis(2, z, dz, minZ, maxZ) {
		return 0, 0, false
	}
	switch crossed {
	case -1:
		return tEnter, backFace(dx, dy, dz), true
	case 0:
		return tEnter, entryFaceX(stepOf(dx)), true
	case 1:
		return tEnter, entryFaceY(stepOf(dy)), true
	default:
		return tEnter, entryFaceZ(stepOf(dz)), true
	}
}

func stepOf(d float64) int32 {
	switch {
	case d > 0:
		return 1
	case d < 0:
		return -1
	}
	return 0
}

func spanOf(from float64, d float64, cell int32) (tMax, tDelta float64) {
	if d == 0 {
		return math.Inf(1), math.Inf(1)
	}
	boundary := float64(cell)
	if d > 0 {
		boundary = float64(cell + 1)
	}
	return (boundary - from) / d, math.Abs(1 / d)
}

func entryFaceX(step int32) int32 {
	if step > 0 {
		return protocol.FaceWest
	}
	return protocol.FaceEast
}

func entryFaceY(step int32) int32 {
	if step > 0 {
		return protocol.FaceBottom
	}
	return protocol.FaceTop
}

func entryFaceZ(step int32) int32 {
	if step > 0 {
		return protocol.FaceNorth
	}
	return protocol.FaceSouth
}

func backFace(dx, dy, dz float64) int32 {
	ay, az, ax := math.Abs(dy), math.Abs(dz), math.Abs(dx)
	switch {
	case ay >= ax && ay >= az:
		return entryFaceY(stepOf(dy))
	case az >= ax:
		return entryFaceZ(stepOf(dz))
	default:
		return entryFaceX(stepOf(dx))
	}
}

func TraverseBlocks(fx, fy, fz, dx, dy, dz float64, visit func(x, y, z, face int32) bool) bool {
	cx, cy, cz := int32(math.Floor(fx)), int32(math.Floor(fy)), int32(math.Floor(fz))
	tx, ty, tz := int32(math.Floor(fx+dx)), int32(math.Floor(fy+dy)), int32(math.Floor(fz+dz))
	if visit(cx, cy, cz, backFace(dx, dy, dz)) {
		return true
	}
	if dx == 0 && dy == 0 && dz == 0 {
		return false
	}
	const epsilon = 1e-7
	stepX, stepY, stepZ := stepOf(dx), stepOf(dy), stepOf(dz)
	tMaxX, tDeltaX := spanOf(fx, dx, cx)
	tMaxY, tDeltaY := spanOf(fy, dy, cy)
	tMaxZ, tDeltaZ := spanOf(fz, dz, cz)
	for cx != tx || cy != ty || cz != tz {
		var face int32
		switch {
		case tMaxX < tMaxY && tMaxX < tMaxZ:
			if tMaxX > 1+epsilon {
				return false
			}
			cx += stepX
			tMaxX += tDeltaX
			face = entryFaceX(stepX)
		case tMaxY < tMaxZ:
			if tMaxY > 1+epsilon {
				return false
			}
			cy += stepY
			tMaxY += tDeltaY
			face = entryFaceY(stepY)
		default:
			if tMaxZ > 1+epsilon {
				return false
			}
			cz += stepZ
			tMaxZ += tDeltaZ
			face = entryFaceZ(stepZ)
		}
		if visit(cx, cy, cz, face) {
			return true
		}
	}
	return false
}

type RayHit struct {
	X, Y, Z int32
	Face    int32
	T       float64
	State   uint16
	Fluid   bool
}

func (w *World) ClipBlocks(fx, fy, fz, dx, dy, dz float64, fluid func(state uint16) bool) (RayHit, bool) {
	var hit RayHit
	found := false
	TraverseBlocks(fx, fy, fz, dx, dy, dz, func(x, y, z, _ int32) bool {
		state := w.BlockAt(x, y, z)
		for _, b := range outlineBoxes(state) {
			if t, face, ok := SegmentAABB(fx, fy, fz, dx, dy, dz,
				float64(x)+b.x0, float64(y)+b.y0, float64(z)+b.z0,
				float64(x)+b.x1, float64(y)+b.y1, float64(z)+b.z1); ok && (!found || t < hit.T) {
				hit, found = RayHit{X: x, Y: y, Z: z, Face: face, T: t, State: state}, true
			}
		}
		if fluid != nil && fluid(state) {
			if b, ok := fluidBoxOf(w, state, x, y, z); ok {
				if t, face, ok := SegmentAABB(fx, fy, fz, dx, dy, dz,
					float64(x)+b.x0, float64(y)+b.y0, float64(z)+b.z0,
					float64(x)+b.x1, float64(y)+b.y1, float64(z)+b.z1); ok && (!found || t < hit.T) {
					hit, found = RayHit{X: x, Y: y, Z: z, Face: face, T: t, State: state, Fluid: true}, true
				}
			}
		}
		return found
	})
	return hit, found
}

func fluidBoxOf(w *World, state uint16, x, y, z int32) (box, bool) {
	fs := fluidHolding(state)
	if fs.kind == fluidNone {
		return box{}, false
	}
	return box{0, 0, 0, 1, fs.fluidHeight(w, x, y, z), 1}, true
}

func OutlineBounds(state uint16) (minX, minY, minZ, maxX, maxY, maxZ float64, ok bool) {
	boxes := outlineBoxes(state)
	if len(boxes) == 0 {
		return 0, 0, 0, 0, 0, 0, false
	}
	b := boxes[0]
	minX, minY, minZ, maxX, maxY, maxZ = b.x0, b.y0, b.z0, b.x1, b.y1, b.z1
	for _, b := range boxes[1:] {
		minX, minY, minZ = min(minX, b.x0), min(minY, b.y0), min(minZ, b.z0)
		maxX, maxY, maxZ = max(maxX, b.x1), max(maxY, b.y1), max(maxZ, b.z1)
	}
	return minX, minY, minZ, maxX, maxY, maxZ, true
}

var outlines sync.Map

func outlineBoxes(state uint16) []box {
	if v, ok := outlines.Load(state); ok {
		return v.([]box)
	}
	var boxes []box
	if _, props, ok := registry.BlockStateName(state); ok {
		boxes = outlineOf(state, registry.BlockOf(state), props)
	}
	outlines.Store(state, boxes)
	return boxes
}

// Coarse outlines can accept extra ray hits where vanilla narrows a shape, as on pressed buttons.
func outlineOf(state uint16, block registry.Block, props string) []box {
	p := registry.ParseStateProps(props)
	switch {
	case block == registry.BlockWater || block == registry.BlockLava || block == registry.BlockBubbleColumn ||
		block == registry.BlockAir || block == registry.BlockCaveAir || block == registry.BlockVoidAir ||
		block == registry.BlockNetherPortal || block == registry.BlockEndPortal || block == registry.BlockEndGateway ||
		block == registry.BlockFire || block == registry.BlockSoulFire:
		return nil
	case block == registry.BlockCobweb:
		return []box{unitBox()}
	case block == registry.BlockSnow:
		n, _ := strconv.Atoi(p["layers"])
		if n < 1 || n > 8 {
			n = 1
		}
		return []box{slabBox(0, float64(n)*2)}
	case block == registry.BlockRedstoneWire || block == registry.BlockTripwire ||
		block.InGroup(registry.GroupPressurePlate):
		return []box{slabBox(0, 1)}
	case block.InTag(registry.TagIDRails):
		if strings.HasPrefix(registry.StateValue(state, registry.PropShape), "ascending_") {
			return []box{slabBox(0, 8)}
		}
		return []box{slabBox(0, 2)}
	case block.InGroup(registry.GroupCarpet) ||
		block == registry.BlockPinkPetals || block == registry.BlockLeafLitter:
		return []box{slabBox(0, 1)}
	case block == registry.BlockTorch || block == registry.BlockSoulTorch || block == registry.BlockRedstoneTorch ||
		block == registry.BlockCopperTorch:
		return []box{boxF(6, 0, 6, 10, 10, 10), boxF(7, 10, 7, 9, 16, 9)}
	case block.InGroup(registry.GroupWallTorch):
		return []box{rotateNorth(boxF(6, 3, 14, 10, 15, 16), dirIndex(p["facing"]))}
	case block.InGroup(registry.GroupButton) || block == registry.BlockLever || block == registry.BlockTripwireHook:
		return []box{hangPlate(p["face"], p["facing"])}
	case block == registry.BlockGlowLichen || block == registry.BlockSculkVein || block == registry.BlockResinClump:
		return lichenBoxes(faceMask(p))
	case block == registry.BlockSeaPickle:
		count, _ := registry.StateInt(state, registry.PropPickles)
		switch count {
		case 2:
			return []box{boxF(3, 0, 3, 13, 6, 13)}
		case 3:
			return []box{boxF(2, 0, 2, 14, 6, 14)}
		case 4:
			return []box{boxF(2, 0, 2, 14, 7, 14)}
		default:
			return []box{boxF(6, 0, 6, 10, 6, 10)}
		}
	case block.InGroup(registry.GroupCoralFan):
		return []box{slabBox(0, 1)}
	case block.InGroup(registry.GroupCoralWallFan):
		return []box{rotateNorth(boxF(0, 0, 15, 16, 16, 16), dirIndex(p["facing"]))}
	case block == registry.BlockFlowerPot || block.InGroup(registry.GroupFlowerPot):
		return []box{boxF(4, 0, 4, 12, 6, 12)}
	case block.InGroup(registry.GroupSign) && !block.InGroup(registry.GroupWallSign):
		return []box{boxF(4, 0, 4, 12, 12, 12)}
	case block.InGroup(registry.GroupWallSign):
		return []box{rotateNorth(boxF(0, 4, 14, 16, 12, 16), dirIndex(p["facing"]))}
	case block.InGroup(registry.GroupHangingSign):
		return []box{boxF(0, 14, 0, 16, 16, 16), boxF(7, 0, 7, 9, 14, 9)}
	case block.InGroup(registry.GroupBanner):
		return []box{boxF(7, 0, 7, 9, 16, 9), boxF(1, 4, 1, 15, 13, 15)}
	case block.InGroup(registry.GroupWallBanner):
		d := dirIndex(p["facing"])
		return []box{rotateNorth(boxF(7, 0, 14, 9, 16, 16), d),
			rotateNorth(boxF(0, 0, 12, 16, 13, 16), d)}
	case block.InGroup(registry.GroupFence):
		return crossCollisionBoxes(p, 6, 10, 16)
	case block.InGroup(registry.GroupWall):
		return wallOutlineBoxes(p)
	case block.InGroup(registry.GroupFenceGate):
		return gateOutlineBoxes(p)
	}
	if boxes := collisionGeometry(state, block, props); len(boxes) > 0 {
		return boxes
	}
	return []box{unitBox()}
}

func wallOutlineBoxes(p map[string]string) []box {
	var boxes []box
	if p["up"] == "true" {
		boxes = append(boxes, boxF(4, 0, 4, 12, 16, 12))
	}
	side := func(v string, x0, z0, x1, z1 float64) {
		if v == "none" {
			return
		}
		h := 16.0
		if v == "low" {
			h = 14
		}
		boxes = append(boxes, boxF(x0, 0, z0, x1, h, z1))
	}
	side(p["north"], 5, 0, 11, 11)
	side(p["south"], 5, 5, 11, 16)
	side(p["west"], 0, 5, 11, 11)
	side(p["east"], 5, 5, 16, 11)
	return boxes
}

func gateOutlineBoxes(p map[string]string) []box {
	h := 16.0
	if p["in_wall"] == "true" {
		h = 13
	}
	if p["facing"] == "east" || p["facing"] == "west" {
		return []box{boxF(6, 0, 0, 10, h, 16)}
	}
	return []box{boxF(0, 0, 6, 16, h, 10)}
}

func hangPlate(face, facing string) box {
	switch face {
	case "floor":
		return boxF(5, 0, 5, 11, 2, 11)
	case "ceiling":
		return boxF(5, 14, 5, 11, 16, 11)
	default:
		return rotateNorth(boxF(5, 5, 14, 11, 11, 16), dirIndex(facing))
	}
}

func lichenBoxes(mask uint8) []box {
	plates := [6]box{
		boxF(0, 0, 0, 16, 1, 16),
		boxF(0, 15, 0, 16, 16, 16),
		boxF(0, 0, 0, 16, 16, 1),
		boxF(0, 0, 15, 16, 16, 16),
		boxF(0, 0, 0, 1, 16, 16),
		boxF(15, 0, 0, 16, 16, 16),
	}
	var boxes []box
	for d := range 6 {
		if mask&(1<<d) != 0 {
			boxes = append(boxes, plates[d])
		}
	}
	return boxes
}

func (w *World) CollisionBlocked(fx, fy, fz, dx, dy, dz float64) bool {
	_, _, _, ok := ClipCollider(w, fx, fy, fz, dx, dy, dz)
	return ok
}

func ClipCollider(w BlockReader, fx, fy, fz, dx, dy, dz float64) (x, y, z int32, ok bool) {
	TraverseBlocks(fx, fy, fz, dx, dy, dz, func(cx, cy, cz, _ int32) bool {
		for _, b := range CollisionBoxes(w.BlockAt(cx, cy, cz)) {
			if _, _, hit := SegmentAABB(fx, fy, fz, dx, dy, dz,
				float64(cx)+b.MinX, float64(cy)+b.MinY, float64(cz)+b.MinZ,
				float64(cx)+b.MaxX, float64(cy)+b.MaxY, float64(cz)+b.MaxZ); hit {
				x, y, z, ok = cx, cy, cz, true
				return true
			}
		}
		return false
	})
	return
}
