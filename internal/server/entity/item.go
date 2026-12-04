package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

const (
	gravity      = 0.04
	drag         = airDragFloat
	despawnTicks = 6000

	BreakPickupDelay  = 10
	ThrownPickupDelay = 40

	size     = 0.25
	halfSize = size / 2

	ItemHalfSize = halfSize

	ItemUnlimitedAge = math.MinInt16

	ItemExtendedAge = -despawnTicks

	mergeInflate   = 0.5
	ItemMergeReach = 2*halfSize + mergeInflate
)

const (
	PlayerWidth  = 0.6
	PlayerHalf   = PlayerWidth / 2
	PlayerHeight = 1.8
)

type ItemEventKind uint8

const (
	ItemDestroyed ItemEventKind = iota
	ItemBurned
	ItemExtinguished
	ItemDousedCauldron
	ItemSteppedOnRedstoneOre
	ItemBubbleSurface
	ItemSnowflake
	ItemSplashed
	ItemBounced
	ItemHurt
)

type ItemEvent struct {
	Kind          ItemEventKind
	X, Y, Z       int32
	Volume, Pitch float32
}

type Item struct {
	ID      int32
	Stack   protocol.ItemStack
	HurtAsk func(damage float32, damageType registry.DamageType, health int)

	Place
	VX, VY, VZ     float64
	OnGround       bool
	fallDistance   float64
	LandedFall     float64
	CrossedSection bool
	NoGravity      bool
	Invulnerable   bool

	webbed      stuckFactor
	lastMove    bodyMove
	hasLastMove bool
	support     rules.Support
	noBlocks    bool

	Age              int
	PickupDelay      int
	Health           int
	Dead             bool
	InvulnerableTime int

	Target *uuid.UUID

	water, lava fluidTracker

	fireTicks   int
	TicksFrozen int
	fireFlag    bool

	tickCount  int
	wasInWater bool
	bouncedOff bool

	syncNeeded bool

	mergeTaken bool
	MergeAsk   func(survivor, victim *Item) bool

	Rand   *rand.Rand
	seed   int64
	seeded bool
}

func (it *Item) TakeSync() bool {
	if it.syncNeeded {
		it.syncNeeded = false
		return true
	}
	return false
}

func (it *Item) TakeMerge() bool {
	if it.mergeTaken {
		it.mergeTaken = false
		return true
	}
	return false
}

func NewItem(id int32, stack protocol.ItemStack, x, y, z, vx, vy, vz float64, pickupDelay int, seed int64) *Item {
	return &Item{
		ID:          id,
		Stack:       stack,
		X:           x,
		Y:           y,
		Z:           z,
		VX:          vx,
		VY:          vy,
		VZ:          vz,
		Health:      5,
		PickupDelay: pickupDelay,
		seed:        seed,
		seeded:      true,
	}
}

func (it *Item) MakeFake() {
	it.PickupDelay = pickupDelayInfinite
	it.Age = despawnTicks - 1
}

func (it *Item) dice() *rand.Rand {
	if it.Rand == nil {
		seed := int64(it.ID)
		if it.seeded {
			seed = it.seed
		}
		it.Rand = NewDice(seed)
	}
	return it.Rand
}

func (it *Item) fireImmune() bool {
	return registry.StackResistsDamage(it.Stack, rules.DamageTypeInFire)
}

func (it *Item) SetFire(ticks int) { it.fireTicks = ticks }

func (it *Item) FireTicks() int { return it.fireTicks }

func (it *Item) FireFlag() bool { return it.fireFlag }

func (it *Item) isOnFire() bool {
	return it.fireTicks > 0 && !it.fireImmune()
}

func (it *Item) hurt(damage float32, damageType registry.DamageType, events *[]ItemEvent) bool {
	return it.hurtBy(damage, damageType, false, events)
}

func (it *Item) Hurt(damage float32, damageType registry.DamageType, creative bool) bool {
	return it.hurtBy(damage, damageType, creative, nil)
}

func (it *Item) hurtBy(damage float32, damageType registry.DamageType, creative bool, events *[]ItemEvent) bool {
	if it.Dead || ((it.Invulnerable || it.InvulnerableTime > 0) && !creative && !rules.InvulnerabilityBypassed(damageType)) {
		return false
	}
	if (damageType.InTag(registry.DamageTypeTagIDIsFire) && it.fireImmune()) ||
		registry.StackResistsDamage(it.Stack, damageType) {
		return false
	}
	if it.HurtAsk != nil {
		it.HurtAsk(damage, damageType, it.Health)
	}
	return it.lose(damage, events)
}

func (it *Item) lose(damage float32, events *[]ItemEvent) bool {
	it.Health = int(float32(it.Health) - damage)
	if events != nil {
		*events = append(*events, ItemEvent{Kind: ItemHurt})
	}
	if it.Health <= 0 {
		it.Dead = true
		if events != nil {
			*events = append(*events, ItemEvent{Kind: ItemDestroyed})
		}
	}
	return true
}

func (it *Item) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return it.X - halfSize, it.Y - halfSize, it.Z - halfSize,
		it.X + halfSize, it.Y + halfSize, it.Z + halfSize
}

func (it *Item) FeetPosition() (x, y, z float64) {
	return it.X, it.Y - halfSize, it.Z
}

func (it *Item) EyePosition() (x, y, z float64) {
	return it.X, it.Y - halfSize + itemEyeHeight, it.Z
}

func (it *Item) HurtByBlast(damage float64, damageType registry.DamageType) bool {
	return it.HurtByCausedBlast(damage, damageType, false)
}

func (it *Item) HurtByCausedBlast(damage float64, damageType registry.DamageType, creative bool) bool {
	return it.Hurt(float32(damage), damageType, creative) && it.Dead
}

func (it *Item) Push(vx, vy, vz float64) {
	it.VX += vx
	it.VY += vy
	it.VZ += vz
	it.syncNeeded = true
}

func (it *Item) CapFall() { CapFallAccumulation(it.VY, &it.fallDistance) }

func (it *Item) SetFallDistance(d float64) { it.fallDistance = d }

func (it *Item) FallDistance() float64 { return it.fallDistance }

func (it *Item) RideTick(w World, near func(*Item) []*Item) []ItemEvent {
	it.VX, it.VY, it.VZ = 0, 0, 0
	it.LandedFall = 0
	return it.Step(w, near)
}

func (it *Item) Step(w World, near func(*Item) []*Item) []ItemEvent {
	if it.Dead || it.Y < float64(w.MinY())-64 {
		it.Dead = true
		it.CrossedSection = false
		return nil
	}
	var events []ItemEvent
	if it.InvulnerableTime > 0 {
		it.InvulnerableTime--
	}
	it.tickCount++

	inWater, inLava, waterHeight, lavaHeight := it.updateFluids(w)
	if inWater && !it.wasInWater && it.tickCount > 1 {
		events = append(events, it.splash())
	}
	it.wasInWater = inWater
	oldVX, oldVY, oldVZ := it.VX, it.VY, it.VZ

	oldX, oldY, oldZ := it.X, it.Y-halfSize, it.Z

	if it.fireTicks > 0 {
		if it.fireImmune() {
			it.fireTicks = 0
		} else {
			if it.fireTicks%20 == 0 && !inLava {
				it.hurt(onFireDamage, rules.DamageTypeOnFire, &events)
			}
			it.fireTicks--
		}
	}
	it.fireFlag = it.fireTicks > 0

	if it.PickupDelay > 0 && it.PickupDelay != pickupDelayInfinite {
		it.PickupDelay--
	}

	switch {
	case inWater && waterHeight > floatHeight:
		it.setFluidMovement(fluidDrag)
	case inLava && lavaHeight > floatHeight:
		it.setFluidMovement(lavaDrag)
	default:
		if !it.NoGravity {
			it.VY -= gravity
		}
	}

	stuck := it.insideSolid(w)
	if stuck {
		it.moveTowardsClosestSpace(w)
	}

	if !it.OnGround || it.VX*it.VX+it.VZ*it.VZ > restThreshold || (it.tickCount+int(it.ID))%4 == 0 {
		fx, fy, fz, ax, az := it.X, it.Y, it.Z, it.VX, it.VZ
		if stuck {
			it.SetPos(it.X+it.VX, it.Y+it.VY, it.Z+it.VZ)
		} else {
			it.move(w)
			if it.bouncedOff {
				events = append(events, ItemEvent{Kind: ItemBounced})
			}
		}
		it.lastMove = bodyMove{fx, fy, fz, it.X, it.Y, it.Z, ax, az, !stuck}
		it.hasLastMove = true
		if !stuck {
			it.insideEffects(w, &events)
		}
		g := airDragFloat
		if it.OnGround {
			g = float64(float32(airDragFloat) * float32(itemFrictionBelow(w, it.X, it.Y-halfSize, it.Z, it.support)))
		}
		it.VX *= g
		it.VY *= airDragFloat
		it.VZ *= g
		if it.OnGround && it.VY < 0 {
			it.VY = -it.VY * 0.5
		}
	} else if !stuck {
		it.insideEffects(w, &events)
	}

	x0, y0, z0 := math.Floor(oldX), math.Floor(oldY), math.Floor(oldZ)
	x1, y1, z1 := math.Floor(it.X), math.Floor(it.Y-halfSize), math.Floor(it.Z)
	crossedBlock := x0 != x1 || y0 != y1 || z0 != z1
	it.CrossedSection = crossedBlock &&
		world.PackSectionPos(int32(x0)>>4, int32(y0)>>4, int32(z0)>>4) !=
			world.PackSectionPos(int32(x1)>>4, int32(y1)>>4, int32(z1)>>4)
	if it.tickCount%mergeScanPeriod(crossedBlock) == 0 {
		it.mergeWithNeighbours(near)
	}

	it.ageOneTick()

	it.updateFluids(w)
	if dx, dy, dz := it.VX-oldVX, it.VY-oldVY, it.VZ-oldVZ; dx*dx+dy*dy+dz*dz > 0.01 {
		it.syncNeeded = true
	}
	if it.water.height > 0 || it.lava.height > 0 {
		it.syncNeeded = true
	}

	return events
}

func (it *Item) ageOneTick() {
	if it.Age != ItemUnlimitedAge {
		it.Age++
	}
}

func groundFrictionBelow(w rules.BlockAt, x, feetY, z, halfWidth float64) float64 {
	bx, maxX := rules.CellRange(x-halfWidth, x+halfWidth)
	var bz int32
	oneColumn := bx == maxX
	if oneColumn {
		var maxZ int32
		bz, maxZ = rules.CellRange(z-halfWidth, z+halfWidth)
		oneColumn = bz == maxZ
	}
	if !oneColumn {
		bx, _, bz = rules.StandingBlock(w, x, feetY, z, halfWidth)
	}
	state := w.BlockAt(bx, int32(math.Floor(feetY-0.500001)), bz)
	return float64(float32(rules.BlockFriction(state)))
}

func itemFrictionBelow(w rules.BlockAt, x, feetY, z float64, sup rules.Support) float64 {
	var supState uint16
	if sup.Found {
		supState = w.BlockAt(sup.X, sup.Y, sup.Z)
	}
	return float64(float32(rules.BlockFriction(rules.BelowState(w, feetY, x, z, sup, supState))))
}

func slimeStep(w World, x, feetY, z, halfWidth, vy float64, vx, vz *float64) {
	if *vx == 0 && *vz == 0 {
		return
	}
	slimeStepOn(rules.OnPos(w, x, feetY, z, halfWidth), vy, vx, vz)
}

func unlitOreUnder(w World, x, y, z, halfWidth float64) (cx, cy, cz int32, ok bool) {
	cx, cy, cz, state := rules.OnPosCell(w, x, y, z, halfWidth)
	return cx, cy, cz, rules.IsRedstoneOre(state) && !registry.StateLit(state)
}

func slimeStepOn(state uint16, vy float64, vx, vz *float64) {
	if s, ok := rules.SlimeStepScale(vy); ok && registry.BlockOf(state) == registry.BlockSlimeBlock {
		*vx *= s
		*vz *= s
	}
}

func gravityOf(noGravity bool) float64 {
	if noGravity {
		return 0
	}
	return gravity
}

func bounceOffGround(w World, x, feetY, z, halfWidth, vy, moved, g, airDrag float64, living bool) float64 {
	if -vy <= g {
		return 0
	}
	state := rules.OnPos(w, x, feetY, z, halfWidth)
	return rules.BouncedFall(vy, moved, g, airDrag, rules.BlockBounceRestitution(state, living))
}

func (it *Item) setFluidMovement(multiplier float64) {
	it.VX *= multiplier
	if it.VY < fluidRiseCap {
		it.VY += fluidRise
	}
	it.VZ *= multiplier
}

func (it *Item) move(w World) {
	it.OnGround, it.bouncedOff = false, false
	ctx, startX, startY, startZ := fallCtx(it.fallDistance), it.X, it.Y, it.Z
	dx, dy, dz, webbed := it.webbed.scale(it.VX, it.VY, it.VZ)
	if webbed {
		it.VX, it.VY, it.VZ = 0, 0, 0
	}
	cells := gatherMoveCells(w, it.itemBox(), dx, dy, dz, 0)
	defer cells.release()
	ctx.moveCells = &cells
	if dy < 0 {
		oldY := it.Y
		landY, blocked := clipFall(w, ctx, it.X, it.Z, halfSize, it.Y-halfSize, dy)
		it.Y = landY + halfSize
		if blocked {
			it.VY = bounceOffGround(w, it.X, it.Y-halfSize, it.Z, halfSize, it.VY, it.Y-oldY, gravityOf(it.NoGravity), airDragFloat, false)
			if it.VY > 0 {
				it.syncNeeded = true
				it.bouncedOff = true
			}
			it.OnGround = true
		}
	} else if dy > 0 {
		topY, blocked := clipRise(w, ctx, it.X, it.Z, halfSize, it.Y+halfSize, dy)
		it.Y = topY - halfSize
		if blocked {
			it.VY = 0
		}
	}
	if dx != 0 || dz != 0 {
		box, _, blockedX, blockedZ := collideHorizontal(w, ctx, it.itemBox(), dx, dz)
		cx, cz := box.centerXZ()
		it.SetPos(cx, it.Y, cz)
		if blockedX {
			it.VX = 0
		}
		if blockedZ {
			it.VZ = 0
		}
	}
	feetY := it.Y - halfSize
	var supState uint16
	if it.OnGround {
		it.support, supState = rules.SupportMoved(w, it.X, feetY, it.Z, halfSize, it.X-startX, it.Z-startZ, it.noBlocks)
		it.noBlocks = !it.support.Found
	} else {
		it.support, it.noBlocks = rules.Support{}, false
	}
	f, useHere := speedFactorHere(feetBlock(w, it.X, feetY, it.Z))
	if !useHere {
		f = rules.BlockSpeedFactor(rules.BelowState(w, feetY, it.X, it.Z, it.support, supState))
	}
	it.VX *= f
	it.VZ *= f
	it.LandedFall = bankFall(&it.fallDistance, startY, it.Y, it.OnGround)
	it.webbed = stuckIn(w, it.itemBox(), it.X, feetY, it.Z, false, false, false, false)
}

func (it *Item) insideSolid(w World) bool {
	box := it.itemBox()
	box.deflate(physicsEpsilon)
	return overlapsSolid(w, noCtx, box)
}

func (it *Item) moveTowardsClosestSpace(w World) {
	it.VX, it.VY, it.VZ = moveTowardsClosestSpace(w, it.X, it.Y, it.Z, it.VX, it.VY, it.VZ, it.dice())
}

func (it *Item) insideEffects(w World, events *[]ItemEvent) {
	if it.OnGround {
		x, y, z, state := rules.OnPosSupport(w, it.X, it.Y-halfSize, it.Z, it.support)
		slimeStepOn(state, it.VY, &it.VX, &it.VZ)
		if rules.IsRedstoneOre(state) && !registry.StateLit(state) {
			*events = append(*events, ItemEvent{Kind: ItemSteppedOnRedstoneOre, X: x, Y: y, Z: z})
		}
	}
	wasOnFire := it.isOnFire()
	previousFireTicks := it.fireTicks
	var spots []bubbleSpot
	var cauldrons [][3]int32
	inSnow, inLava := false, false
	var moves []bodyMove
	if it.hasLastMove {
		moves = []bodyMove{it.lastMove}
	}
	rel := AABB{-halfSize, -halfSize, -halfSize, halfSize, halfSize, halfSize}
	walkInside(w, moves, rel, func(x, y, z int32, state uint16, _ int, from AABB, dx, dy, dz float64) bool {
		if vy, ok := projectileBubblePush(w, x, y, z, state, from, dx, dy, dz, it.VY, true, &spots); ok {
			it.VY = vy
			for _, p := range spots {
				*events = append(*events, ItemEvent{Kind: ItemBubbleSurface, X: p.x, Y: p.y, Z: p.z})
			}
			spots = spots[:0]
		}
		fluid := sweptFluid(w, x, y, z, state, from, dx, dy, dz)
		switch {
		case rules.IsLayeredCauldron(state):
			cauldrons = append(cauldrons, [3]int32{x, y, z})
		case fluid == fluidWater:
			it.fireTicks = 0
		case fluid == fluidLava || sweptLavaCauldron(x, y, z, state, from, dx, dy, dz):
			inLava = true
			if !it.fireImmune() && it.fireTicks < fireTicksLava {
				it.fireTicks = fireTicksLava
			}
			if it.hurt(lavaDamage, rules.DamageTypeLava, events) && (it.Health <= 0 || it.tickCount%10 == 0) {
				*events = append(*events, ItemEvent{Kind: ItemBurned})
			}
		case rules.IsFire(state):
			damage := fireBlockDamage
			if rules.IsSoulFire(state) {
				damage = soulFireDamage
			}
			if !it.fireImmune() && it.fireTicks < fireTicksFire {
				it.fireTicks = fireTicksFire
			}
			it.hurt(damage, rules.DamageTypeInFire, events)
		case rules.IsHoneyBlock(state):
			if rules.HoneySliding(x, y, z, it.X, it.Y-halfSize, it.Z, it.VY, size, it.OnGround) {
				it.VX, it.VY, it.VZ = rules.HoneySlide(it.VX, it.VY, it.VZ)
				it.fallDistance = 0
			}
		case rules.IsCactus(state):
			it.hurt(cactusDamage, rules.DamageTypeCactus, events)
		case rules.IsPowderSnow(state):
			inSnow = true
			if it.VX != 0 || it.VZ != 0 {
				*events = append(*events, ItemEvent{Kind: ItemSnowflake, X: x, Y: y, Z: z})
			}
		}
		return !it.Dead
	})
	applyFreeze(&it.TicksFrozen, inSnow, inLava)
	if it.isOnFire() {
		for _, c := range cauldrons {
			it.fireTicks = 0
			*events = append(*events, ItemEvent{Kind: ItemDousedCauldron, X: c[0], Y: c[1], Z: c[2]})
		}
	}
	if b := it.itemBox(); rainLandsOn(w, it.X, b.minY, it.Z, b.maxY-b.minY) {
		it.fireTicks = 0
	}
	if wasOnFire && !it.isOnFire() {
		*events = append(*events, ItemEvent{Kind: ItemExtinguished})
	}
	if !it.isOnFire() && it.fireTicks <= previousFireTicks {
		it.fireTicks = -1
	}
}

func mergeScanPeriod(moved bool) int {
	if moved {
		return 2
	}
	return 40
}

func (it *Item) isMergable() bool {
	return !it.Dead && it.PickupDelay != pickupDelayInfinite &&
		it.Age != ItemUnlimitedAge && it.Age < despawnTicks &&
		it.Stack.Count < registry.StackMaxStackSize(it.Stack)
}

func areMergable(a, b protocol.ItemStack) bool {
	if b.Count+a.Count > registry.StackMaxStackSize(a) {
		return false
	}
	return a.Same(b)
}

func (it *Item) mergeWithNeighbours(near func(*Item) []*Item) {
	if near == nil || !it.isMergable() {
		return
	}
	for _, other := range near(it) {
		if other == nil || other == it || other.Dead {
			continue
		}
		if !other.isMergable() || !mergeBoxesMeet(it, other) {
			continue
		}
		it.tryToMerge(other)
		if it.Dead {
			return
		}
	}
}

func sameTarget(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (it *Item) tryToMerge(other *Item) {
	if !sameTarget(it.Target, other.Target) || !areMergable(it.Stack, other.Stack) {
		return
	}
	survivor, victim := it, other
	if other.Stack.Count >= it.Stack.Count {
		survivor, victim = other, it
	}
	if it.MergeAsk != nil && it.MergeAsk(survivor, victim) {
		return
	}
	MergeStacks(survivor, victim)
}

func MergeStacks(survivor, victim *Item) {
	room := min(registry.StackMaxStackSize(survivor.Stack), 64) - survivor.Stack.Count
	take := min(room, victim.Stack.Count)
	survivor.Stack.Count += take
	victim.Stack.Count -= take
	survivor.PickupDelay = max(survivor.PickupDelay, victim.PickupDelay)
	survivor.Age = min(survivor.Age, victim.Age)
	survivor.mergeTaken = true
	if victim.Stack.Empty() {
		victim.Dead = true
	}
}

func mergeBoxesMeet(a, b *Item) bool {
	h, g := halfSize, mergeInflate
	return a.X+h+g > b.X-h && a.X-h-g < b.X+h &&
		a.Y+h > b.Y-h && a.Y-h < b.Y+h &&
		a.Z+h+g > b.Z-h && a.Z-h-g < b.Z+h
}

func (it *Item) ShouldDespawn() bool {
	return it.Age >= despawnTicks
}

func (it *Item) PickupDue() bool {
	return it.PickupDelay == 0
}

func (it *Item) splash() ItemEvent {
	volume, pitch := splashSound(it.VX, it.VY, it.VZ, it.dice())
	return ItemEvent{Kind: ItemSplashed, Volume: volume, Pitch: pitch}
}

func splashSound(vx, vy, vz float64, r *rand.Rand) (volume, pitch float32) {
	volume = min(1, float32(math.Sqrt(vx*vx*0.2+vy*vy+vz*vz*0.2))*0.2)
	if r == nil {
		return volume, 1
	}
	return volume, 1 + (r.Float32()-r.Float32())*0.4
}
