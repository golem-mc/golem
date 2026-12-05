package entity

import (
	"math"
	"math/rand"
	"slices"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	thrownGravity       = 0.03
	thrownPotionGravity = 0.05
	thrownBottleGravity = 0.07
	thrownAirDrag       = 0.9900000095367432
	thrownWaterInertia  = 0.8
	windChargeHitDamage = 1.0
)

const (
	ThrownHalfSize   = 0.125
	ThrownHeight     = 0.25
	ThrownSpawnBelow = 0.1
)

type ThrownKind uint8

const (
	ThrownEgg ThrownKind = iota
	ThrownSnowball
	ThrownEnderPearl
	ThrownSplashPotion
	ThrownLingeringPotion
	ThrownWindCharge
	ThrownBreezeWindCharge
	ThrownSmallFireball
	ThrownLargeFireball
	ThrownWitherSkull
	ThrownDragonFireball
	ThrownExperienceBottle
	ThrownShulkerBullet
	ThrownLlamaSpit
)

const (
	FireballAcceleration     = 0.1
	fireballInertia          = float64(float32(0.95))
	fireballLiquidInertia    = float64(float32(0.8))
	dangerousSkullInertia    = float64(float32(0.73))
	SmallFireballHitDamage   = 5.0
	LargeFireballHitDamage   = 6.0
	WitherSkullOwnedDamage   = 8.0
	WitherSkullUnownedDamage = 5.0
)

func (k ThrownKind) IsFireball() bool {
	return k == ThrownSmallFireball || k == ThrownLargeFireball || k == ThrownWitherSkull || k == ThrownDragonFireball
}

func (k ThrownKind) NeverOnFire() bool { return k == ThrownShulkerBullet || k == ThrownWitherSkull }

func (k ThrownKind) Burns() bool { return k == ThrownSmallFireball || k == ThrownLargeFireball }

func (k ThrownKind) IsWindCharge() bool { return k == ThrownWindCharge || k == ThrownBreezeWindCharge }

func (k ThrownKind) EntityType() int32 {
	switch k {
	case ThrownSnowball:
		return protocol.EntityTypeSnowball
	case ThrownEnderPearl:
		return protocol.EntityTypeEnderPearl
	case ThrownSplashPotion:
		return protocol.EntityTypeSplashPotion
	case ThrownLingeringPotion:
		return protocol.EntityTypeLingeringPotion
	case ThrownBreezeWindCharge:
		return protocol.EntityTypeBreezeWindCharge
	case ThrownWindCharge:
		return protocol.EntityTypeWindCharge
	case ThrownSmallFireball:
		return protocol.EntityTypeSmallFireball
	case ThrownLargeFireball:
		return protocol.EntityTypeFireball
	case ThrownDragonFireball:
		return protocol.EntityTypeDragonFireball
	case ThrownWitherSkull:
		return protocol.EntityTypeWitherSkull
	case ThrownExperienceBottle:
		return protocol.EntityTypeExperienceBottle
	case ThrownShulkerBullet:
		return protocol.EntityTypeShulkerBullet
	case ThrownLlamaSpit:
		return protocol.EntityTypeLlamaSpit
	}
	return protocol.EntityTypeEgg
}

var thrownSizes = func() (sizes [ThrownLlamaSpit + 1]registry.EntityTypeSize) {
	for k := range sizes {
		sizes[k] = registry.EntityType(ThrownKind(k).EntityType()).Size()
	}
	return
}()

func (k ThrownKind) Size() registry.EntityTypeSize { return thrownSizes[k] }

func (k ThrownKind) halfWidth() float64 {
	switch k {
	case ThrownShulkerBullet, ThrownSmallFireball, ThrownWitherSkull, ThrownWindCharge, ThrownBreezeWindCharge:
		return shulkerBulletHalf
	case ThrownLargeFireball, ThrownDragonFireball:
		return 0.5
	}
	return ThrownHalfSize
}

func (k ThrownKind) throwable() bool {
	switch k {
	case ThrownEgg, ThrownSnowball, ThrownEnderPearl, ThrownSplashPotion, ThrownLingeringPotion, ThrownExperienceBottle:
		return true
	}
	return false
}

func (t *Thrown) blockBox(x, y, z float64) AABB {
	h := t.Kind.halfWidth()
	if t.Kind.IsWindCharge() {
		y -= windChargeBoxOffset
	}
	return AABB{x - h, y, z - h, x + h, y + 2*h, z + h}
}

func (k ThrownKind) IsPotion() bool {
	return k == ThrownSplashPotion || k == ThrownLingeringPotion
}

func (k ThrownKind) Gravity() float64 {
	if k == ThrownShulkerBullet {
		return shulkerBulletGravity
	}
	if k == ThrownLlamaSpit {
		return llamaSpitGravity
	}
	if k.IsWindCharge() || k.IsFireball() {
		return 0
	}
	if k.IsPotion() {
		return thrownPotionGravity
	}
	if k == ThrownExperienceBottle {
		return thrownBottleGravity
	}
	return thrownGravity
}

type ThrownEventKind uint8

const (
	ThrownHitTarget ThrownEventKind = iota
	ThrownBreak
	ThrownDeflected
	ThrownBubbleSurface
	ThrownSplashed
	ThrownBurnedUp
	ThrownExtinguished
)

const (
	thrownBurnFireTicks = 20
)

type ThrownEvent struct {
	Kind          ThrownEventKind
	Target        ArrowTarget
	Damage        float64
	X, Y, Z       float64
	Chicks        int
	BlockHit      BlockHit
	Volume, Pitch float32
}

type Thrown struct {
	ID     int32
	Silent bool
	Kind   ThrownKind
	Place
	VX, VY, VZ  float64
	Yaw, Pitch  float32
	TicksFrozen int

	TickCount int

	OwnerID   int32
	Dead      bool
	NoGravity bool

	Rand *rand.Rand

	RandSrc *ReplaySource

	AccelerationPower float64
	ExplosionPower    int
	Dangerous         bool
	Bullet            *bulletFlight
	noDeflect         int
	wasInWater        bool

	FireTicks int
	FireFlag  bool

	lastDeflectedBy int32

	LeftOwner        bool
	Passed           []int32
	HitAllowed       int32
	leftOwnerChecked bool
}

func NewThrown(id int32, kind ThrownKind, x, y, z, vx, vy, vz float64, ownerID int32, seed int64) *Thrown {
	yaw, pitch := ArrowAngles(vx, vy, vz)
	rolls := NewRolls(seed)
	t := &Thrown{
		AccelerationPower: FireballAcceleration,
		ExplosionPower:    1,
		ID:                id,
		Kind:              kind,
		X:                 x, Y: y, Z: z,
		VX: vx, VY: vy, VZ: vz,
		Yaw:     yaw,
		Pitch:   pitch,
		OwnerID: ownerID,
		Rand:    rolls.Rand,
		RandSrc: rolls.Src,
	}
	if kind.IsWindCharge() {
		t.AccelerationPower = 0
	}
	if kind == ThrownWindCharge {
		t.noDeflect = windChargeNoDeflectTicks
	}
	return t
}

const windChargeNoDeflectTicks = 5

func thrownHitMargin(tickCount int) float64 {
	margin := float64(tickCount-2) / 20
	if margin < 0 {
		margin = 0
	}
	if margin > 0.3 {
		margin = 0.3
	}
	return margin
}

func (t *Thrown) Step(w World, owner *ArrowTarget, targets []ArrowTarget) []ThrownEvent {
	return t.StepGather(w, func(*Thrown) (*ArrowTarget, []ArrowTarget) { return owner, targets })
}

// Gather after settling velocity because the caller may query the resulting MoveBox.
func (t *Thrown) StepGather(w World, gather func(*Thrown) (*ArrowTarget, []ArrowTarget)) []ThrownEvent {
	if t.Dead {
		return nil
	}
	if t.Y < float64(w.MinY())-64 {
		t.Dead = true
		return nil
	}

	t.TickCount++
	if t.noDeflect > 0 {
		t.noDeflect--
	}

	if t.Kind == ThrownLlamaSpit {
		owner, targets := gather(t)
		return t.stepSpit(w, owner, targets)
	}

	var bubbles []bubbleSpot
	pearl := t.Kind == ThrownEnderPearl
	if t.TickCount == 1 && t.Kind.throwable() {
		box := t.blockBox(t.X, t.Y, t.Z)
		for x := int32(math.Floor(box.minX)); x <= int32(math.Floor(box.maxX)); x++ {
			for y := int32(math.Floor(box.minY)); y <= int32(math.Floor(box.maxY)); y++ {
				for z := int32(math.Floor(box.minZ)); z <= int32(math.Floor(box.maxZ)); z++ {
					if drag, ok := rules.BubbleColumnDrag(w.BlockAt(x, y, z)); ok {
						t.VY = projectileBubbleSpeed(w, x, y, z, drag, t.VY, pearl, &bubbles)
					}
				}
			}
		}
	}

	var bulletTarget *ArrowTarget
	var splash []ThrownEvent
	var owner *ArrowTarget
	var targets []ArrowTarget
	bullet := t.Kind == ThrownShulkerBullet
	if bullet {
		var inLava bool
		splash, inLava = t.touchWater(w)
		if t.FireTicks > 0 && t.FireTicks%20 == 0 && (t.TickCount == 1 || !inLava) {
			t.Dead = true
			return append(splash, ThrownEvent{Kind: ThrownBurnedUp, X: t.X, Y: t.Y, Z: t.Z})
		}
		if t.FireTicks > 0 {
			t.FireTicks--
		}
		t.FireFlag = t.FireTicks > 0
		owner, targets = gather(t)
		bulletTarget = t.steerBullet(targets)
	} else if !t.NoGravity {
		t.VY -= t.Kind.Gravity()
	}

	if t.Kind.IsFireball() {
		t.accelerate(t.wasInWater)
	} else if t.Kind.IsWindCharge() {
		t.pushAlongHeading()
	} else if !bullet {
		if t.wasInWater {
			t.VX *= thrownWaterInertia
			t.VY *= thrownWaterInertia
			t.VZ *= thrownWaterInertia
		} else {
			t.VX *= thrownAirDrag
			t.VY *= thrownAirDrag
			t.VZ *= thrownAirDrag
		}
	}

	if !bullet {
		owner, targets = gather(t)
	}

	clip := clipProjectileFlight(w, t.X, t.Y, t.Z, t.VX, t.VY, t.VZ)
	blockHit := clip.ok
	endX, endY, endZ := clip.end(t.X, t.Y, t.Z, t.VX, t.VY, t.VZ)
	margin := thrownHitMargin(t.TickCount)
	ownerVehicle := int32(0)
	if owner != nil {
		ownerVehicle = owner.RootVehicle
	}
	hit, hitX, hitY, hitZ := sweepThrownTargets(t, targets, margin, ownerVehicle, t.X, t.Y, t.Z, endX, endY, endZ)
	fromX, fromY, fromZ := t.X, t.Y, t.Z
	t.SetPos(endX, endY, endZ)
	if hit != nil {
		t.SetPos(hitX, hitY, hitZ)
	}
	if !bullet {
		splash, _ = t.touchWater(w)
	}

	if bullet && hit == nil && !blockHit {
		t.bulletMoved(w, bulletTarget)
	}
	if t.Kind.IsFireball() || t.Kind.IsWindCharge() {
		rotateTowardsMovement(&t.Yaw, &t.Pitch, t.VX, t.VY, t.VZ)
	} else {
		t.Yaw = lerpRotation(t.Yaw, arrowTargetYaw(t.VX, t.VZ))
		t.Pitch = lerpRotation(t.Pitch, arrowTargetPitch(t.VY, t.VX, t.VZ))
	}

	moves := [1]bodyMove{{fx: fromX, fy: fromY, fz: fromZ, tx: t.X, ty: t.Y, tz: t.Z}}
	snow, inLava := false, false
	var burn burnEffects
	previousFire := t.FireTicks
	neverOnFire := t.Kind.NeverOnFire()
	wasOnFire := previousFire > 0 && !neverOnFire
	walkInside(w, moves[:], t.blockBox(0, 0, 0), func(x, y, z int32, state uint16, step int, from AABB, dx, dy, dz float64) bool {
		t.VY, _ = projectileBubblePush(w, x, y, z, state, from, dx, dy, dz, t.VY, pearl, &bubbles)
		isSnow, fire := registry.BlockOf(state) == registry.BlockPowderSnow, rules.IsFire(state)
		snow = snow || isSnow
		fluid := fluidNone
		if !isSnow && !fire {
			fluid = sweptFluid(w, x, y, z, state, from, dx, dy, dz)
		}
		inLava = inLava || fluid == fluidLava
		burn.note(step, &t.FireTicks, fire, fluid == fluidLava, fluid == fluidWater)
		return true
	})
	applyFreeze(&t.TicksFrozen, snow, inLava)
	events := splash
	if inLava && bullet {
		t.Dead = true
		return append(events, ThrownEvent{Kind: ThrownBurnedUp, X: t.X, Y: t.Y, Z: t.Z})
	}
	burn.flush(&t.FireTicks)
	if h := t.blockBox(0, 0, 0); rainLandsOn(w, t.X, t.Y, t.Z, h.maxY-h.minY) {
		t.FireTicks = 0
	}
	if wasOnFire && t.FireTicks <= 0 && !t.Kind.Burns() {
		events = append(events, ThrownEvent{Kind: ThrownExtinguished, X: t.X, Y: t.Y, Z: t.Z})
	}
	if neverOnFire && t.FireTicks <= previousFire {
		t.FireTicks = 0
	}
	if !bullet {
		if t.FireTicks > 0 {
			t.FireTicks--
		}
		t.FireFlag = t.FireTicks > 0
	}
	if t.Kind.Burns() {
		t.FireTicks = max(t.FireTicks, thrownBurnFireTicks)
		t.TicksFrozen = 0
	}
	for _, p := range bubbles {
		events = append(events, ThrownEvent{Kind: ThrownBubbleSurface, X: float64(p.x), Y: float64(p.y), Z: float64(p.z)})
	}

	if !t.LeftOwner && !t.leftOwnerChecked {
		if owner == nil {
			t.LeftOwner = true
		} else {
			box := t.thrownBox()
			t.LeftOwner = !ownerGroupTouching(&box, owner, ownerVehicle, targets)
		}
		t.leftOwnerChecked = true
	}
	t.leftOwnerChecked = false

	return append(events, t.hitOutcome(hit, clip)...)
}

func (t *Thrown) hitOutcome(hit *ArrowTarget, clip flightClip) []ThrownEvent {
	if hit != nil && deflectsProjectile(hit, t.Kind.IsWindCharge()) {
		if hit.EntityID == t.lastDeflectedBy {
			return nil
		}
		t.lastDeflectedBy = hit.EntityID
		reverseDeflection(&t.VX, &t.VY, &t.VZ, &t.Yaw, t.Rand, 1)
		if t.Kind.IsFireball() {
			t.AccelerationPower *= 0.5
		}
		return []ThrownEvent{{Kind: ThrownDeflected, Target: *hit, X: t.X, Y: t.Y, Z: t.Z}}
	}
	if hit != nil {
		t.Dead = true
		if t.Kind.IsPotion() || t.Kind == ThrownExperienceBottle {
			return []ThrownEvent{{
				Kind:   ThrownBreak,
				Target: *hit,
				X:      t.X, Y: t.Y, Z: t.Z,
			}}
		}
		return []ThrownEvent{{
			Kind:   ThrownHitTarget,
			Target: *hit,
			Damage: thrownHitDamage(t.Kind, hit.Type),
			X:      t.X, Y: t.Y, Z: t.Z,
			Chicks: t.chickRoll(),
		}}
	}
	if clip.ok {
		t.Dead = true
		return []ThrownEvent{{
			Kind: ThrownBreak,
			X:    t.X, Y: t.Y, Z: t.Z,
			Chicks: t.chickRoll(),
			BlockHit: BlockHit{
				X: clip.bx, Y: clip.by, Z: clip.bz,
				Face: clip.face,
				HitX: t.X, HitY: t.Y, HitZ: t.Z,
				State: clip.state, Border: clip.border,
			},
		}}
	}
	return nil
}

func (t *Thrown) touchWater(w World) (splash []ThrownEvent, inLava bool) {
	minX, minY, _, maxX, maxY, _ := t.BlastBox()
	inWater, inLava, _, _ := BoxFluidContact(w, t.X, minY, t.Z, maxX-minX, maxY-minY, minY)
	was := t.wasInWater
	t.wasInWater = inWater
	if !inWater || was || t.TickCount <= 1 {
		return nil, inLava
	}
	volume, pitch := splashSound(t.VX, t.VY, t.VZ, t.Rand)
	return []ThrownEvent{{Kind: ThrownSplashed, X: t.X, Y: t.Y, Z: t.Z, Volume: volume, Pitch: pitch}}, inLava
}

func (t *Thrown) accelerate(inWater bool) {
	inertia := fireballInertia
	switch {
	case inWater:
		inertia = fireballLiquidInertia
	case t.Kind == ThrownWitherSkull && t.Dangerous:
		inertia = dangerousSkullInertia
	}
	t.pushAlongHeading()
	t.VX *= inertia
	t.VY *= inertia
	t.VZ *= inertia
}

func (t *Thrown) pushAlongHeading() {
	if t.AccelerationPower == 0 {
		return
	}
	length := math.Sqrt(t.VX*t.VX + t.VY*t.VY + t.VZ*t.VZ)
	if length >= 1.0e-5 {
		t.VX += t.VX / length * t.AccelerationPower
		t.VY += t.VY / length * t.AccelerationPower
		t.VZ += t.VZ / length * t.AccelerationPower
	}
}

func thrownHitDamage(kind ThrownKind, entityType int32) float64 {
	if kind.IsWindCharge() {
		return windChargeHitDamage
	}
	switch kind {
	case ThrownSmallFireball:
		return SmallFireballHitDamage
	case ThrownLargeFireball:
		return LargeFireballHitDamage
	case ThrownWitherSkull:
		return WitherSkullOwnedDamage
	case ThrownShulkerBullet:
		return ShulkerBulletDamage
	case ThrownLlamaSpit:
		return LlamaSpitDamage
	}
	if kind != ThrownSnowball {
		return 0
	}
	return rules.SnowballHitDamage(entityType)
}

func (t *Thrown) chickRoll() int {
	if t.Kind != ThrownEgg || t.Rand == nil {
		return 0
	}
	if t.Rand.Intn(8) != 0 {
		return 0
	}
	n := 1
	if t.Rand.Intn(32) == 0 {
		n = 4
	}
	return n
}

func (t *Thrown) thrownBox() ArrowTarget {
	return t.thrownBoxFor(t.VX, t.VY, t.VZ)
}

func (t *Thrown) thrownBoxFor(vx, vy, vz float64) ArrowTarget {
	grow := ThrownHalfSize + 1
	return ArrowTarget{
		MinX: math.Min(t.X, t.X+vx) - grow,
		MinY: math.Min(t.Y, t.Y+vy) - 1,
		MinZ: math.Min(t.Z, t.Z+vz) - grow,
		MaxX: math.Max(t.X, t.X+vx) + grow,
		MaxY: math.Max(t.Y, t.Y+vy) + ThrownHeight + 1,
		MaxZ: math.Max(t.Z, t.Z+vz) + grow,
	}
}

// Pad this box for steering shulker bullets because it uses the current velocity.
func (t *Thrown) MoveBox() [6]float64 {
	b := t.blockBox(t.X, t.Y, t.Z)
	return [6]float64{
		math.Min(b.minX, b.minX+t.VX) - 1, math.Min(b.minY, b.minY+t.VY) - 1, math.Min(b.minZ, b.minZ+t.VZ) - 1,
		math.Max(b.maxX, b.maxX+t.VX) + 1, math.Max(b.maxY, b.maxY+t.VY) + 1, math.Max(b.maxZ, b.maxZ+t.VZ) + 1,
	}
}

func sweepThrownTargets(t *Thrown, targets []ArrowTarget, margin float64, ownerVehicle int32, fromX, fromY, fromZ, endX, endY, endZ float64) (*ArrowTarget, float64, float64, float64) {
	dx, dy, dz := endX-fromX, endY-fromY, endZ-fromZ
	var best *ArrowTarget
	bestT := math.Inf(1)
	var hx, hy, hz float64
	for i := range targets {
		target := &targets[i]
		if target.Unhittable || t.Kind == ThrownDragonFireball && (target.EntityID == t.OwnerID || MobType(target.Type) == TypeEnderDragon && target.EntityID > t.OwnerID && target.EntityID <= t.OwnerID+8) {
			continue
		}
		if ownerExcluded(t.OwnerID, ownerVehicle, t.LeftOwner, target) || slices.Contains(t.Passed, target.EntityID) {
			continue
		}
		enter, _, okT := world.SegmentAABB(fromX, fromY, fromZ, dx, dy, dz,
			target.MinX-margin, target.MinY-margin, target.MinZ-margin,
			target.MaxX+margin, target.MaxY+margin, target.MaxZ+margin)
		if !okT || enter <= 0 || enter >= bestT {
			continue
		}
		best, bestT = target, enter
		hx, hy, hz = fromX+dx*enter, fromY+dy*enter, fromZ+dz*enter
	}
	return best, hx, hy, hz
}

const (
	splashReach = 4.0
	splashRise  = 2.0
)

type SplashHit struct {
	Target ArrowTarget
	Scale  float64
}

func splashBox(x, y, z float64) (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return x - ThrownHalfSize, y, z - ThrownHalfSize,
		x + ThrownHalfSize, y + ThrownHeight, z + ThrownHalfSize
}

func (t *Thrown) SplashHits(x, y, z float64, targets []ArrowTarget) []SplashHit {
	margin := thrownHitMargin(t.TickCount)
	minX, minY, minZ, maxX, maxY, maxZ := splashBox(x, y, z)
	var hits []SplashHit
	for i := range targets {
		target := &targets[i]
		if target.Unhittable {
			continue
		}
		if target.MinX-margin >= maxX+splashReach || target.MaxX+margin <= minX-splashReach ||
			target.MinY-margin >= maxY+splashRise || target.MaxY+margin <= minY-splashRise ||
			target.MinZ-margin >= maxZ+splashReach || target.MaxZ+margin <= minZ-splashReach {
			continue
		}
		dist := boxesDistanceSq(minX, minY, minZ, maxX, maxY, maxZ,
			target.MinX-margin, target.MinY-margin, target.MinZ-margin,
			target.MaxX+margin, target.MaxY+margin, target.MaxZ+margin)
		if dist >= splashReach*splashReach {
			continue
		}
		hits = append(hits, SplashHit{Target: *target, Scale: 1 - math.Sqrt(dist)/splashReach})
	}
	return hits
}

func (t *Thrown) WaterHits(x, y, z float64, targets []ArrowTarget) []ArrowTarget {
	minX, minY, minZ, maxX, maxY, maxZ := splashBox(x, y, z)
	minX, minY, minZ = minX-splashReach, minY-splashRise, minZ-splashReach
	maxX, maxY, maxZ = maxX+splashReach, maxY+splashRise, maxZ+splashReach
	var hits []ArrowTarget
	for i := range targets {
		target := &targets[i]
		if target.Unhittable {
			continue
		}
		if target.MinX >= maxX || target.MaxX <= minX ||
			target.MinY >= maxY || target.MaxY <= minY ||
			target.MinZ >= maxZ || target.MaxZ <= minZ {
			continue
		}
		cx := (target.MinX + target.MaxX) / 2
		cz := (target.MinZ + target.MaxZ) / 2
		dx, dy, dz := cx-x, target.MinY-y, cz-z
		if dx*dx+dy*dy+dz*dz >= splashReach*splashReach {
			continue
		}
		hits = append(hits, *target)
	}
	return hits
}

func boxesDistanceSq(minX1, minY1, minZ1, maxX1, maxY1, maxZ1,
	minX2, minY2, minZ2, maxX2, maxY2, maxZ2 float64) float64 {
	dx := math.Max(math.Max(minX2-maxX1, minX1-maxX2), 0)
	dy := math.Max(math.Max(minY2-maxY1, minY1-maxY2), 0)
	dz := math.Max(math.Max(minZ2-maxZ1, minZ1-maxZ2), 0)
	return dx*dx + dy*dy + dz*dz
}

func (t *Thrown) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	b := t.blockBox(t.X, t.Y, t.Z)
	return b.minX, b.minY, b.minZ, b.maxX, b.maxY, b.maxZ
}

const windChargeBoxOffset = 0.15

func (t *Thrown) EyePosition() (x, y, z float64) {
	return t.X, t.Y + t.Kind.eyeHeight(), t.Z
}

func (k ThrownKind) eyeHeight() float64 {
	if k.IsWindCharge() {
		return 0
	}
	return float64(float32(2*k.halfWidth()) * 0.85)
}

func (t *Thrown) Push(vx, vy, vz float64) {
	t.VX += vx
	t.VY += vy
	t.VZ += vz
}

func (t *Thrown) Redirectable() bool {
	return registry.EntityType(t.Kind.EntityType()).InTag(registry.EntityTypeTagIDRedirectableProjectile)
}

func (t *Thrown) ProjectilePower() float64 {
	return t.AccelerationPower
}

func (t *Thrown) CanHitProjectile(p ArrowTarget) bool {
	switch {
	case p.EntityID == t.ID:
		return false
	case p.Type == protocol.EntityTypeShulkerBullet && t.Kind == ThrownShulkerBullet:
		return false
	case (p.Type == protocol.EntityTypeWindCharge || p.Type == protocol.EntityTypeBreezeWindCharge) && t.Kind.IsWindCharge():
		return false
	}
	grow := 2*math.Sqrt(t.VX*t.VX+t.VY*t.VY+t.VZ*t.VZ) + 2
	return p.MaxX >= math.Min(t.X, t.X+t.VX)-grow && p.MinX <= math.Max(t.X, t.X+t.VX)+grow &&
		p.MaxY >= math.Min(t.Y, t.Y+t.VY)-grow && p.MinY <= math.Max(t.Y, t.Y+t.VY)+grow &&
		p.MaxZ >= math.Min(t.Z, t.Z+t.VZ)-grow && p.MinZ <= math.Max(t.Z, t.Z+t.VZ)+grow
}

func (t *Thrown) Deflect(lx, ly, lz float64, aimed bool, ownerID int32) bool {
	if t.noDeflect > 0 {
		return false
	}
	if aimed {
		t.VX, t.VY, t.VZ = lx, ly, lz
	}
	t.OwnerID = ownerID
	t.AccelerationPower = FireballAcceleration
	return true
}

const SmallFireballBurnTicks = 100

func WitherSkullEffectSeconds(difficulty uint8) int32 {
	switch difficulty {
	case rules.DifficultyNormal:
		return 10
	case rules.DifficultyHard:
		return 40
	}
	return 0
}

func FireballDamage(kind ThrownKind, hasOwner, ownerLiving bool) (float64, registry.DamageType) {
	if kind == ThrownWitherSkull {
		if ownerLiving {
			return WitherSkullOwnedDamage, rules.DamageTypeWitherSkull
		}
		return WitherSkullUnownedDamage, rules.DamageTypeMagic
	}
	damage := SmallFireballHitDamage
	if kind == ThrownLargeFireball {
		damage = LargeFireballHitDamage
	}
	if hasOwner {
		return damage, rules.DamageTypeFireball
	}
	return damage, rules.DamageTypeUnattributedFireball
}

const WitherSkullKillHeal = 5.0
