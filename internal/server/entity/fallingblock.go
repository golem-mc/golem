package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	fallingGravity      = 0.04
	fallingGroundDragXZ = 0.7
	fallingGroundBounce = -0.5

	FallingHalfWidth       = 0.49
	FallingHeight          = 0.98
	FallingTrackingRange   = 10
	FallingUpdateInterval  = 20
	fallingOutOfWorldTicks = 100
	fallingLifetimeTicks   = 600
	fallingFastVelocity    = 1.0
	fallingRayStep         = 0.25
)

type FallingEventKind uint8

const (
	FallingLanded FallingEventKind = iota
	FallingDropped
	FallingHurt
	FallingBroken
	FallingSteppedOnRedstoneOre
)

type FallingEvent struct {
	Kind                FallingEventKind
	X, Y, Z             int32
	State               uint16
	FeetX, FeetY, FeetZ float64
	Damage              float64
	DamageType          registry.DamageType
}

type FallingBlock struct {
	ID int32
	Place
	VX, VY, VZ  float64
	OnGround    bool
	Collided    bool
	stuck       stuckFactor
	TicksFrozen int

	BlockState     uint16
	Time           int
	DropItem       bool
	HurtEntities   bool
	FallHurtMax    int
	FallHurtAmount float64
	CancelDrop     bool
	FallDistance   float64
	FireTicks      int
	LandedFall     float64
	NoGravity      bool

	StartX, StartY, StartZ int32

	Rand *rand.Rand

	Dead bool
}

func NewFallingBlock(id int32, x, y, z, vx, vy, vz float64, blockState uint16, seed int64) *FallingBlock {
	return &FallingBlock{
		ID: id,
		X:  x, Y: y, Z: z,
		VX: vx, VY: vy, VZ: vz,
		BlockState: blockState,
		DropItem:   true,
		Rand:       NewDice(seed),
	}
}

func (f *FallingBlock) SetHurtsEntities(amount float64, maxDamage int) {
	f.HurtEntities = true
	f.FallHurtAmount = amount
	f.FallHurtMax = maxDamage
}

func isFallingAnvil(b registry.Block) bool {
	return b == registry.BlockAnvil || b == registry.BlockChippedAnvil || b == registry.BlockDamagedAnvil
}

func isFallingStalactite(b registry.Block) bool {
	return b == registry.BlockPointedDripstone || b == registry.BlockSulfurSpike
}

func fallingDamageType(b registry.Block) registry.DamageType {
	switch {
	case isFallingAnvil(b):
		return rules.DamageTypeFallingAnvil
	case isFallingStalactite(b):
		return rules.DamageTypeFallingStalactite
	default:
		return rules.DamageTypeFallingBlock
	}
}

func (f *FallingBlock) causeFallDamage() []FallingEvent {
	if !f.HurtEntities {
		return nil
	}
	i := math.Ceil(f.FallDistance - 1)
	if i < 0 {
		return nil
	}
	damage := math.Min(math.Floor(float64(float32(i)*float32(f.FallHurtAmount))), float64(f.FallHurtMax))
	block := registry.BlockOf(f.BlockState)
	if isFallingAnvil(block) && damage > 0 && f.dice().Float64() < float64(0.05+float32(i)*0.05) {
		next, gone := registry.DamageAnvilState(f.BlockState)
		if gone {
			f.CancelDrop = true
		} else {
			f.BlockState = next
		}
	}
	if damage <= 0 {
		return nil
	}
	return []FallingEvent{{Kind: FallingHurt, Damage: damage, DamageType: fallingDamageType(block)}}
}

func (f *FallingBlock) HurtBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return f.X - FallingHalfWidth, f.Y, f.Z - FallingHalfWidth,
		f.X + FallingHalfWidth, f.Y + FallingHeight, f.Z + FallingHalfWidth
}

func (f *FallingBlock) dice() *rand.Rand {
	if f.Rand == nil {
		f.Rand = NewDice(int64(f.ID))
	}
	return f.Rand
}

func (f *FallingBlock) Step(w World) []FallingEvent {
	if f.Dead {
		return nil
	}
	if world.IsAirState(f.BlockState) {
		f.Dead = true
		return nil
	}
	f.Time++

	if f.Y < float64(w.MinY())-64 {
		f.Dead = true
		return nil
	}

	if !f.NoGravity {
		f.VY -= fallingGravity
	}
	oldX, oldY, oldZ := f.X, f.Y, f.Z
	ax, az := f.VX, f.VZ
	f.OnGround = f.move(w)
	freezeInside(w, bodyMove{fx: oldX, fy: oldY, fz: oldZ, tx: f.X, ty: f.Y, tz: f.Z},
		AABB{-FallingHalfWidth, 0, -FallingHalfWidth, FallingHalfWidth, FallingHeight, FallingHalfWidth}, &f.TicksFrozen)
	var events []FallingEvent
	if f.OnGround {
		if x, y, z, ok := unlitOreUnder(w, f.X, f.Y, f.Z, FallingHalfWidth); ok {
			events = append(events, FallingEvent{Kind: FallingSteppedOnRedstoneOre, X: x, Y: y, Z: z})
		}
	}

	blockX, blockY, blockZ := f.blockPosition()

	if rules.FallResetSweep(w, f.FallDistance, player.Position{X: oldX, Y: oldY, Z: oldZ},
		player.Position{X: f.X, Y: f.Y, Z: f.Z}, false, false) {
		f.FallDistance = 0
	}
	dyMoved := f.Y - oldY
	if dyMoved < 0 && fluidCellOf(w.BlockAt(blockX, blockY, blockZ)).kind != fluidWater {
		f.FallDistance -= float64(float32(dyMoved))
	}
	if BoxInLava(w, f.X, f.Y, f.Z, 2*FallingHalfWidth, FallingHeight) {
		f.FireTicks = max(f.FireTicks, 300)
	}
	var spots []bubbleSpot
	rel := AABB{-FallingHalfWidth, 0, -FallingHalfWidth, FallingHalfWidth, FallingHeight, FallingHalfWidth}
	walkInside(w, []bodyMove{{oldX, oldY, oldZ, f.X, f.Y, f.Z, ax, az, true}}, rel,
		func(x, y, z int32, state uint16, _ int, from AABB, dx, dy, dz float64) bool {
			if vy, ok := projectileBubblePush(w, x, y, z, state, from, dx, dy, dz, f.VY, true, &spots); ok {
				f.VY = vy
				if len(spots) == 0 {
					f.FallDistance = 0
				}
				spots = spots[:0]
			}
			honeySlideCell(state, x, y, z, f.X, f.Y, f.Z, 2*FallingHalfWidth, f.OnGround, &f.VX, &f.VY, &f.VZ, &f.FallDistance)
			return true
		})
	f.LandedFall = 0
	if f.OnGround {
		f.LandedFall = f.FallDistance
		events = append(events, f.causeFallDamage()...)
		f.FallDistance = 0
	}

	concrete, isPowder := registry.BlockOf(f.BlockState).Concrete()
	inWater := false
	if isPowder {
		if fluidCellOf(w.BlockAt(blockX, blockY, blockZ)).kind == fluidWater {
			inWater = true
		} else if f.VX*f.VX+f.VY*f.VY+f.VZ*f.VZ > fallingFastVelocity {
			if hit, ok := f.rayWater(w, oldX, oldY, oldZ); ok {
				blockX, blockY, blockZ = hit[0], hit[1], hit[2]
				inWater = true
			}
		}
	}

	if f.OnGround || inWater {
		f.VX *= fallingGroundDragXZ
		f.VY *= fallingGroundBounce
		f.VZ *= fallingGroundDragXZ
		if f.CancelDrop {
			f.Dead = true
			return append(events, f.brokenEvent(blockX, blockY, blockZ))
		}
		if isFallingStalactite(registry.BlockOf(f.BlockState)) {
			f.Dead = true
			return append(events, f.dropEvent(w, true, blockX, blockY, blockZ)...)
		}
		heldUp := !fallingFree(w.BlockAt(blockX, blockY-1, blockZ)) || (isPowder && inWater)
		if rules.CanBeReplaced(w.BlockAt(blockX, blockY, blockZ), registry.BlockAir, rules.PlacementContext{Face: protocol.FaceTop}) && heldUp {
			state := f.BlockState
			if cell := fluidCellOf(w.BlockAt(blockX, blockY, blockZ)); cell.kind == fluidWater && cell.level == 0 {
				if wet, ok := registry.WithBool(state, registry.PropWaterlogged, true); ok {
					state = wet
				}
			}
			if isPowder && (inWater || world.ConcretePowderTouchesLiquid(w, blockX, blockY, blockZ)) {
				state = concrete.DefaultState()
			}
			if w.PlacementSurvives(state, blockX, blockY, blockZ) {
				f.Dead = true
				return append(events, FallingEvent{Kind: FallingLanded, X: blockX, Y: blockY, Z: blockZ, State: state})
			}
		}
		f.Dead = true
		return append(events, f.dropEvent(w, true, blockX, blockY, blockZ)...)
	}

	if f.expired(w, blockY) {
		return append(events, f.dropEvent(w, false, blockX, blockY, blockZ)...)
	}

	f.VX *= airDragFloat
	f.VY *= airDragFloat
	f.VZ *= airDragFloat
	return events
}

func (f *FallingBlock) RideTick(w World) []FallingEvent {
	f.VX, f.VY, f.VZ = 0, 0, 0
	f.OnGround = false
	f.LandedFall = 0
	if world.IsAirState(f.BlockState) || f.Y < float64(w.MinY())-64 {
		f.Dead = true
		return nil
	}
	f.Time++
	x, y, z := f.blockPosition()
	if f.expired(w, y) {
		return f.dropEvent(w, false, x, y, z)
	}
	return nil
}

func (f *FallingBlock) expired(w World, y int32) bool {
	if (f.Time > fallingOutOfWorldTicks && y <= w.MinY()) || f.Time > fallingLifetimeTicks {
		f.Dead = true
		return true
	}
	return false
}

func (f *FallingBlock) dropEvent(w World, broken bool, x, y, z int32) []FallingEvent {
	if !f.DropItem || !w.BoolRule(world.RuleEntityDrops) {
		return nil
	}
	drop := FallingEvent{Kind: FallingDropped, State: f.BlockState, FeetX: f.X, FeetY: f.Y, FeetZ: f.Z}
	if !broken {
		return []FallingEvent{drop}
	}
	return []FallingEvent{f.brokenEvent(x, y, z), drop}
}

func (f *FallingBlock) brokenEvent(x, y, z int32) FallingEvent {
	return FallingEvent{Kind: FallingBroken, X: x, Y: y, Z: z, State: f.BlockState,
		FeetX: f.X, FeetY: f.Y, FeetZ: f.Z}
}

func (f *FallingBlock) blockPosition() (int32, int32, int32) {
	return int32(math.Floor(f.X)), int32(math.Floor(f.Y)), int32(math.Floor(f.Z))
}

func (f *FallingBlock) rayWater(w World, oldX, oldY, oldZ float64) ([3]int32, bool) {
	dx, dy, dz := f.X-oldX, f.Y-oldY, f.Z-oldZ
	steps := int(math.Max(math.Abs(dy), math.Max(math.Abs(dx), math.Abs(dz)))/fallingRayStep) + 1
	for i := 1; i <= steps; i++ {
		frac := float64(i) / float64(steps)
		x := int32(math.Floor(oldX + dx*frac))
		y := int32(math.Floor(oldY + dy*frac))
		z := int32(math.Floor(oldZ + dz*frac))
		state := w.BlockAt(x, y, z)
		if fluidCellOf(state).kind == fluidWater {
			return [3]int32{x, y, z}, true
		}
		if cellExtent(w, state, x, y, z) > 0 {
			return [3]int32{}, false
		}
	}
	return [3]int32{}, false
}

func fallingFree(state uint16) bool {
	return registry.CanFallThrough(state)
}

func (f *FallingBlock) move(w World) bool {
	x, y, z := f.X, f.Y, f.Z
	onGround, collided := moveBox(w, f.collideCtx(), &x, &y, &z, &f.VX, &f.VY, &f.VZ, &f.stuck, FallingHalfWidth, FallingHeight)
	f.Collided = collided
	f.SetPos(x, y, z)
	return onGround
}

func (f *FallingBlock) EyePosition() (x, y, z float64) {
	return f.X, f.Y + float64(float32(FallingHeight)*float32(0.85)), f.Z
}

func (f *FallingBlock) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return f.X - FallingHalfWidth, f.Y, f.Z - FallingHalfWidth,
		f.X + FallingHalfWidth, f.Y + FallingHeight, f.Z + FallingHalfWidth
}

func (f *FallingBlock) Push(vx, vy, vz float64) {
	f.VX += vx
	f.VY += vy
	f.VZ += vz
}

func (f *FallingBlock) collideCtx() collideCtx {
	return collideCtx{fallDistance: f.FallDistance, fallingBlock: true}
}

func (f *FallingBlock) CapFall() { CapFallAccumulation(f.VY, &f.FallDistance) }
