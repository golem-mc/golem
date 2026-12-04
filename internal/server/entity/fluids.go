package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	floatHeight = float64(float32(0.1))

	fluidDrag = float64(float32(0.99))
	lavaDrag  = float64(float32(0.95))

	fluidRise    = float64(float32(5e-4))
	fluidRiseCap = float64(float32(0.06))

	airDragFloat = float64(float32(0.98))

	restThreshold = float64(float32(1e-5))

	itemEyeHeight = float64(float32(0.2125))
	orbEyeHeight  = float64(float32(0.5) * float32(0.85))

	boxShave    = 0.001
	insideShave = float64(float32(1e-5))

	waterCurrent         = 0.014
	lavaCurrent          = 0.0023333333333333335
	fastLavaCurrent      = 0.007
	currentStartSpeed    = 0.003
	currentStartPush     = 0.0045000000000000005
	currentMinimumLength = float64(float32(1e-5))

	sourceHeight = float64(float32(8) / float32(9))

	fallFlow = 6.0

	fireTicksLava     = 300
	fireTicksFire     = 160
	fireTicksCampfire = 100

	lavaDamage      = float32(4.0)
	onFireDamage    = float32(1.0)
	fireBlockDamage = float32(1.0)
	soulFireDamage  = float32(2.0)
	cactusDamage    = float32(1.0)

	pickupDelayInfinite = 32767
)

type fluidKind = blocklogic.FluidKind

const (
	fluidNone  = blocklogic.FluidNone
	fluidWater = blocklogic.FluidWater
	fluidLava  = blocklogic.FluidLava
)

type fluidCell struct {
	kind  fluidKind
	level int
}

func fluidCellOf(state uint16) fluidCell {
	f := blocklogic.FluidOf(state)
	return fluidCell{kind: f.Kind, level: int(f.Level)}
}

func fluidOwnHeight(cell fluidCell) float64 {
	return float64(float32(blocklogic.FluidAmount(cell.level)) / 9)
}

func fluidHeightAt(w World, x, y, z int32, cell fluidCell) float64 {
	above := fluidCellOf(w.BlockAt(x, y+1, z))
	if above.kind == cell.kind {
		return 1
	}
	return fluidOwnHeight(cell)
}

func blocksMotion(state uint16) bool {
	return blockExtent(state) > 0
}

func isSolidFace(state uint16, kind fluidKind, dir int) bool {
	if neighbour := fluidCellOf(state); neighbour.kind == kind {
		return false
	}
	if b := registry.BlockOf(state); b == registry.BlockIce || b == registry.BlockFrostedIce {
		return false
	}
	return registry.FaceSturdy(state, dir, registry.SupportFull)
}

func fluidFlowAt(w World, x, y, z int32, cell fluidCell) (fx, fy, fz float64) {
	own := float32(fluidOwnHeight(cell))
	dirs := [4][3]int32{{1, 0, 5}, {-1, 0, 4}, {0, 1, 3}, {0, -1, 2}}
	var neighbourStates [4]uint16
	for i, d := range dirs {
		nx, nz := x+d[0], z+d[1]
		state := w.BlockAt(nx, y, nz)
		neighbourStates[i] = state
		neighbour := fluidCellOf(state)
		if neighbour.kind != fluidNone && neighbour.kind != cell.kind {
			continue
		}
		neighbourHeight := float32(0)
		if neighbour.kind != fluidNone {
			neighbourHeight = float32(fluidOwnHeight(neighbour))
		}
		distance := float32(0)
		if neighbourHeight == 0 {
			if !registry.BlockOf(state).InTag(registry.TagIDBlocksFluidFlow) {
				below := fluidCellOf(w.BlockAt(nx, y-1, nz))
				if below.kind == cell.kind {
					if belowHeight := float32(fluidOwnHeight(below)); belowHeight > 0 {
						distance = own - (belowHeight - float32(sourceHeight))
					}
				}
			}
		} else {
			distance = own - neighbourHeight
		}
		if distance == 0 {
			continue
		}
		fx += float64(float32(d[0]) * distance)
		fz += float64(float32(d[1]) * distance)
	}
	if cell.level >= 8 {
		for i, d := range dirs {
			if isSolidFace(neighbourStates[i], cell.kind, int(d[2])) ||
				isSolidFace(w.BlockAt(x+d[0], y+1, z+d[1]), cell.kind, int(d[2])) {
				length := math.Sqrt(fx*fx + fz*fz)
				if length > 0 {
					fx, fz = fx/length, fz/length
				}
				fy = -fallFlow
				break
			}
		}
	}
	length := math.Sqrt(fx*fx + fy*fy + fz*fz)
	if length > 0 {
		return fx / length, fy / length, fz / length
	}
	return 0, 0, 0
}

type fluidTracker struct {
	height                       float64
	eyesIn                       bool
	bubbleAtEyes                 bool
	currentX, currentY, currentZ float64
	currentCount                 int
}

func (t *fluidTracker) reset() {
	t.height = 0
	t.eyesIn = false
	t.bubbleAtEyes = false
	t.currentX, t.currentY, t.currentZ = 0, 0, 0
	t.currentCount = 0
}

func (t *fluidTracker) accumulateCurrent(x, y, z float64) {
	t.currentX += x
	t.currentY += y
	t.currentZ += z
	t.currentCount++
}

func (t *fluidTracker) currentImpulse(scale, velocityX, velocityZ float64) (dx, dy, dz float64, any bool) {
	if t.currentCount == 0 {
		return 0, 0, 0, false
	}
	lengthSq := t.currentX*t.currentX + t.currentY*t.currentY + t.currentZ*t.currentZ
	if lengthSq < currentMinimumLength {
		return 0, 0, 0, false
	}
	length := math.Sqrt(lengthSq)
	nx, ny, nz := t.currentX/length, t.currentY/length, t.currentZ/length
	dx, dy, dz = nx*scale, ny*scale, nz*scale
	if math.Abs(velocityX) < currentStartSpeed && math.Abs(velocityZ) < currentStartSpeed {
		if l := math.Sqrt(dx*dx + dy*dy + dz*dz); l < currentStartPush {
			dx, dy, dz = nx*currentStartPush, ny*currentStartPush, nz*currentStartPush
		}
	}
	return dx, dy, dz, true
}

func updateFluid(w World, box AABB, eyeX, eyeY, eyeZ float64, withCurrent bool, water, lava *fluidTracker) {
	water.reset()
	lava.reset()
	cellBox := box
	cellBox.deflate(boxShave)
	x0, x1 := int32(math.Floor(cellBox.minX)), int32(math.Ceil(cellBox.maxX))-1
	y0, y1 := int32(math.Floor(cellBox.minY)), int32(math.Ceil(cellBox.maxY))-1
	z0, z1 := int32(math.Floor(cellBox.minZ)), int32(math.Ceil(cellBox.maxZ))-1
	eyeColumnX, eyeColumnZ := int32(math.Floor(eyeX)), int32(math.Floor(eyeZ))
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for z := z0; z <= z1; z++ {
				state := w.BlockAt(x, y, z)
				cell := fluidCellOf(state)
				if cell.kind == fluidNone {
					continue
				}
				top := float64(y) + fluidHeightAt(w, x, y, z, cell)
				if top < box.minY {
					continue
				}
				var t *fluidTracker
				if cell.kind == fluidLava {
					t = lava
				} else {
					t = water
				}
				if x == eyeColumnX && z == eyeColumnZ && eyeY >= float64(y) && eyeY <= top {
					t.eyesIn = true
					if rules.IsBubbleColumn(state) {
						t.bubbleAtEyes = true
					}
				}
				if h := top - box.minY; h > t.height {
					t.height = h
				}
				if !withCurrent {
					continue
				}
				fx, fy, fz := fluidFlowAt(w, x, y, z, cell)
				if t.height < 0.4 {
					fx, fy, fz = fx*t.height, fy*t.height, fz*t.height
				}
				t.accumulateCurrent(fx, fy, fz)
			}
		}
	}
}

type AABB struct {
	minX, minY, minZ float64
	maxX, maxY, maxZ float64
}

func NewAABB(minX, minY, minZ, maxX, maxY, maxZ float64) AABB {
	return AABB{minX, minY, minZ, maxX, maxY, maxZ}
}

func (b AABB) Corners() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return b.minX, b.minY, b.minZ, b.maxX, b.maxY, b.maxZ
}

func (b AABB) Crosses(o AABB) bool {
	return b.CrossesBounds(o.minX, o.minY, o.minZ, o.maxX, o.maxY, o.maxZ)
}

func (b AABB) CrossesBounds(minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	return b.minX < maxX && b.maxX > minX &&
		b.minY < maxY && b.maxY > minY &&
		b.minZ < maxZ && b.maxZ > minZ
}

func (b AABB) Inflate(d float64) AABB {
	return AABB{b.minX - d, b.minY - d, b.minZ - d, b.maxX + d, b.maxY + d, b.maxZ + d}
}

func PlayerTouchBox(x, y, z, width, height float64, vehicle AABB) AABB {
	hw := width / 2
	if vehicle == (AABB{}) {
		return NewAABB(x-hw-1, y-0.5, z-hw-1, x+hw+1, y+height+0.5, z+hw+1)
	}
	return NewAABB(min(x-hw, vehicle.minX)-1, min(y, vehicle.minY), min(z-hw, vehicle.minZ)-1,
		max(x+hw, vehicle.maxX)+1, max(y+height, vehicle.maxY), max(z+hw, vehicle.maxZ)+1)
}

func (b AABB) centerXZ() (x, z float64) {
	return (b.minX + b.maxX) / 2, (b.minZ + b.maxZ) / 2
}

func (b AABB) moved(dx, dy, dz float64) AABB {
	return AABB{b.minX + dx, b.minY + dy, b.minZ + dz, b.maxX + dx, b.maxY + dy, b.maxZ + dz}
}

func (it *Item) itemBox() AABB {
	return AABB{
		minX: it.X - halfSize, minY: it.Y - halfSize, minZ: it.Z - halfSize,
		maxX: it.X + halfSize, maxY: it.Y + halfSize, maxZ: it.Z + halfSize,
	}
}

func (o *Orb) orbBox() AABB {
	return AABB{
		minX: o.X - orbHalfSize, minY: o.Y, minZ: o.Z - orbHalfSize,
		maxX: o.X + orbHalfSize, maxY: o.Y + orbHeight, maxZ: o.Z + orbHalfSize,
	}
}

func (it *Item) updateFluids(w World) (inWater, inLava bool, waterHeight, lavaHeight float64) {
	updateFluid(w, it.itemBox(), it.X, it.Y-halfSize+itemEyeHeight, it.Z, true, &it.water, &it.lava)
	inWater = it.water.height > 0
	inLava = it.lava.height > 0
	if inWater {
		if dx, dy, dz, any := it.water.currentImpulse(waterCurrent, it.VX, it.VZ); any {
			it.VX += dx
			it.VY += dy
			it.VZ += dz
		}
	}
	if inLava {
		scale := lavaCurrent
		if w.FastLava() {
			scale = fastLavaCurrent
		}
		if dx, dy, dz, any := it.lava.currentImpulse(scale, it.VX, it.VZ); any {
			it.VX += dx
			it.VY += dy
			it.VZ += dz
		}
	}
	return inWater, inLava, it.water.height, it.lava.height
}

func BoxInLava(w World, x, y, z, width, height float64) bool {
	_, inLava, _, _ := BoxFluidContact(w, x, y, z, width, height, y)
	return inLava
}

func BoxInWater(w World, x, y, z, width, height, eyeY float64) (inWater, eyesIn, bubbleAtEyes bool) {
	inWater, _, eyesIn, bubbleAtEyes = BoxFluidContact(w, x, y, z, width, height, eyeY)
	return
}

func BoxFluidContact(w World, x, y, z, width, height, eyeY float64) (inWater, inLava, eyesInWater, bubbleAtEyes bool) {
	hw := width / 2
	var water, lava fluidTracker
	updateFluid(w, AABB{x - hw, y, z - hw, x + hw, y + height, z + hw}, x, eyeY, z, false, &water, &lava)
	return water.height > 0, lava.height > 0, water.eyesIn, water.bubbleAtEyes
}

func (b *AABB) deflate(amount float64) {
	b.minX += amount
	b.minY += amount
	b.minZ += amount
	b.maxX -= amount
	b.maxY -= amount
	b.maxZ -= amount
}

func (b AABB) insideCells(yield func(x, y, z int32)) {
	x0, x1 := int32(math.Floor(b.minX+insideShave)), int32(math.Floor(b.maxX-insideShave))
	y0, y1 := int32(math.Floor(b.minY+insideShave)), int32(math.Floor(b.maxY-insideShave))
	z0, z1 := int32(math.Floor(b.minZ+insideShave)), int32(math.Floor(b.maxZ-insideShave))
	for x := x0; x <= x1; x++ {
		for y := y0; y <= y1; y++ {
			for z := z0; z <= z1; z++ {
				yield(x, y, z)
			}
		}
	}
}

func applyCurrents(w World, water, lava *fluidTracker, vx, vy, vz float64) (float64, float64, float64) {
	if water.height > 0 {
		if dx, dy, dz, any := water.currentImpulse(waterCurrent, vx, vz); any {
			vx, vy, vz = vx+dx, vy+dy, vz+dz
		}
	}
	if lava.height > 0 {
		scale := lavaCurrent
		if w.FastLava() {
			scale = fastLavaCurrent
		}
		if dx, dy, dz, any := lava.currentImpulse(scale, vx, vz); any {
			vx, vy, vz = vx+dx, vy+dy, vz+dz
		}
	}
	return vx, vy, vz
}

func fireBlockIgnite(ticks *int) {
	if *ticks < 0 {
		*ticks++
	}
	if *ticks >= 0 {
		*ticks = max(*ticks, fireTicksFire)
	}
}

type burnEffects struct {
	fire, lava, water bool
	step              int
	started           bool
}

func (e *burnEffects) note(step int, ticks *int, fire, lava, water bool) {
	if e.started && step != e.step {
		e.flush(ticks)
	}
	e.step, e.started = step, true
	e.fire = e.fire || fire
	e.lava = e.lava || lava
	e.water = e.water || water
}

func (e *burnEffects) flush(ticks *int) {
	if e.fire {
		fireBlockIgnite(ticks)
	}
	if e.lava {
		*ticks = max(*ticks, fireTicksLava)
	}
	if e.water {
		*ticks = 0
	}
	e.fire, e.lava, e.water = false, false, false
}
