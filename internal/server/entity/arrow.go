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
	arrowGravity      = 0.05
	arrowAirDrag      = 0.99
	arrowWaterInertia = 0.6
	ArrowBaseDamage   = 2.0
	arrowLifeLimit    = 1200
	arrowShakeTicks   = 7
	arrowStuckOffset  = 0.05000000074505806

	arrowPotionDecay = 600

	arrowFallInflate = 0.06

	ArrowNoLastState = ^uint16(0)
)

type ArrowEffect struct {
	Tipped    bool
	Color     int32
	HasColor  bool
	Name      string
	Ticks     int32
	Amplifier int32
	More      []ArrowStatus
}

type ArrowStatus struct {
	Name      string
	Ticks     int32
	Amplifier int32
}

func (e ArrowEffect) IsPlain() bool {
	return !e.Tipped && !e.HasColor && e.Color == 0 && e.Name == "" && e.Ticks == 0 && e.Amplifier == 0 && len(e.More) == 0
}

const (
	ArrowHalfSize   = 0.25
	ArrowHeight     = 0.5
	ArrowSpawnBelow = 0.1
)

type ArrowPickup uint8

const (
	PickupDisallowed ArrowPickup = iota
	PickupAllowed
	PickupCreativeOnly
)

type ArrowTarget struct {
	EntityID                           int32
	Type                               int32
	MinX, MinY, MinZ, MaxX, MaxY, MaxZ float64
	Unhittable                         bool
	RootVehicle                        int32
	EyeY                               float64
}

func MobTarget(id, entityType int32, m *Mob) ArrowTarget {
	minX, minY, minZ, maxX, maxY, maxZ := m.BlastBox()
	return ArrowTarget{
		EntityID: id,
		Type:     entityType,
		MinX:     minX, MinY: minY, MinZ: minZ,
		MaxX: maxX, MaxY: maxY, MaxZ: maxZ,
		EyeY:       m.Y + m.EyeHeight(),
		Unhittable: m.Type == TypeEnderDragon,
	}
}

func (t *ArrowTarget) Box() AABB {
	return AABB{t.MinX, t.MinY, t.MinZ, t.MaxX, t.MaxY, t.MaxZ}
}

func SizedPlayerTarget(id int32, x, y, z, width, height, eye float64, unhittable bool) ArrowTarget {
	hw := width / 2
	return ArrowTarget{
		EntityID: id,
		Type:     protocol.EntityTypePlayer,
		MinX:     x - hw, MinY: y, MinZ: z - hw,
		MaxX: x + hw, MaxY: y + height, MaxZ: z + hw,
		Unhittable: unhittable,
		EyeY:       y + eye,
	}
}

type ArrowEventKind uint8

const (
	ArrowHitTarget ArrowEventKind = iota
	ArrowStuck
	ArrowPickedUp
	ArrowGone
	ArrowTridentReturn
	ArrowEffectFaded
	ArrowDousedCauldron
	ArrowMeltedSnow
	ArrowSnowflake
	ArrowDeflected
	ArrowBubbleSurface
	ArrowSplashed
)

type BlockHit struct {
	X, Y, Z          int32
	Face             int32
	HitX, HitY, HitZ float64
	State            uint16
	Border           bool
	Speed            float64
}

type ArrowEvent struct {
	Kind          ArrowEventKind
	Target        ArrowTarget
	Damage        float64
	X, Y, Z       float64
	VX, VY, VZ    float64
	Collector     int32
	BlockHit      BlockHit
	IgniteTicks   int32
	HitSound      registry.Sound
	Volume, Pitch float32
}

type Arrow struct {
	ID int32
	Place
	VX, VY, VZ float64
	Yaw, Pitch float32

	InGround     bool
	Crit         bool
	ShakeTicks   int
	Life         int
	BaseDamage   float64
	Pickup       ArrowPickup
	OwnerID      int32
	Dead         bool
	Passed       []int32
	HitAllowed   int32
	SparePlayers bool
	SpareIDs     []int32
	NoGravity    bool

	LastState uint16

	Weapon   protocol.ItemStack
	BindLoot func(ctx *rules.EnchContext, target *ArrowTarget)

	PickupStack protocol.ItemStack
	FireTicks   int
	TicksFrozen int
	Effect      ArrowEffect
	GlowTicks   int32

	Trident    bool
	Loyalty    int32
	Channeling int32
	Foil       bool
	NoPhysics  bool

	PierceLevel int32

	HitSound registry.Sound

	Rand *rand.Rand

	RandSrc *ReplaySource

	lastDeflectedBy int32

	dealtDamage      bool
	pierced          []int32
	leftOwner        bool
	leftOwnerChecked bool
	inWater          bool
	ticked           bool
	tickCount        int
	splash           *ArrowEvent
}

func NewArrow(id int32, x, y, z, vx, vy, vz float64, crit bool, baseDamage float64, pickup ArrowPickup, ownerID int32, seed int64) *Arrow {
	yaw, pitch := ArrowAngles(vx, vy, vz)
	rolls := NewRolls(seed)
	return &Arrow{
		ID: id,
		X:  x, Y: y, Z: z,
		VX: vx, VY: vy, VZ: vz,
		Yaw:        yaw,
		Pitch:      pitch,
		Crit:       crit,
		BaseDamage: baseDamage,
		Pickup:     pickup,
		OwnerID:    ownerID,
		LastState:  ArrowNoLastState,
		HitSound:   registry.SoundEntityArrowHit,
		Rand:       rolls.Rand,
		RandSrc:    rolls.Src,
	}
}

func ArrowAngles(vx, vy, vz float64) (yaw, pitch float32) {
	horizontal := math.Hypot(vx, vz)
	return float32(math.Atan2(vx, vz) * 180 / math.Pi),
		float32(math.Atan2(vy, horizontal) * 180 / math.Pi)
}

func ShootVelocity(aimX, aimY, aimZ, power, inaccuracy float64, rng *rand.Rand) (vx, vy, vz float64) {
	length := math.Sqrt(aimX*aimX + aimY*aimY + aimZ*aimZ)
	if length < 1e-9 {
		return 0, 0, 0
	}
	aimX, aimY, aimZ = aimX/length, aimY/length, aimZ/length
	dev := 0.0172275 * inaccuracy
	aimX += dev * (rng.Float64() - rng.Float64())
	aimY += dev * (rng.Float64() - rng.Float64())
	aimZ += dev * (rng.Float64() - rng.Float64())
	return aimX * power, aimY * power, aimZ * power
}

func MobArrowDamage(charge float64, difficulty uint8, rng *rand.Rand) float64 {
	return charge*2 + 0.11*float64(difficulty) + 0.57425*(rng.Float64()-rng.Float64())
}

func boxesTouch(a, b *ArrowTarget) bool {
	return a.MinX <= b.MaxX && a.MaxX >= b.MinX &&
		a.MinY <= b.MaxY && a.MaxY >= b.MinY &&
		a.MinZ <= b.MaxZ && a.MaxZ >= b.MinZ
}

func (a *Arrow) arrowBox() ArrowTarget {
	return ArrowTarget{
		MinX: math.Min(a.X, a.X+a.VX) - ArrowHalfSize - 1,
		MinY: math.Min(a.Y, a.Y+a.VY),
		MinZ: math.Min(a.Z, a.Z+a.VZ) - ArrowHalfSize - 1,
		MaxX: math.Max(a.X, a.X+a.VX) + ArrowHalfSize + 1,
		MaxY: math.Max(a.Y, a.Y+a.VY) + ArrowHeight,
		MaxZ: math.Max(a.Z, a.Z+a.VZ) + ArrowHalfSize + 1,
	}
}

func (a *Arrow) SweptBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	b := a.arrowBox()
	return b.MinX, b.MinY, b.MinZ, b.MaxX, b.MaxY, b.MaxZ
}

func (a *Arrow) Step(w World, owner *ArrowTarget, targets []ArrowTarget) []ArrowEvent {
	a.tickCount = min(a.tickCount+1, 8)
	events := a.step(w, owner, targets)
	if a.splash != nil {
		events = append(events, *a.splash)
		a.splash = nil
	}
	a.ticked = true
	return events
}

func (a *Arrow) step(w World, owner *ArrowTarget, targets []ArrowTarget) []ArrowEvent {
	if a.Dead {
		return nil
	}
	if a.Y < float64(w.MinY())-64 {
		a.Dead = true
		return nil
	}

	if a.Trident {
		if a.Life > tridentStuckDealt && !a.dealtDamage {
			a.dealtDamage = true
		}
		if a.Loyalty > 0 && a.dealtDamage && owner != nil {
			return a.tridentReturnTick(w, owner)
		}
	}

	if a.FireTicks > 0 && (rules.IsWater(w.BlockAt(int32(math.Floor(a.X)), int32(math.Floor(a.Y)), int32(math.Floor(a.Z)))) ||
		rainLandsOn(w, a.X, a.Y, a.Z, ArrowHeight)) {
		a.FireTicks = 0
	}

	if !a.InGround && !a.NoPhysics && a.stuckIn(w) {
		a.VX, a.VY, a.VZ = 0, 0, 0
		a.InGround = true
		a.LastState = a.ownBlockState(w)
		if a.ShakeTicks <= 0 && a.ticked {
			a.ShakeTicks = arrowShakeTicks
		}
	}

	if a.ShakeTicks > 0 {
		a.ShakeTicks--
	}

	if a.InGround {
		if a.LastState != a.ownBlockState(w) && a.shouldFall(w) {
			a.startFalling()
			return nil
		}
		a.Life++
		var faded []ArrowEvent
		if a.Life >= arrowPotionDecay && !a.Effect.IsPlain() {
			a.PickupStack = protocol.ItemStack{}
			a.Effect = ArrowEffect{}
			faded = []ArrowEvent{{Kind: ArrowEffectFaded}}
		}
		douse := a.insideBlocks(w, a.X, a.Y, a.Z, nil)
		if a.Life >= arrowLifeLimit && (!a.Trident || a.Loyalty <= 0 || a.Pickup != PickupAllowed) {
			a.Dead = true
			return append(faded, ArrowEvent{Kind: ArrowGone})
		}
		return append(faded, douse...)
	}

	mx, my, mz := a.VX, a.VY, a.VZ
	if a.inWater {
		inertia := a.waterInertia()
		a.VX *= inertia
		a.VY *= inertia
		a.VZ *= inertia
	}

	a.Yaw = lerpRotation(a.Yaw, arrowTargetYaw(mx, mz))
	a.Pitch = lerpRotation(a.Pitch, arrowTargetPitch(my, mx, mz))

	ownerVehicle := int32(0)
	if owner != nil {
		ownerVehicle = owner.RootVehicle
	}
	if !a.leftOwner && !a.leftOwnerChecked {
		if owner == nil {
			a.leftOwner = true
		} else {
			box := a.arrowBox()
			a.leftOwner = !ownerGroupTouching(&box, owner, ownerVehicle, targets)
		}
		a.leftOwnerChecked = true
	}

	if a.NoPhysics {
		a.SetPos(a.X+mx, a.Y+my, a.Z+mz)
		if !a.inWater {
			a.VX *= arrowAirDrag
			a.VY *= arrowAirDrag
			a.VZ *= arrowAirDrag
		}
		a.touchWater(w)
		a.leftOwnerChecked = false
		return nil
	}
	clip := clipProjectileFlight(w, a.X, a.Y, a.Z, mx, my, mz)
	blockState, blockHit := clip.state, clip.ok
	endX, endY, endZ := clip.end(a.X, a.Y, a.Z, mx, my, mz)

	var hits []ArrowEvent
	sx, sy, sz := a.X, a.Y, a.Z
	for {
		hit, _, hitX, hitY, hitZ := sweepArrowTargets(w, a, targets, ownerVehicle, sx, sy, sz, endX, endY, endZ)
		if hit == nil {
			break
		}
		a.SetPos(hitX, hitY, hitZ)
		hits = a.insideBlocks(w, sx, sy, sz, hits)
		if deflectsProjectile(hit, false) {
			if hit.EntityID != a.lastDeflectedBy {
				reverseDeflection(&a.VX, &a.VY, &a.VZ, &a.Yaw, a.Rand, 1)
				a.lastDeflectedBy = hit.EntityID
				hits = append(hits, ArrowEvent{Kind: ArrowDeflected, Target: *hit, X: hitX, Y: hitY, Z: hitZ})
			}
			a.arrowTickTail(w)
			a.leftOwnerChecked = false
			return hits
		}
		ev := ArrowEvent{
			Kind:   ArrowHitTarget,
			Target: *hit,
			Damage: a.hitDamage(hit),
			X:      hitX, Y: hitY, Z: hitZ,
			VX: a.VX, VY: a.VY, VZ: a.VZ,
			IgniteTicks: a.igniteForTicks(),
			HitSound:    a.HitSound,
		}
		if a.PierceLevel <= 0 {
			return append(hits, ev)
		}
		if int32(len(a.pierced)) >= a.PierceLevel+1 {
			a.Dead = true
			return append(hits, ArrowEvent{Kind: ArrowGone})
		}
		a.pierced = append(a.pierced, hit.EntityID)
		hits = append(hits, ev)
		sx, sy, sz = hitX, hitY, hitZ
	}
	a.SetPos(endX, endY, endZ)
	hits = a.insideBlocks(w, sx, sy, sz, hits)
	if clip.border {
		reverseDeflection(&a.VX, &a.VY, &a.VZ, &a.Yaw, a.Rand, 0.2)
		a.arrowTickTail(w)
		a.leftOwnerChecked = false
		return append(hits, ArrowEvent{Kind: ArrowDeflected, X: a.X, Y: a.Y, Z: a.Z})
	}
	if blockHit {
		hit := BlockHit{
			X: clip.bx, Y: clip.by, Z: clip.bz,
			Face:  clip.face,
			HitX:  endX,
			HitY:  endY,
			HitZ:  endZ,
			State: blockState,
			Speed: math.Sqrt(a.VX*a.VX + a.VY*a.VY + a.VZ*a.VZ),
		}
		a.SetPos(endX-arrowStuckOffset*signum(a.VX), endY-arrowStuckOffset*signum(a.VY), endZ-arrowStuckOffset*signum(a.VZ))
		a.VX, a.VY, a.VZ = 0, 0, 0
		a.InGround = true
		a.LastState = blockState
		a.Crit = false
		a.ShakeTicks = arrowShakeTicks
		a.touchWater(w)
		hitSound := a.HitSound
		a.PierceLevel = 0
		a.HitSound = registry.SoundEntityArrowHit
		a.pierced = nil
		return append(hits, ArrowEvent{Kind: ArrowStuck, X: a.X, Y: a.Y, Z: a.Z, BlockHit: hit, HitSound: hitSound})
	}
	a.arrowTickTail(w)
	a.leftOwnerChecked = false
	return hits
}

func (a *Arrow) insideBlocks(w World, fx, fy, fz float64, events []ArrowEvent) []ArrowEvent {
	if a.Dead || a.NoPhysics {
		return events
	}
	var before []ArrowEvent
	extinguish, fireIgnite, lavaIgnite, lastStep := false, false, false, -1
	freeze, clearFreeze := false, false
	flush := func() {
		applyFreeze(&a.TicksFrozen, freeze, clearFreeze)
		freeze, clearFreeze = false, false
		if fireIgnite {
			fireBlockIgnite(&a.FireTicks)
			fireIgnite = false
		}
		if lavaIgnite {
			a.FireTicks = max(a.FireTicks, fireTicksLava)
			lavaIgnite = false
		}
		for _, ev := range before {
			if a.FireTicks > 0 {
				events = append(events, ev)
			}
		}
		before = before[:0]
		if extinguish {
			a.FireTicks = 0
			extinguish = false
		}
	}
	rel := AABB{-ArrowHalfSize, 0, -ArrowHalfSize, ArrowHalfSize, ArrowHeight, ArrowHalfSize}
	moves := [1]bodyMove{{fx: fx, fy: fy, fz: fz, tx: a.X, ty: a.Y, tz: a.Z}}
	var bubbles []bubbleSpot
	walkInside(w, moves[:], rel, func(x, y, z int32, state uint16, step int, from AABB, dx, dy, dz float64) bool {
		if !a.InGround {
			a.VY, _ = projectileBubblePush(w, x, y, z, state, from, dx, dy, dz, a.VY, false, &bubbles)
		}
		snow, cauldron := registry.BlockOf(state) == registry.BlockPowderSnow, rules.IsLayeredCauldron(state)
		fire := rules.IsFire(state)
		fluid := fluidNone
		if !fire && !snow && !cauldron {
			fluid = sweptFluid(w, x, y, z, state, from, dx, dy, dz)
		}
		lava := fluid == fluidLava
		if !snow && !cauldron && !fire && fluid == fluidNone {
			return true
		}
		if step != lastStep {
			lastStep = step
			flush()
		}
		switch {
		case snow:
			freeze = true
			if a.VX != 0 || a.VZ != 0 {
				events = append(events, ArrowEvent{Kind: ArrowSnowflake, X: a.X, Y: float64(y + 1), Z: a.Z})
			}
			before = append(before, ArrowEvent{Kind: ArrowMeltedSnow, X: float64(x), Y: float64(y), Z: float64(z)})
		case cauldron:
			before = append(before, ArrowEvent{Kind: ArrowDousedCauldron, X: float64(x), Y: float64(y), Z: float64(z)})
		case fire:
			fireIgnite, clearFreeze = true, true
		case lava:
			lavaIgnite, clearFreeze = true, true
		}
		if !fire && !lava {
			extinguish = true
		}
		return true
	})
	flush()
	for _, p := range bubbles {
		events = append(events, ArrowEvent{Kind: ArrowBubbleSurface, X: float64(p.x), Y: float64(p.y), Z: float64(p.z)})
	}
	return events
}

func (a *Arrow) arrowTickTail(w World) {
	if a.FireTicks > 0 {
		a.FireTicks--
	}
	if !a.inWater {
		a.VX *= arrowAirDrag
		a.VY *= arrowAirDrag
		a.VZ *= arrowAirDrag
	}
	if !a.NoGravity {
		a.VY -= arrowGravity
	}
	a.touchWater(w)
}

func (a *Arrow) touchWater(w World) {
	was := a.inWater
	a.inWater, _, _ = BoxInWater(w, a.X, a.Y, a.Z, 2*ArrowHalfSize, ArrowHeight, a.Y)
	if a.inWater && !was && a.ticked {
		volume, pitch := splashSound(a.VX, a.VY, a.VZ, a.Rand)
		a.splash = &ArrowEvent{Kind: ArrowSplashed, X: a.X, Y: a.Y, Z: a.Z, Volume: volume, Pitch: pitch}
	}
}

func (a *Arrow) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return a.X - ArrowHalfSize, a.Y, a.Z - ArrowHalfSize,
		a.X + ArrowHalfSize, a.Y + ArrowHeight, a.Z + ArrowHalfSize
}

func (a *Arrow) EyePosition() (x, y, z float64) {
	return a.X, a.Y + 0.13, a.Z
}

func (a *Arrow) Push(vx, vy, vz float64) {
	a.VX += vx
	a.VY += vy
	a.VZ += vz
}

func (a *Arrow) Bounce(w World) {
	a.VX *= -0.1
	a.VY *= -0.1
	a.VZ *= -0.1
	a.Yaw += 170 + a.Rand.Float32()*20
	if a.PierceLevel <= 0 {
		a.arrowTickTail(w)
	}
}

func (a *Arrow) LeftOwner() bool {
	return a.leftOwner
}

func (a *Arrow) RestoreLeftOwner(left bool) { a.leftOwner = left }

func (a *Arrow) hitDamage(target *ArrowTarget) float64 {
	if a.Trident {
		return tridentHitDamage(a, target)
	}
	base := a.BaseDamage
	if len(a.Weapon.Enchantments) > 0 {
		ctx := &rules.EnchContext{
			DamageType:     rules.DamageTypeArrow,
			Direct:         false,
			Victim:         target.Type,
			DirectAttacker: protocol.EntityTypeArrow,
		}
		a.bindLoot(ctx, target)
		base = rules.EnchantedDamage(a.Weapon, ctx, base)
	}
	velocity := math.Sqrt(a.VX*a.VX + a.VY*a.VY + a.VZ*a.VZ)
	damage := math.Ceil(velocity * base)
	if damage < 0 {
		damage = 0
	}
	if damage > 2.147483647e9 {
		damage = 2.147483647e9
	}
	if a.Crit {
		damage += float64(a.Rand.Intn(int(damage)/2 + 2))
	}
	return damage
}

func (a *Arrow) bindLoot(ctx *rules.EnchContext, target *ArrowTarget) {
	if a.BindLoot != nil {
		a.BindLoot(ctx, target)
	}
}

func (a *Arrow) waterInertia() float64 {
	if a.Trident {
		return tridentWaterInertia
	}
	return arrowWaterInertia
}

func (a *Arrow) igniteForTicks() int32 {
	if a.FireTicks <= 0 {
		return 0
	}
	return 100
}

func (a *Arrow) stuckIn(w World) bool {
	x, y, z := int32(math.Floor(a.X)), int32(math.Floor(a.Y)), int32(math.Floor(a.Z))
	state := w.BlockAt(x, y, z)
	ox, oz := world.CollisionOffset(state, x, z)
	for _, s := range blockBoxes(state) {
		if a.X >= float64(x)+ox+s.MinX && a.X <= float64(x)+ox+s.MaxX &&
			a.Y >= float64(y)+s.MinY && a.Y <= float64(y)+s.MaxY &&
			a.Z >= float64(z)+oz+s.MinZ && a.Z <= float64(z)+oz+s.MaxZ {
			return true
		}
	}
	return false
}

func (a *Arrow) ownBlockState(w World) uint16 {
	return w.BlockAt(int32(math.Floor(a.X)), int32(math.Floor(a.Y)), int32(math.Floor(a.Z)))
}

func (a *Arrow) shouldFall(w World) bool {
	return !overlapsSolid(w, noCtx, a.fallBox())
}

func (a *Arrow) fallBox() AABB {
	return AABB{
		minX: a.X - arrowFallInflate, minY: a.Y - arrowFallInflate, minZ: a.Z - arrowFallInflate,
		maxX: a.X + arrowFallInflate, maxY: a.Y + arrowFallInflate, maxZ: a.Z + arrowFallInflate,
	}
}

func (a *Arrow) startFalling() {
	a.InGround = false
	a.VX *= float64(a.Rand.Float32()) * 0.2
	a.VY *= float64(a.Rand.Float32()) * 0.2
	a.VZ *= float64(a.Rand.Float32()) * 0.2
	a.Life = 0
}

type flightClip struct {
	t          float64
	state      uint16
	bx, by, bz int32
	face       int32
	ok         bool
	border     bool
	x, y, z    float64
}

func (c flightClip) end(x, y, z, dx, dy, dz float64) (float64, float64, float64) {
	if c.border {
		return c.x, c.y, c.z
	}
	if c.ok {
		dx, dy, dz = dx*c.t, dy*c.t, dz*c.t
	}
	return x + dx, y + dy, z + dz
}

type projectileBorder interface {
	borderClamper
	InBorderPoint(x, z float64) bool
}

func clipProjectileFlight(w World, x, y, z, dx, dy, dz float64) flightClip {
	clip := clipArrowFlight(w, x, y, z, dx, dy, dz)
	b, ok := w.(projectileBorder)
	if !ok || !b.InBorderPoint(x, z) {
		return clip
	}
	ex, ey, ez := clip.end(x, y, z, dx, dy, dz)
	if b.InBorderPoint(ex, ez) {
		return clip
	}
	face := projectileBorderFace(ex-x, ey-y, ez-z)
	ex, ez = b.ClampToBorder(ex, ez)
	bx, by, bz := int32(math.Floor(ex)), int32(math.Floor(ey)), int32(math.Floor(ez))
	return flightClip{ok: true, border: true, x: ex, y: ey, z: ez,
		bx: bx, by: by, bz: bz, face: face, state: w.BlockAt(bx, by, bz)}
}

func projectileBorderFace(dx, dy, dz float64) int32 {
	x, y, z := float32(dx), float32(dy), float32(dz)
	face, highest := int32(protocol.FaceNorth), float32(math.SmallestNonzeroFloat32)
	for i, dot := range [...]float32{-y, y, -z, z, -x, x} {
		if dot > highest {
			face, highest = int32(i), dot
		}
	}
	return face
}

func clipArrowFlight(w World, x, y, z, dx, dy, dz float64) flightClip {
	return clipBlockShapes(w, x, y, z, dx, dy, dz, nil)
}

func clipBlockShapes(w World, x, y, z, dx, dy, dz float64, skip *[registry.BlockCount]bool) flightClip {
	var clip flightClip
	if dx == 0 && dy == 0 && dz == 0 {
		return clip
	}
	const epsilon = 1e-7
	cx, cy, cz := int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z))
	tx, ty, tz := int32(math.Floor(x+dx)), int32(math.Floor(y+dy)), int32(math.Floor(z+dz))
	stepX, stepY, stepZ := signOf(dx), signOf(dy), signOf(dz)
	var tMaxX, tMaxY, tMaxZ, tDeltaX, tDeltaY, tDeltaZ float64
	if stepX != 0 {
		boundary := float64(cx)
		if stepX > 0 {
			boundary = float64(cx + 1)
		}
		tMaxX = (boundary - x) / dx
		tDeltaX = math.Abs(1 / dx)
	} else {
		tMaxX = math.Inf(1)
		tDeltaX = math.Inf(1)
	}
	if stepY != 0 {
		boundary := float64(cy)
		if stepY > 0 {
			boundary = float64(cy + 1)
		}
		tMaxY = (boundary - y) / dy
		tDeltaY = math.Abs(1 / dy)
	} else {
		tMaxY = math.Inf(1)
		tDeltaY = math.Inf(1)
	}
	if stepZ != 0 {
		boundary := float64(cz)
		if stepZ > 0 {
			boundary = float64(cz + 1)
		}
		tMaxZ = (boundary - z) / dz
		tDeltaZ = math.Abs(1 / dz)
	} else {
		tMaxZ = math.Inf(1)
		tDeltaZ = math.Inf(1)
	}

	best := math.Inf(1)
	found := false
	askCell := func(cx, cy, cz int32) {
		cell := w.BlockAt(cx, cy, cz)
		if skip != nil && skip[registry.BlockOf(cell)] {
			return
		}
		ox, oz := world.CollisionOffset(cell, cx, cz)
		for _, s := range blockBoxes(cell) {
			if t, face, ok := world.SegmentAABB(x, y, z, dx, dy, dz,
				float64(cx)+ox+s.MinX, float64(cy)+s.MinY, float64(cz)+oz+s.MinZ,
				float64(cx)+ox+s.MaxX, float64(cy)+s.MaxY, float64(cz)+oz+s.MaxZ); ok && t >= -epsilon && t < best {
				best = t
				found = true
				clip.state = cell
				clip.bx, clip.by, clip.bz = cx, cy, cz
				clip.face = face
			}
		}
	}
	askCell(cx, cy, cz)
	for !found && (cx != tx || cy != ty || cz != tz) {
		if tMaxX <= tMaxY && tMaxX <= tMaxZ {
			if tMaxX > 1+epsilon {
				break
			}
			cx += stepX
			tMaxX += tDeltaX
		} else if tMaxY <= tMaxZ {
			if tMaxY > 1+epsilon {
				break
			}
			cy += stepY
			tMaxY += tDeltaY
		} else {
			if tMaxZ > 1+epsilon {
				break
			}
			cz += stepZ
			tMaxZ += tDeltaZ
		}
		askCell(cx, cy, cz)
	}
	if !found {
		return clip
	}
	clip.t = math.Max(0, math.Min(1, best))
	clip.ok = true
	return clip
}

func sweepArrowTargets(w World, a *Arrow, targets []ArrowTarget, ownerVehicle int32, fromX, fromY, fromZ, endX, endY, endZ float64) (*ArrowTarget, float64, float64, float64, float64) {
	if a.Trident && a.dealtDamage {
		return nil, math.Inf(1), 0, 0, 0
	}
	dx, dy, dz := endX-fromX, endY-fromY, endZ-fromZ
	margin := float64(max(0, min(float32(0.3), float32(a.tickCount-2)/20)))
	minX, minY, minZ := math.Min(fromX, endX)-margin, math.Min(fromY, endY)-margin, math.Min(fromZ, endZ)-margin
	maxX, maxY, maxZ := math.Max(fromX, endX)+margin, math.Max(fromY, endY)+margin, math.Max(fromZ, endZ)+margin
	var best *ArrowTarget
	bestT := math.Inf(1)
	var hx, hy, hz float64
	for i := range targets {
		t := &targets[i]
		if t.MaxX < minX || t.MinX > maxX || t.MaxY < minY || t.MinY > maxY || t.MaxZ < minZ || t.MinZ > maxZ {
			continue
		}
		if t.Unhittable {
			continue
		}
		if t.Type == protocol.EntityTypePlayer && (a.SparePlayers || slices.Contains(a.SpareIDs, t.EntityID)) {
			continue
		}
		if ownerExcluded(a.OwnerID, ownerVehicle, a.leftOwner, t) {
			continue
		}
		if slices.Contains(a.pierced, t.EntityID) || slices.Contains(a.Passed, t.EntityID) {
			continue
		}
		tx, okT := arrowTargetEntry(w, t, margin, fromX, fromY, fromZ, dx, dy, dz)
		if !okT || tx >= bestT {
			continue
		}
		best, bestT = t, tx
		hx, hy, hz = fromX+dx*tx, fromY+dy*tx, fromZ+dz*tx
	}
	return best, bestT, hx, hy, hz
}

func arrowTargetEntry(w World, target *ArrowTarget, margin, x, y, z, dx, dy, dz float64) (float64, bool) {
	entry := func(x, y, z, dx, dy, dz, grow float64) (float64, bool) {
		t, _, ok := world.SegmentAABB(x, y, z, dx, dy, dz,
			target.MinX-grow, target.MinY-grow, target.MinZ-grow,
			target.MaxX+grow, target.MaxY+grow, target.MaxZ+grow)
		return t, ok && t > 0 && t < 1
	}
	if t, ok := entry(x, y, z, dx, dy, dz, 0); ok {
		return t, true
	}
	if margin <= 0 {
		return 0, false
	}
	t, ok := entry(x, y, z, dx, dy, dz, margin)
	if !ok {
		return 0, false
	}
	hx, hy, hz := x+dx*t, y+dy*t, z+dz*t
	cx, cy, cz := (target.MinX+target.MaxX)/2-hx, (target.MinY+target.MaxY)/2-hy, (target.MinZ+target.MaxZ)/2-hz
	if clip := clipArrowFlight(w, hx, hy, hz, cx, cy, cz); clip.ok {
		cx, cy, cz = cx*clip.t, cy*clip.t, cz*clip.t
	}
	_, ok = entry(hx, hy, hz, cx, cy, cz, 0)
	return t, ok
}

func ownerExcluded(ownerID, ownerVehicle int32, leftOwner bool, target *ArrowTarget) bool {
	if leftOwner {
		return false
	}
	if ownerID != 0 && target.EntityID == ownerID {
		return true
	}
	return ownerVehicle != 0 && target.RootVehicle == ownerVehicle
}

func ownerGroupTouching(box, owner *ArrowTarget, ownerVehicle int32, targets []ArrowTarget) bool {
	if boxesTouch(box, owner) {
		return true
	}
	if ownerVehicle == 0 {
		return false
	}
	for i := range targets {
		if targets[i].RootVehicle == ownerVehicle && boxesTouch(box, &targets[i]) {
			return true
		}
	}
	return false
}

func signOf(d float64) int32 {
	switch {
	case d > 0:
		return 1
	case d < 0:
		return -1
	}
	return 0
}

func arrowTargetYaw(vx, vz float64) float32 {
	return float32(math.Atan2(vx, vz) * 180 / math.Pi)
}

func arrowTargetPitch(vy, vx, vz float64) float32 {
	return float32(math.Atan2(vy, math.Hypot(vx, vz)) * 180 / math.Pi)
}

func rotateTowardsMovement(yaw, pitch *float32, vx, vy, vz float64) {
	if vx*vx+vy*vy+vz*vz == 0 {
		return
	}
	*yaw = lerpToward(*yaw, float32(math.Atan2(vz, vx)*180/math.Pi)+90)
	*pitch = lerpToward(*pitch, float32(math.Atan2(math.Hypot(vx, vz), vy)*180/math.Pi)-90)
}

func lerpToward(old, target float32) float32 {
	for target-old < -180 {
		old -= 360
	}
	for target-old >= 180 {
		old += 360
	}
	return old + (target-old)*0.2
}

func lerpRotation(current, target float32) float32 {
	delta := float64(target - current)
	delta = math.Mod(delta+540, 360) - 180
	return current + float32(delta*0.2)
}

func (a *Arrow) CanPickUp(creative bool) bool {
	if a.Dead || !a.InGround || a.ShakeTicks > 0 {
		return false
	}
	switch a.Pickup {
	case PickupAllowed:
		return true
	case PickupCreativeOnly:
		return creative
	}
	return false
}

func DragonPartTarget(m *Mob, typ int32, part int) ArrowTarget {
	b := m.DragonPartBox(part)
	return ArrowTarget{EntityID: m.ID + 1 + int32(part), Type: typ, MinX: b.MinX, MinY: b.MinY, MinZ: b.MinZ, MaxX: b.MaxX, MaxY: b.MaxY, MaxZ: b.MaxZ, EyeY: b.MinY + (b.MaxY-b.MinY)*0.85}
}

func MobProjectileTargets(dst []ArrowTarget, m *Mob, typ int32, root int32) []ArrowTarget {
	target := MobTarget(m.ID, typ, m)
	target.RootVehicle = root
	dst = append(dst, target)
	if m.Type == TypeEnderDragon {
		for part := range 8 {
			target = DragonPartTarget(m, typ, part)
			target.RootVehicle = root
			dst = append(dst, target)
		}
	}
	return dst
}
