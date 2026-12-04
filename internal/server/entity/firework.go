package entity

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/internal/server/world"
)

const (
	fireworkRise        = 0.04
	fireworkSideAccel   = 1.15
	fireworkSideHold    = 1.0
	fireworkSpawnRise   = 0.05
	fireworkSpawnSpread = 0.002297
	fireworkLifeBase    = 10
	fireworkLifeRollOne = 6
	fireworkLifeRollTwo = 7
	FireworkHalfWidth   = 0.125
	FireworkHeight      = 0.25
	FireworkPlaceOffset = 0.15
)

type FireworkCarrier struct {
	X, Y, Z    float64
	VX, VY, VZ float64
	Yaw        float32
}

type FireworkEventKind uint8

const (
	FireworkBurst FireworkEventKind = iota
	FireworkHitBlock
	FireworkSplashed
	FireworkExtinguished
	// FireworkHitTarget reports a body collision before the burst.
	FireworkHitTarget
	FireworkDeflected
)

type FireworkEvent struct {
	Kind          FireworkEventKind
	X, Y, Z       float64
	BlockHit      BlockHit
	Target        ArrowTarget
	Volume, Pitch float32
}

type Firework struct {
	waterEntry

	ID int32
	Place
	VX, VY, VZ float64
	Yaw, Pitch float32

	Life     int
	Lifetime int

	FireTicks   int
	fizzled     bool
	TicksFrozen int

	OwnerID    int32
	AttachedTo int32
	Explosions int
	Dead       bool

	ShotAtAngle bool

	hitWall bool

	stuck stuckFactor

	leftOwner bool

	lastDeflectedBy int32
}

func NewFirework(id int32, x, y, z float64, ownerID, flight, explosions, attached int32, seed int64) *Firework {
	rng := NewDice(seed)
	return &Firework{
		rng: rng,
		ID:  id,
		X:   x, Y: y, Z: z,
		VX:         fireworkSpawnSpread * (rng.Float64() - rng.Float64()),
		VY:         fireworkSpawnRise,
		VZ:         fireworkSpawnSpread * (rng.Float64() - rng.Float64()),
		Lifetime:   FireworkLifetime(flight, rng.Intn),
		OwnerID:    ownerID,
		AttachedTo: attached,
		Explosions: int(explosions),
	}
}

func FireworkLifetime(flight int32, intn func(int) int) int {
	return fireworkLifeBase*(int(flight)+1) + intn(fireworkLifeRollOne) + intn(fireworkLifeRollTwo)
}

func (f *Firework) LeftOwner() bool { return f.leftOwner }

func (f *Firework) Restore(life, lifetime int, shotAtAngle, leftOwner bool) {
	f.Life = life
	f.Lifetime = lifetime
	f.ShotAtAngle = shotAtAngle
	f.leftOwner = leftOwner
}

func (f *Firework) Step(w World, owner *ArrowTarget, carrier *FireworkCarrier, targets []ArrowTarget) []FireworkEvent {
	if f.Dead {
		return nil
	}
	splash := f.waterEntry.step(w, f.Box(), f.VX, f.VY, f.VZ)
	if f.FireTicks > 0 {
		f.FireTicks--
	}
	events := f.step(w, owner, carrier, targets)
	if f.fizzled {
		f.fizzled = false
		events = append(events, FireworkEvent{Kind: FireworkExtinguished, X: f.X, Y: f.Y, Z: f.Z})
	}
	if splash != nil {
		events = append([]FireworkEvent{{Kind: FireworkSplashed, X: splash.X, Y: splash.Y, Z: splash.Z,
			Volume: splash.Volume, Pitch: splash.Pitch}}, events...)
	}
	return events
}

func (f *Firework) step(w World, owner *ArrowTarget, carrier *FireworkCarrier, targets []ArrowTarget) []FireworkEvent {
	if f.Y < float64(w.MinY())-64 {
		f.Dead = true
		return nil
	}

	if !f.leftOwner {
		if owner == nil {
			f.leftOwner = true
		} else {
			box := f.ownerBox()
			f.leftOwner = !ownerGroupTouching(&box, owner, owner.RootVehicle, targets)
		}
	}

	x, y, z, vx, vy, vz := f.flight(carrier)
	if carrier != nil {
		f.SetPos(x, y, z)
	}
	f.VX, f.VY, f.VZ = vx, vy, vz

	if carrier != nil || f.AttachedTo == 0 {
		clip := clipProjectileFlight(w, f.X, f.Y, f.Z, f.VX, f.VY, f.VZ)
		blockHit := clip.ok
		fromX, fromY, fromZ := f.X, f.Y, f.Z
		toX, toY, toZ := clip.end(f.X, f.Y, f.Z, f.VX, f.VY, f.VZ)
		var hit BlockHit
		if blockHit {
			hit = BlockHit{X: clip.bx, Y: clip.by, Z: clip.bz, Face: clip.face,
				HitX: toX, HitY: toY, HitZ: toZ, State: clip.state, Border: clip.border}
		}
		if f.AttachedTo == 0 {
			f.move(w)
			f.insideBlocks(w, bodyMove{fx: fromX, fy: fromY, fz: fromZ, tx: f.X, ty: f.Y, tz: f.Z})
		}
		if hit, ok := sweepFireworkTargets(f, targets, owner, thrownHitMargin(f.Life+1), fromX, fromY, fromZ, toX, toY, toZ); ok {
			if deflectsProjectile(&hit.Target, false) {
				var events []FireworkEvent
				if hit.Target.EntityID != f.lastDeflectedBy {
					f.lastDeflectedBy = hit.Target.EntityID
					if f.rng == nil {
						f.rng = rand.New(rand.NewSource(rand.Int63()))
					}
					reverseDeflection(&f.VX, &f.VY, &f.VZ, &f.Yaw, f.rng, 1)
					events = append(events, FireworkEvent{Kind: FireworkDeflected, Target: hit.Target, X: hit.X, Y: hit.Y, Z: hit.Z})
				}
				return append(events, f.endTick()...)
			}
			f.Dead = true
			return []FireworkEvent{hit, {Kind: FireworkBurst, X: f.X, Y: f.Y, Z: f.Z}}
		}
		if blockHit {
			events := []FireworkEvent{{Kind: FireworkHitBlock, BlockHit: hit}}
			if f.Explosions > 0 {
				f.Dead = true
				events = append(events, FireworkEvent{Kind: FireworkBurst, X: f.X, Y: f.Y, Z: f.Z})
				return events
			}
			if tail := f.endTick(); tail != nil {
				return append(events, tail...)
			}
			return events
		}
	}

	return f.endTick()
}

func (f *Firework) endTick() []FireworkEvent {
	f.Yaw = lerpRotation(f.Yaw, arrowTargetYaw(f.VX, f.VZ))
	f.Pitch = lerpRotation(f.Pitch, arrowTargetPitch(f.VY, f.VX, f.VZ))

	f.Life++
	if f.Life > f.Lifetime {
		f.Dead = true
		return []FireworkEvent{{Kind: FireworkBurst, X: f.X, Y: f.Y, Z: f.Z}}
	}
	return nil
}

func (f *Firework) move(w World) {
	f.hitWall = false
	dx, dy, dz, _ := f.stuck.scale(f.VX, f.VY, f.VZ)
	defer func() {
		f.stuck = stuckIn(w, f.Box(), f.X, f.Y, f.Z, false, false, false, false)
	}()
	if dx == 0 && dy == 0 && dz == 0 {
		return
	}
	box := f.Box()
	cells := gatherMoveCells(w, box, dx, dy, dz, 0)
	defer cells.release()
	walls := borderWalls(w, box, dx, dz)
	if cells.scratch != nil && len(cells.cells) == 0 && len(walls) == 0 {
		if _, hasBodies := w.(BodyWorld); !hasBodies {
			f.SetPos(f.X+dx, f.Y+dy, f.Z+dz)
			return
		}
	}
	ctx := collideCtx{moveCells: &cells, borders: true, walls: walls}
	box, _, _ = clipMove(w, ctx, box, axisY, dy)
	box, _, blockedX, blockedZ := collideHorizontal(w, ctx, box, dx, dz)
	x, z := box.centerXZ()
	f.SetPos(x, box.minY, z)
	f.hitWall = blockedX || blockedZ
}

func sweepFireworkTargets(f *Firework, targets []ArrowTarget, owner *ArrowTarget, margin, fromX, fromY, fromZ, toX, toY, toZ float64) (FireworkEvent, bool) {
	dx, dy, dz := toX-fromX, toY-fromY, toZ-fromZ
	ownerVehicle := int32(0)
	if owner != nil {
		ownerVehicle = owner.RootVehicle
	}
	bestT := math.Inf(1)
	var best *ArrowTarget
	for i := range targets {
		target := &targets[i]
		if target.Unhittable {
			continue
		}
		if ownerExcluded(f.OwnerID, ownerVehicle, f.leftOwner, target) {
			continue
		}
		minX, minY, minZ := target.MinX-margin, target.MinY-margin, target.MinZ-margin
		maxX, maxY, maxZ := target.MaxX+margin, target.MaxY+margin, target.MaxZ+margin
		if pointWithin(fromX, fromY, fromZ, minX, minY, minZ, maxX, maxY, maxZ) {
			continue
		}
		if enter, _, ok := world.SegmentAABB(fromX, fromY, fromZ, dx, dy, dz,
			minX, minY, minZ, maxX, maxY, maxZ); ok && enter > 0 && enter < bestT {
			best, bestT = target, enter
		}
	}
	if best == nil {
		return FireworkEvent{}, false
	}
	return FireworkEvent{Kind: FireworkHitTarget, Target: *best, X: fromX + dx*bestT, Y: fromY + dy*bestT, Z: fromZ + dz*bestT}, true
}

func (f *Firework) flight(carrier *FireworkCarrier) (x, y, z, vx, vy, vz float64) {
	if carrier != nil {
		hx, _, hz := lookVector(carrier.Yaw+80, 0)
		return carrier.X + hx*0.5, carrier.Y, carrier.Z + hz*0.5, carrier.VX, carrier.VY, carrier.VZ
	}
	vx, vy, vz = f.VX, f.VY, f.VZ
	if f.AttachedTo == 0 && !f.ShotAtAngle {
		accel := fireworkSideAccel
		if f.hitWall {
			accel = fireworkSideHold
		}
		vx, vy, vz = vx*accel, vy+fireworkRise, vz*accel
	}
	return f.X, f.Y, f.Z, vx, vy, vz
}

func (f *Firework) MoveBox(carrier *FireworkCarrier) AABB {
	box := fireworkMoveBox(f.flight(carrier))
	if !f.leftOwner && f.OwnerID != 0 && f.OwnerID != f.AttachedTo {
		old := fireworkMoveBox(f.X, f.Y, f.Z, f.VX, f.VY, f.VZ)
		box = AABB{
			min(box.minX, old.minX), min(box.minY, old.minY), min(box.minZ, old.minZ),
			max(box.maxX, old.maxX), max(box.maxY, old.maxY), max(box.maxZ, old.maxZ),
		}
	}
	return box
}

func fireworkMoveBox(x, y, z, vx, vy, vz float64) AABB {
	const margin = 1.0
	const grow = FireworkHalfWidth + margin
	return AABB{
		min(x, x+vx) - grow, min(y, y+vy) - margin, min(z, z+vz) - grow,
		max(x, x+vx) + grow, max(y, y+vy) + FireworkHeight + margin, max(z, z+vz) + grow,
	}
}

func (f *Firework) ownerBox() ArrowTarget {
	b := fireworkMoveBox(f.X, f.Y, f.Z, f.VX, f.VY, f.VZ)
	return ArrowTarget{MinX: b.minX, MinY: b.minY, MinZ: b.minZ, MaxX: b.maxX, MaxY: b.maxY, MaxZ: b.maxZ}
}

func pointWithin(x, y, z, minX, minY, minZ, maxX, maxY, maxZ float64) bool {
	return x > minX && x < maxX && y > minY && y < maxY && z > minZ && z < maxZ
}

func (f *Firework) Box() AABB {
	return AABB{f.X - FireworkHalfWidth, f.Y, f.Z - FireworkHalfWidth,
		f.X + FireworkHalfWidth, f.Y + FireworkHeight, f.Z + FireworkHalfWidth}
}

func (f *Firework) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	b := f.Box()
	return b.Corners()
}

func (f *Firework) EyePosition() (x, y, z float64) {
	return f.X, f.Y + float64(float32(FireworkHeight)*0.85), f.Z
}

func (f *Firework) Push(vx, vy, vz float64) {
	f.VX += vx
	f.VY += vy
	f.VZ += vz
}

func (f *Firework) insideBlocks(w World, move bodyMove) {
	rel := AABB{-FireworkHalfWidth, 0, -FireworkHalfWidth, FireworkHalfWidth, FireworkHeight, FireworkHalfWidth}
	snow, lava := false, false
	var burn burnEffects
	wasOnFire := f.FireTicks > 0
	walkInside(w, []bodyMove{move}, rel, func(x, y, z int32, state uint16, step int, from AABB, dx, dy, dz float64) bool {
		isSnow, fire := rules.IsPowderSnow(state), rules.IsFire(state)
		snow = snow || isSnow
		fluid := fluidNone
		if !isSnow && !fire {
			fluid = sweptFluid(w, x, y, z, state, from, dx, dy, dz)
		}
		lava = lava || fluid == fluidLava
		burn.note(step, &f.FireTicks, fire, fluid == fluidLava, fluid == fluidWater)
		return true
	})
	applyFreeze(&f.TicksFrozen, snow, lava)
	burn.flush(&f.FireTicks)
	if rainLandsOn(w, f.X, f.Y, f.Z, FireworkHeight) {
		f.FireTicks = 0
	}
	if wasOnFire && f.FireTicks <= 0 {
		f.fizzled = true
	}
}
