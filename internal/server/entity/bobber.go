package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	BobberHalfSize = 0.125
	BobberHeight   = 0.25
	BobberTracking = 4
	BobberInterval = 5
)

const (
	bobberGravity         = 0.03
	bobberDrag            = 0.92
	bobberWaterEntryDragX = 0.3
	bobberWaterEntryDragY = 0.2
	bobberWaterEntryDragZ = 0.3
	bobberBobDrift        = 0.9
	bobberBobSpring       = 0.2
	bobberBitingSink      = 0.1
	maxOutOfWaterTime     = 10
	bobberLifeLimit       = 1200
	bobberLuredMin        = 100
	bobberLuredRange      = 501
	bobberHookedMin       = 20
	bobberHookedRange     = 61
	bobberNibbleMin       = 20
	bobberNibbleRange     = 21
	bobberSpringNudge     = 0.1
)

type BobberState uint8

const (
	BobberFlying BobberState = iota
	BobberHookedInEntity
	BobberBobbing
)

type BobberEventKind uint8

const (
	BobberBite BobberEventKind = iota
	BobberParticles
	BobberHitBlock
	BobberSplashed
	BobberHitTarget
)

type BobberEvent struct {
	Kind                      BobberEventKind
	X, Y, Z                   float64
	Particle                  int32
	SpreadX, SpreadY, SpreadZ float32
	Speed                     float32
	Count                     int32
	BlockHit                  BlockHit
	Volume, Pitch             float32
}

type BobberOwner struct {
	Body    ArrowTarget
	Fishing bool
}

type Bobber struct {
	ID int32
	Place
	VX, VY, VZ float64
	Yaw, Pitch float32

	State           BobberState
	HookedID        int32
	Nibble          int
	Biting          bool
	TimeUntilLured  int
	TimeUntilHooked int
	Luck            int
	LureTicks       int

	TickCount int
	OwnerID   int32
	Dead      bool
	OnGround  bool
	OpenWater bool

	fishAngle float32

	Rand *rand.Rand

	water, lava fluidTracker
	wasInWater  bool

	life              int
	outOfWaterTime    int
	leftOwner         bool
	horizontalBlocked bool
	fallDistance      float64
	LandedFall        float64
}

func (b *Bobber) CapFall() { CapFallAccumulation(b.VY, &b.fallDistance) }

func (b *Bobber) FallDistance() float64 { return b.fallDistance }

func (b *Bobber) SetFallDistance(d float64) { b.fallDistance = d }

func NewBobber(id int32, x, eyeY, z, yaw, pitch float64, ownerID int32, seed int64, luck, lureTicks int) *Bobber {
	radYaw := yaw * math.Pi / 180
	rayX, rayZ := -math.Sin(radYaw), math.Cos(radYaw)
	rayY := -math.Tan(pitch * math.Pi / 180)
	if rayY > 5 {
		rayY = 5
	}
	if rayY < -5 {
		rayY = -5
	}
	r := NewDice(seed)
	dist := math.Sqrt(rayX*rayX + rayY*rayY + rayZ*rayZ)
	triangle := 0.0103365 * (r.Float64() - r.Float64())
	vx := rayX * (0.6/dist + 0.5 + triangle)
	triangle = 0.0103365 * (r.Float64() - r.Float64())
	vy := rayY * (0.6/dist + 0.5 + triangle)
	triangle = 0.0103365 * (r.Float64() - r.Float64())
	vz := rayZ * (0.6/dist + 0.5 + triangle)
	bodyYaw, bodyPitch := ArrowAngles(vx, vy, vz)
	return &Bobber{
		ID: id,
		X:  x + rayX*0.3,
		Y:  eyeY,
		Z:  z + rayZ*0.3,
		VX: vx, VY: vy, VZ: vz,
		Yaw:       bodyYaw,
		Pitch:     bodyPitch,
		State:     BobberFlying,
		OwnerID:   ownerID,
		OpenWater: true,
		Rand:      r,
		Luck:      luck,
		LureTicks: lureTicks,
	}
}

func (b *Bobber) Step(w World, owner *BobberOwner, hooked *ArrowTarget, targets []ArrowTarget) []BobberEvent {
	if b.Dead {
		return nil
	}
	if owner == nil || !owner.Fishing {
		b.Dead = true
		return nil
	}

	if b.Y < float64(w.MinY())-64 {
		b.Dead = true
		return nil
	}

	b.TickCount++

	if !b.leftOwner {
		box := b.bobberBox()
		b.leftOwner = !ownerGroupTouching(&box, &owner.Body, owner.Body.RootVehicle, targets)
	}

	vx, vy, vz := b.VX, b.VY, b.VZ
	b.bobberFluidPush(w)
	var splash []BobberEvent
	if touching := b.water.height > 0; touching != b.wasInWater {
		b.wasInWater = touching
		if touching && b.TickCount > 1 {
			volume, pitch := splashSound(vx, vy, vz, b.Rand)
			splash = []BobberEvent{{Kind: BobberSplashed, X: b.X, Y: b.Y, Z: b.Z, Volume: volume, Pitch: pitch}}
		}
	}

	if b.OnGround {
		b.life++
		if b.life >= bobberLifeLimit {
			b.Dead = true
			return splash
		}
	} else {
		b.life = 0
	}

	bx, by, bz := int32(math.Floor(b.X)), int32(math.Floor(b.Y)), int32(math.Floor(b.Z))
	cell := fluidCellOf(w.BlockAt(bx, by, bz))
	liquidHeight := 0.0
	if cell.kind == fluidWater {
		liquidHeight = fluidHeightAt(w, bx, by, bz, cell)
	}
	inWater := liquidHeight > 0
	if inWater {
		b.fallDistance = 0
	}

	events := splash
	switch b.State {
	case BobberHookedInEntity:
		if body := hooked; body != nil && body.EntityID == b.HookedID && !body.Unhittable {
			b.SetPos((body.MinX+body.MaxX)/2, body.MinY+0.8*(body.MaxY-body.MinY), (body.MinZ+body.MaxZ)/2)
			return splash
		}
		b.HookedID = 0
		b.State = BobberFlying
		return splash
	case BobberFlying:
		if b.HookedID != 0 {
			b.VX, b.VY, b.VZ = 0, 0, 0
			b.State = BobberHookedInEntity
			return splash
		}
		if inWater {
			b.VX *= bobberWaterEntryDragX
			b.VY *= bobberWaterEntryDragY
			b.VZ *= bobberWaterEntryDragZ
			b.State = BobberBobbing
			return splash
		}
		if hit, ok := b.sweepFlight(w, owner.Body.RootVehicle, targets); ok {
			events = append(events, hit)
		}
	default:
		force := b.Y + b.VY - float64(by) - liquidHeight
		if math.Abs(force) < 0.01 {
			force += signum(force) * bobberSpringNudge
		}
		b.VX *= bobberBobDrift
		b.VZ *= bobberBobDrift
		b.VY -= force * b.Rand.Float64() * bobberBobSpring
		if b.Nibble > 0 || b.TimeUntilHooked > 0 {
			b.OpenWater = b.OpenWater && b.outOfWaterTime < maxOutOfWaterTime &&
				b.openWaterAt(w, bx, by, bz)
		} else {
			b.OpenWater = true
		}
		if inWater {
			b.outOfWaterTime = max(0, b.outOfWaterTime-1)
			if b.Biting {
				b.VY -= bobberBitingSink * b.Rand.Float64() * b.Rand.Float64()
			}
			events = append(events, b.catchingFish(w, bx, by, bz)...)
		} else {
			b.outOfWaterTime = min(maxOutOfWaterTime, b.outOfWaterTime+1)
		}
	}

	if cell.kind != fluidWater && !b.OnGround && b.HookedID == 0 {
		b.VY -= bobberGravity
	}

	b.move(w)

	b.Yaw = lerpRotation(b.Yaw, arrowTargetYaw(b.VX, b.VZ))
	b.Pitch = lerpRotation(b.Pitch, arrowTargetPitch(b.VY, b.VX, b.VZ))

	if b.State == BobberFlying && (b.OnGround || b.horizontalBlocked) {
		b.VX, b.VY, b.VZ = 0, 0, 0
	}
	b.VX *= bobberDrag
	b.VY *= bobberDrag
	b.VZ *= bobberDrag
	return events
}

func (b *Bobber) sweepFlight(w World, ownerVehicle int32, targets []ArrowTarget) (BobberEvent, bool) {
	if b.VX == 0 && b.VY == 0 && b.VZ == 0 {
		return BobberEvent{}, false
	}
	clip := clipProjectileFlight(w, b.X, b.Y, b.Z, b.VX, b.VY, b.VZ)
	blockHit := clip.ok
	endX, endY, endZ := clip.end(b.X, b.Y, b.Z, b.VX, b.VY, b.VZ)
	margin := thrownHitMargin(b.TickCount)
	box := b.MoveBox()
	dx, dy, dz := endX-b.X, endY-b.Y, endZ-b.Z
	var nearest *ArrowTarget
	nearestT := math.Inf(1)
	for i := range targets {
		target := &targets[i]
		if target.Unhittable || !box.Crosses(target.Box()) {
			continue
		}
		if ownerExcluded(b.OwnerID, ownerVehicle, b.leftOwner, target) {
			continue
		}
		enter, _, ok := world.SegmentAABB(b.X, b.Y, b.Z, dx, dy, dz,
			target.MinX-margin, target.MinY-margin, target.MinZ-margin,
			target.MaxX+margin, target.MaxY+margin, target.MaxZ+margin)
		if !ok || enter <= 0 || enter >= nearestT {
			continue
		}
		nearest, nearestT = target, enter
	}
	if nearest != nil {
		b.HookedID = nearest.EntityID
		return BobberEvent{Kind: BobberHitTarget, X: b.X + dx*nearestT, Y: b.Y + dy*nearestT, Z: b.Z + dz*nearestT}, true
	}
	if !blockHit {
		return BobberEvent{}, false
	}
	if clip.border {
		reverseDeflection(&b.VX, &b.VY, &b.VZ, &b.Yaw, b.Rand, 0.2)
		return BobberEvent{}, false
	}
	return BobberEvent{Kind: BobberHitBlock, BlockHit: BlockHit{X: clip.bx, Y: clip.by, Z: clip.bz, Face: clip.face,
		HitX: endX, HitY: endY, HitZ: endZ, State: clip.state}}, true
}

func (b *Bobber) catchingFish(w World, bx, by, bz int32) []BobberEvent {
	fishingSpeed := 1
	if b.Rand.Float64() < 0.25 && w.RainingAt(bx, by+1, bz) {
		fishingSpeed++
	}
	if b.Rand.Float64() < 0.5 && !canSeeSkyAt(w, bx, by+1, bz) {
		fishingSpeed--
	}
	var events []BobberEvent
	switch {
	case b.Nibble > 0:
		b.Nibble--
		if b.Nibble <= 0 {
			b.TimeUntilLured, b.TimeUntilHooked = 0, 0
			b.Biting = false
		}
	case b.TimeUntilHooked > 0:
		b.TimeUntilHooked -= fishingSpeed
		if b.TimeUntilHooked > 0 {
			events = append(events, b.approachWake(w, by)...)
		} else {
			b.Nibble = bobberNibbleMin + b.Rand.Intn(bobberNibbleRange)
			b.Biting = true
			b.VY = -0.4 * (0.6 + b.Rand.Float64()*0.4)
			events = append(events, BobberEvent{Kind: BobberBite, X: b.X, Y: b.Y, Z: b.Z})
			y := b.Y + 0.5
			width := float32(BobberHalfSize * 2)
			count := int32(1 + BobberHalfSize*2*20)
			events = append(events,
				BobberEvent{Kind: BobberParticles, Particle: protocol.ParticleBubble,
					X: b.X, Y: y, Z: b.Z, SpreadX: width, SpreadZ: width, Speed: 0.2, Count: count},
				BobberEvent{Kind: BobberParticles, Particle: protocol.ParticleFishing,
					X: b.X, Y: y, Z: b.Z, SpreadX: width, SpreadZ: width, Speed: 0.2, Count: count})
		}
	case b.TimeUntilLured > 0:
		b.TimeUntilLured -= fishingSpeed
		if ev, ok := b.lureTease(w, by); ok {
			events = append(events, ev)
		}
		if b.TimeUntilLured <= 0 {
			b.fishAngle = float32(b.Rand.Float64() * 360)
			b.TimeUntilHooked = bobberHookedMin + b.Rand.Intn(bobberHookedRange)
		}
	default:
		b.TimeUntilLured = bobberLuredMin + b.Rand.Intn(bobberLuredRange) - b.LureTicks
	}
	return events
}

func (b *Bobber) approachWake(w World, by int32) []BobberEvent {
	b.fishAngle += float32(9.188 * (b.Rand.Float64() - b.Rand.Float64()))
	angle := float64(b.fishAngle) * math.Pi / 180
	sin, cos := math.Sincos(angle)
	fishX := b.X + sin*float64(b.TimeUntilHooked)*0.1
	fishY := float64(by) + 1.0
	fishZ := b.Z + cos*float64(b.TimeUntilHooked)*0.1
	if !bobberWaterAt(w, fishX, fishY-1, fishZ) {
		return nil
	}
	var events []BobberEvent
	if b.Rand.Float64() < 0.15 {
		events = append(events, BobberEvent{Kind: BobberParticles, Particle: protocol.ParticleBubble,
			X: fishX, Y: fishY - 0.1, Z: fishZ,
			SpreadX: float32(sin), SpreadY: 0.1, SpreadZ: float32(cos), Count: 1})
	}
	px, pz := sin*0.04, cos*0.04
	return append(events,
		BobberEvent{Kind: BobberParticles, Particle: protocol.ParticleFishing,
			X: fishX, Y: fishY, Z: fishZ, SpreadX: float32(pz), SpreadY: 0.01, SpreadZ: float32(-px), Speed: 1.0},
		BobberEvent{Kind: BobberParticles, Particle: protocol.ParticleFishing,
			X: fishX, Y: fishY, Z: fishZ, SpreadX: float32(-pz), SpreadY: 0.01, SpreadZ: float32(px), Speed: 1.0})
}

func (b *Bobber) lureTease(w World, by int32) (BobberEvent, bool) {
	tease := 0.15
	switch t := b.TimeUntilLured; {
	case t < 20:
		tease += float64(20-t) * 0.05
	case t < 40:
		tease += float64(40-t) * 0.02
	case t < 60:
		tease += float64(60-t) * 0.01
	}
	if b.Rand.Float64() >= tease {
		return BobberEvent{}, false
	}
	angle := b.Rand.Float64() * 360 * math.Pi / 180
	dist := 25 + b.Rand.Float64()*35
	fishX := b.X + math.Sin(angle)*dist*0.1
	fishY := float64(by) + 1.0
	fishZ := b.Z + math.Cos(angle)*dist*0.1
	if !bobberWaterAt(w, fishX, fishY-1, fishZ) {
		return BobberEvent{}, false
	}
	return BobberEvent{Kind: BobberParticles, Particle: protocol.ParticleSplash,
		X: fishX, Y: fishY, Z: fishZ, SpreadX: 0.1, SpreadZ: 0.1,
		Count: int32(2 + b.Rand.Intn(2))}, true
}

func bobberWaterAt(w World, x, y, z float64) bool {
	return registry.BlockOf(w.BlockAt(
		int32(math.Floor(x)), int32(math.Floor(y)), int32(math.Floor(z)))) == registry.BlockWater
}

func (b *Bobber) openWaterAt(w World, bx, by, bz int32) bool {
	aboveWater := false
	for i := range int32(4) {
		layer := openWaterLayer(w, bx-2, by-1+i, bz-2, bx+2, bz+2)
		switch layer {
		case openWaterInvalid:
			return false
		case openWaterInside:
			if aboveWater {
				return false
			}
			aboveWater = false
		case openWaterAbove:
			if i == 0 {
				return false
			}
			aboveWater = true
		}
	}
	return true
}

type openWaterKind uint8

const (
	openWaterAbove openWaterKind = iota
	openWaterInside
	openWaterInvalid
)

func openWaterLayer(w World, x0, y, z0, x1, z1 int32) openWaterKind {
	kind := openWaterKind(255)
	for x := x0; x <= x1; x++ {
		for z := z0; z <= z1; z++ {
			state := w.BlockAt(x, y, z)
			block := registry.BlockOf(state)
			cell := fluidCellOf(state)
			var each openWaterKind
			switch {
			case world.IsAirState(state) || block == registry.BlockLilyPad:
				each = openWaterAbove
			case cell.kind == fluidWater && cell.level == 0 && len(blockBoxes(state)) == 0:
				each = openWaterInside
			default:
				each = openWaterInvalid
			}
			if kind == 255 {
				kind = each
			} else if kind != each {
				return openWaterInvalid
			}
		}
	}
	if kind == 255 {
		return openWaterInvalid
	}
	return kind
}

func (b *Bobber) bobberFluidPush(w World) {
	box := b.bobberCollisionBox()
	updateFluid(w, box, b.X, b.Y+BobberHeight*0.8, b.Z, true, &b.water, &b.lava)
	if b.water.height > 0 {
		if dx, dy, dz, any := b.water.currentImpulse(waterCurrent, b.VX, b.VZ); any {
			b.VX += dx
			b.VY += dy
			b.VZ += dz
		}
	}
	if b.lava.height > 0 {
		scale := lavaCurrent
		if w.FastLava() {
			scale = fastLavaCurrent
		}
		if dx, dy, dz, any := b.lava.currentImpulse(scale, b.VX, b.VZ); any {
			b.VX += dx
			b.VY += dy
			b.VZ += dz
		}
	}
}

func (b *Bobber) bobberCollisionBox() AABB {
	return AABB{
		minX: b.X - BobberHalfSize, minY: b.Y, minZ: b.Z - BobberHalfSize,
		maxX: b.X + BobberHalfSize, maxY: b.Y + BobberHeight, maxZ: b.Z + BobberHalfSize,
	}
}

func (b *Bobber) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return b.bobberCollisionBox().Corners()
}

func (b *Bobber) bobberBox() ArrowTarget {
	box := b.MoveBox()
	return ArrowTarget{MinX: box.minX, MinY: box.minY, MinZ: box.minZ, MaxX: box.maxX, MaxY: box.maxY, MaxZ: box.maxZ}
}

func (b *Bobber) MoveBox() AABB {
	return projectileMoveBox(b.bobberCollisionBox(), b.VX, b.VY, b.VZ)
}

func projectileMoveBox(box AABB, vx, vy, vz float64) AABB {
	const margin = 1.0
	return AABB{
		box.minX + min(0, vx) - margin, box.minY + min(0, vy) - margin, box.minZ + min(0, vz) - margin,
		box.maxX + max(0, vx) + margin, box.maxY + max(0, vy) + margin, box.maxZ + max(0, vz) + margin,
	}
}

// TargetSearchBox also covers the current impulses applied before the sweep.
func (b *Bobber) TargetSearchBox() AABB {
	const currentMargin = waterCurrent + max(fastLavaCurrent, currentStartPush)
	return b.MoveBox().Inflate(currentMargin)
}

func (b *Bobber) NeedsCollisionTargets() bool {
	return !b.leftOwner || b.State == BobberFlying && b.HookedID == 0
}

func (b *Bobber) move(w World) {
	oldY := b.Y
	box := b.bobberCollisionBox()
	box, _, yBlocked := clipMove(w, fallCtx(b.fallDistance), box, axisY, b.VY)
	b.OnGround = b.VY < 0 && yBlocked
	box, _, bx, bz := collideHorizontal(w, fallCtx(b.fallDistance), box, b.VX, b.VZ)
	b.horizontalBlocked = bx || bz
	x, z := box.centerXZ()
	b.SetPos(x, box.minY, z)
	b.LandedFall = bankFall(&b.fallDistance, oldY, b.Y, b.OnGround)
}

func signum(f float64) float64 {
	switch {
	case f > 0:
		return 1
	case f < 0:
		return -1
	}
	return 0
}
