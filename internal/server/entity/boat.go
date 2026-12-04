package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	BoatHalfWidth = rules.BoatHalfWidth
	BoatHeight    = rules.BoatHeight
	BoatSeatY     = rules.BoatSeatY

	boatGravity     = 0.04
	boatAirFriction = 0.9

	boatWaterDamp          = 0.75
	boatWaterFriction      = 0.9
	boatUnderWaterLift     = 0.01
	boatUnderWaterFriction = 0.45

	boatBuoyancyDiv = 0.65

	boatUnderFlowingSink = 7e-4

	boatEntryDepth = BoatHeight - 0.101

	boatOutOfControlTicks = 60

	BoatHurtTicks = 10

	BoatHurtBreakTotal = 40.0
)

const (
	BoatTrackingRange  = 10
	BoatUpdateInterval = 3
)

type boatStatus uint8

const (
	boatStatusNone boatStatus = iota
	boatInWater
	boatUnderWater
	boatUnderFlowingWater
	boatOnLand
	boatInAir
)

type Boat struct {
	stride   stepState
	Movement MovementEvent
	waterEntry

	Splash  *WaterSplash
	bounced bool

	ID int32
	Place
	VX, VY, VZ    float64
	Yaw           float32
	OnGround      bool
	LeashMomentum float64
	fallDistance  float64
	NoGravity     bool
	Invulnerable  bool

	HurtTime   int32
	HurtDir    int32
	HurtDamage float64

	LeftPaddle  bool
	RightPaddle bool
	paddlePos   [2]float32
	Paddles     []PaddleSound

	water, lava fluidTracker

	lastStatus boatStatus
	lastYd     float64

	stuck     stuckFactor
	stepMove  bodyMove
	stepMoved bool

	BubbleTime      int
	aboveBubble     bool
	bubbleDrag      bool
	EjectPassengers bool
	Thrown          BoatThrow

	outOfControl int

	NoLoot                  bool
	Dead                    bool
	LavaHurts, Extinguishes int
	DousedCauldrons         [][3]int32
	MeltedSnow              [][3]int32
	Slides                  int
	FireTicks               int
	Burning                 bool
	TicksFrozen             int
}

func NewBoat(id int32, x, y, z float64, yaw float32) *Boat {
	return &Boat{
		ID: id,
		X:  x, Y: y, Z: z,
		Yaw:     yaw,
		HurtDir: 1,
	}
}

func BoatKind(name string) string {
	if _, ok := registry.EntityTypeID(name); !ok {
		return ""
	}
	item, ok := registry.ItemID(name)
	if !ok || !registry.Item(item).InTag(registry.ItemTagIDBoats) {
		return ""
	}
	return name
}

func (b *Boat) gravity() float64 {
	if b.NoGravity {
		return 0
	}
	return boatGravity
}

func (b *Boat) Step(w World, ridden bool) {
	b.StepLeashed(w, ridden, nil, player.Velocity{})
}

func (b *Boat) StepLeashed(w World, ridden bool, holder *LeashHolder, riderMovement player.Velocity) (drop, broke bool) {
	b.stepMoved = false
	b.Movement = MovementEvent{}
	b.Splash = nil
	b.Paddles = b.Paddles[:0]
	if b.Dead {
		return
	}
	if b.Y < float64(w.MinY())-64 {
		b.Dead = true
		b.NoLoot = true
		return
	}
	b.Splash = b.step(w, b.boatBox(), b.VX, b.VY, b.VZ)
	if b.HurtTime > 0 {
		b.HurtTime--
	}
	if b.HurtDamage > 0 {
		b.HurtDamage--
	}
	b.updateFluids(w, !ridden)
	b.burnTick()
	if holder != nil {
		movement := player.Velocity{X: b.VX, Y: b.VY, Z: b.VZ}
		if ridden {
			movement = riderMovement
		}
		body := leashBody{x: b.X, y: b.Y, z: b.Z, width: 2 * BoatHalfWidth, height: BoatHeight,
			yaw: &b.Yaw, vx: &b.VX, vy: &b.VY, vz: &b.VZ, momentum: &b.LeashMomentum,
			movement: movement, quad: true, onGround: b.OnGround, inLiquid: b.water.height > 0 || b.lava.height > 0}
		var pulled bool
		drop, broke, pulled = body.step(w, LeashElasticDistance, LeashSnapDistance, *holder)
		if pulled {
			b.CapFall()
		}
	}
	previous := b.lastStatus
	status, friction := b.status(w)
	b.lastStatus = status
	under := status == boatUnderWater || status == boatUnderFlowingWater
	b.tickOutOfControl(under)
	inWater := b.water.height > 0
	if ridden {
		b.bubbleColumn(w, true)
		b.tickPaddles(w, under || inWater)
		return
	}

	if previous == boatInAir && status != boatInAir && status != boatOnLand {
		targetY := b.waterLevelAbove(w) - boatEntryDepth
		if !overlapsSolid(w, fallCtx(b.fallDistance), b.boatBox().moved(0, targetY-b.Y, 0)) {
			b.Y, b.VY, b.lastYd = targetY, 0, 0
		}
		b.lastStatus = boatInWater
		inWater = true
	} else {
		switch status {
		case boatUnderFlowingWater:
			b.VX *= boatWaterFriction
			b.VZ *= boatWaterFriction
			b.VY -= boatUnderFlowingSink
		case boatUnderWater:
			b.VX *= boatUnderWaterFriction
			b.VZ *= boatUnderWaterFriction
			b.VY = (b.VY - b.gravity() + boatUnderWaterLift*boatGravity/boatBuoyancyDiv) * boatWaterDamp
		case boatInWater:
			depth := b.water.height / BoatHeight
			b.VX *= boatWaterFriction
			b.VZ *= boatWaterFriction
			b.VY = (b.VY - b.gravity() + depth*boatGravity/boatBuoyancyDiv) * boatWaterDamp
		case boatOnLand:
			b.VX *= friction
			b.VZ *= friction
			b.VY -= b.gravity()
		default:
			b.VX *= boatAirFriction
			b.VZ *= boatAirFriction
			b.VY -= b.gravity()
		}
	}

	fx, fy, fz, ax, az := b.X, b.Y, b.Z, b.VX, b.VZ
	b.OnGround = b.move(w, ridden)
	if b.OnGround {
		for range 2 {
			slimeStep(w, b.X, b.Y, b.Z, BoatHalfWidth, b.VY, &b.VX, &b.VZ)
		}
	}
	b.Movement = b.stride.vehicleEvent(w, bodyMove{fx: fx, fy: fy, fz: fz, tx: b.X, ty: b.Y, tz: b.Z}, BoatHalfWidth, b.OnGround, false, inWater)
	b.stepMove, b.stepMoved = bodyMove{fx, fy, fz, b.X, b.Y, b.Z, ax, az, true}, true
	b.bubbleColumn(w, false)
	b.tickPaddles(w, under || inWater)
	return
}

func (b *Boat) status(w World) (boatStatus, float64) {
	under, flowing := b.waterStatus(w)
	if flowing {
		return boatUnderFlowingWater, 0
	}
	if under {
		return boatUnderWater, 0
	}
	if b.water.height > 0 {
		return boatInWater, 0
	}
	if friction, ok := b.groundFriction(w); ok && friction > 0 {
		return boatOnLand, friction
	}
	return boatInAir, 0
}

func (b *Boat) waterLevelAbove(w World) float64 {
	box := b.boatBox()
	maxY := int32(math.Ceil(box.maxY - b.lastYd))
layers:
	for y := int32(math.Floor(box.maxY)); y < maxY; y++ {
		var height float64
		for x := int32(math.Floor(box.minX)); x < int32(math.Ceil(box.maxX)); x++ {
			for z := int32(math.Floor(box.minZ)); z < int32(math.Ceil(box.maxZ)); z++ {
				cell := fluidCellOf(w.BlockAt(x, y, z))
				if cell.kind == fluidWater {
					height = max(height, fluidHeightAt(w, x, y, z, cell))
					if height >= 1 {
						continue layers
					}
				}
			}
		}
		return float64(y) + height
	}
	return float64(maxY + 1)
}

type PaddleSound struct {
	X, Y, Z float64
	Water   bool
	Pitch   float32
}

func (b *Boat) tickPaddles(w World, water bool) {
	if !b.LeftPaddle && !b.RightPaddle {
		b.paddlePos = [2]float32{}
		return
	}
	playable := water
	if !water && b.OnGround {
		_, playable = b.groundFriction(w)
	}
	vx, _, vz := LookVector(b.Yaw, 0)
	for i, on := range [2]bool{b.LeftPaddle, b.RightPaddle} {
		if !on {
			b.paddlePos[i] = 0
			continue
		}
		pos := b.paddlePos[i]
		if playable && float32(math.Mod(float64(pos), 2*math.Pi)) <= math.Pi/4 &&
			float32(math.Mod(float64(pos+math.Pi/8), 2*math.Pi)) >= math.Pi/4 {
			dx, dz := vz, -vx
			if i == 1 {
				dx, dz = -vz, vx
			}
			b.Paddles = append(b.Paddles, PaddleSound{
				X: b.X + dx, Y: b.Y, Z: b.Z + dz, Water: water, Pitch: 0.8 + 0.4*rand.Float32(),
			})
		}
		b.paddlePos[i] = pos + 0.3926991
	}
}

func (b *Boat) updateFluids(w World, withCurrent bool) {
	updateFluid(w, b.boatBox(), b.X, b.Y+BoatHeight, b.Z, withCurrent, &b.water, &b.lava)
	if !withCurrent {
		return
	}
	b.VX, b.VY, b.VZ = applyCurrents(w, &b.water, &b.lava, b.VX, b.VY, b.VZ)
}

func (b *Boat) boatBox() AABB {
	return AABB{
		minX: b.X - BoatHalfWidth, minY: b.Y, minZ: b.Z - BoatHalfWidth,
		maxX: b.X + BoatHalfWidth, maxY: b.Y + BoatHeight, maxZ: b.Z + BoatHalfWidth,
	}
}

func (b *Boat) waterStatus(w World) (under, flowing bool) {
	maxY := b.Y + BoatHeight
	d := maxY + 0.001
	for x := int32(math.Floor(b.X - BoatHalfWidth)); x < int32(math.Ceil(b.X+BoatHalfWidth)); x++ {
		for y := int32(math.Floor(maxY)); y < int32(math.Ceil(d)); y++ {
			for z := int32(math.Floor(b.Z - BoatHalfWidth)); z < int32(math.Ceil(b.Z+BoatHalfWidth)); z++ {
				cell := fluidCellOf(w.BlockAt(x, y, z))
				if cell.kind != fluidWater {
					continue
				}
				if d < float64(y)+fluidHeightAt(w, x, y, z, cell) {
					if cell.level != 0 {
						return true, true
					}
					under = true
				}
			}
		}
	}
	return under, flowing
}

func (b *Boat) tickOutOfControl(sunk bool) {
	if !sunk {
		b.outOfControl = 0
		return
	}
	b.outOfControl++
	if b.outOfControl >= boatOutOfControlTicks {
		b.EjectPassengers = true
	}
}

func (b *Boat) EyeInWater() bool { return b.water.eyesIn }

func (b *Boat) CanTakePassenger(seated, capacity int) bool {
	return seated < capacity && !b.EyeInWater() && b.outOfControl < boatOutOfControlTicks
}

func (b *Boat) TakeDamage(amount float64, creative bool) bool {
	return b.Hurt(amount, rules.DamageTypeGeneric, creative)
}

func (b *Boat) Hurt(amount float64, damageType registry.DamageType, creative bool) bool {
	if b.Dead || (b.Invulnerable && !creative && !rules.InvulnerabilityBypassed(damageType)) {
		return false
	}
	b.HurtDir = -b.HurtDir
	b.HurtTime = BoatHurtTicks
	b.HurtDamage += amount * 10
	if creative {
		b.Dead = true
		b.NoLoot = true
	} else if b.HurtDamage > BoatHurtBreakTotal {
		b.Dead = true
	}
	return true
}

func BoatTarget(id, entityType int32, b *Boat) ArrowTarget {
	minX, minY, minZ, maxX, maxY, maxZ := b.Box()
	return ArrowTarget{
		EntityID: id,
		Type:     entityType,
		MinX:     minX, MinY: minY, MinZ: minZ,
		MaxX: maxX, MaxY: maxY, MaxZ: maxZ,
		RootVehicle: id,
	}
}

func (b *Boat) Box() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return b.X - BoatHalfWidth, b.Y, b.Z - BoatHalfWidth,
		b.X + BoatHalfWidth, b.Y + BoatHeight, b.Z + BoatHalfWidth
}

func (b *Boat) Push(vx, vy, vz float64) {
	b.VX += vx
	b.VY += vy
	b.VZ += vz
}

func (b *Boat) EyePosition() (x, y, z float64) {
	return b.X, b.Y + BoatHeight, b.Z
}

func (b *Boat) CapFall() { CapFallAccumulation(b.VY, &b.fallDistance) }

func (b *Boat) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return b.Box()
}

func (b *Boat) move(w World, ridden bool) bool {
	onGround := false
	ctx, startY := fallCtx(b.fallDistance), b.Y
	dx, dy, dz, held := b.stuck.scale(b.VX, b.VY, b.VZ)
	if held {
		b.VX, b.VY, b.VZ = 0, 0, 0
	}
	b.lastYd = b.VY
	landingVY := b.VY
	if dy != 0 {
		out, _, blocked := clipMove(w, ctx, b.boatBox(), axisY, dy)
		b.Y = out.minY
		if dy < 0 {
			onGround = blocked
		}
		if blocked {
			b.VY = 0
		}
	}
	if dx != 0 || dz != 0 {
		out, _, blockedX, blockedZ := collideHorizontal(w, ctx, b.boatBox(), dx, dz)
		b.SetPos(out.minX+BoatHalfWidth, b.Y, out.minZ+BoatHalfWidth)
		if blockedX {
			b.VX = 0
		}
		if blockedZ {
			b.VZ = 0
		}
	}
	if onGround && !ridden {
		b.VY = bounceOffGround(w, b.X, b.Y, b.Z, BoatHalfWidth, landingVY, b.Y-startY, b.gravity(), 1, false)
		if b.VY > 0 {
			b.bounced = true
		}
	}
	f := blockSpeedFactor(w, b.X, b.Y, b.Z)
	b.VX *= f
	b.VZ *= f
	bankFall(&b.fallDistance, startY, b.Y, onGround)
	return onGround
}

func spanCells(from, span float64) (int32, int32) {
	return int32(math.Floor(from + 1e-9)), int32(math.Floor(from + span - 1e-9))
}

func (b *Boat) groundFriction(w World) (float64, bool) {
	box := b.boatBox()
	box.maxY, box.minY = box.minY, box.minY-0.001
	x0, x1 := int32(math.Floor(box.minX))-1, int32(math.Ceil(box.maxX))+1
	y0, y1 := int32(math.Floor(box.minY))-1, int32(math.Ceil(box.maxY))+1
	z0, z1 := int32(math.Floor(box.minZ))-1, int32(math.Ceil(box.maxZ))+1
	var sum float32
	n := 0
	for x := x0; x < x1; x++ {
		for z := z0; z < z1; z++ {
			edges := 0
			if x == x0 || x == x1-1 {
				edges++
			}
			if z == z0 || z == z1-1 {
				edges++
			}
			if edges == 2 {
				continue
			}
			for y := y0; y < y1; y++ {
				if edges > 0 && (y == y0 || y == y1-1) {
					continue
				}
				state := w.BlockAt(x, y, z)
				if registry.BlockOf(state) == registry.BlockLilyPad {
					continue
				}
				ox, oz := world.CollisionOffset(state, x, z)
				for _, shape := range cellBoxes(w, noCtx, state, x, y, z, math.Inf(1)) {
					contact := NewAABB(float64(x)+ox+shape.MinX, float64(y)+shape.MinY, float64(z)+oz+shape.MinZ,
						float64(x)+ox+shape.MaxX, float64(y)+shape.MaxY, float64(z)+oz+shape.MaxZ)
					if box.Crosses(contact) {
						sum += float32(rules.BlockFriction(state))
						n++
						break
					}
				}
			}
		}
	}
	if n == 0 {
		return 0, false
	}
	return float64(sum / float32(n)), true
}

func (b *Boat) burnTick() {
	b.LavaHurts, b.Extinguishes = 0, 0
	b.DousedCauldrons, b.MeltedSnow = b.DousedCauldrons[:0], b.MeltedSnow[:0]
	b.Slides = 0
	if b.FireTicks > 0 {
		if b.FireTicks%20 == 0 && b.lava.height <= 0 {
			b.Hurt(float64(onFireDamage), rules.DamageTypeOnFire, false)
		}
		b.FireTicks--
	}
	b.Burning = b.FireTicks > 0
}

func (b *Boat) TakeBounce() bool {
	n := b.bounced
	b.bounced = false
	return n
}

func (b *Boat) FallDistance() float64 { return b.fallDistance }

func (b *Boat) SetFallDistance(d float64) { b.fallDistance = d }
