package entity

import (
	"math"
	"math/rand"
)

const (
	tntGravity        = 0.04
	tntAirDrag        = 0.98
	tntGroundDrag     = 0.7
	tntGroundBounce   = -0.5
	TNTDefaultFuse    = 80
	TNTExplosionPower = 4.0
	TNTHalfWidth      = 0.49
	TNTHeight         = 0.98
	tntBlastYShare    = 0.0625
	tntEyeHeight      = 0.15
)

func TNTNudgeVelocity(rng *rand.Rand) (vx, vy, vz float64) {
	const twoPi = 6.2831854820251465
	angle := rng.Float64() * twoPi
	return -math.Sin(angle) * 0.02, 0.20000000298023224, -math.Cos(angle) * 0.02
}

type TNTEventKind uint8

const (
	TntExploded TNTEventKind = iota
	TntSteppedOnRedstoneOre
	TntSlid
)

type TNTEvent struct {
	Kind    TNTEventKind
	X, Y, Z float64
	Radius  float64
}

type TNT struct {
	ID int32
	Place
	VX, VY, VZ   float64
	OnGround     bool
	bounced      bool
	stuck        stuckFactor
	fallDistance float64
	LandedFall   float64

	TicksFrozen int

	FireTicks int

	Fuse       int
	Power      float32
	BlockState uint16
	OwnerID    int32
	Dead       bool
	NoGravity  bool
	Silent     bool

	water, lava fluidTracker
}

func NewTNT(id int32, x, y, z, vx, vy, vz float64, fuse int, blockState uint16, ownerID int32) *TNT {
	return &TNT{
		ID: id,
		X:  x, Y: y, Z: z,
		VX: vx, VY: vy, VZ: vz,
		Fuse:       fuse,
		Power:      TNTExplosionPower,
		BlockState: blockState,
		OwnerID:    ownerID,
	}
}

func (t *TNT) Step(w World) []TNTEvent {
	if t.Dead {
		return nil
	}

	if !t.NoGravity {
		t.VY -= tntGravity
	}
	fx, fy, fz, ax, az := t.X, t.Y, t.Z, t.VX, t.VZ
	t.OnGround = t.move(w)
	freezeInside(w, bodyMove{fx: fx, fy: fy, fz: fz, tx: t.X, ty: t.Y, tz: t.Z},
		AABB{-TNTHalfWidth, 0, -TNTHalfWidth, TNTHalfWidth, TNTHeight, TNTHalfWidth}, &t.TicksFrozen)
	var events []TNTEvent
	if t.OnGround {
		slimeStep(w, t.X, t.Y, t.Z, TNTHalfWidth, t.VY, &t.VX, &t.VZ)
		if x, y, z, ok := unlitOreUnder(w, t.X, t.Y, t.Z, TNTHalfWidth); ok {
			events = append(events, TNTEvent{Kind: TntSteppedOnRedstoneOre, X: float64(x), Y: float64(y), Z: float64(z)})
		}
	}
	var spots []bubbleSpot
	walkInside(w, []bodyMove{{fx, fy, fz, t.X, t.Y, t.Z, ax, az, true}}, AABB{-TNTHalfWidth, 0, -TNTHalfWidth, TNTHalfWidth, TNTHeight, TNTHalfWidth},
		func(x, y, z int32, state uint16, _ int, from AABB, dx, dy, dz float64) bool {
			t.VY, _ = projectileBubblePush(w, x, y, z, state, from, dx, dy, dz, t.VY, true, &spots)
			if honeySlideCell(state, x, y, z, t.X, t.Y, t.Z, 2*TNTHalfWidth, t.OnGround, &t.VX, &t.VY, &t.VZ, &t.fallDistance) {
				events = append(events, TNTEvent{Kind: TntSlid})
			}
			return true
		})
	t.VX *= tntAirDrag
	t.VY *= tntAirDrag
	t.VZ *= tntAirDrag
	if t.OnGround {
		t.VX *= tntGroundDrag
		t.VY *= tntGroundBounce
		t.VZ *= tntGroundDrag
	}

	events = t.burnFuse(events)
	if !t.Dead {
		t.pushByFluids(w)
	}
	return events
}

func (t *TNT) RideTick() []TNTEvent {
	t.VX, t.VY, t.VZ = 0, 0, 0
	t.OnGround = false
	t.LandedFall = 0
	return t.burnFuse(nil)
}

func (t *TNT) burnFuse(events []TNTEvent) []TNTEvent {
	t.Fuse--
	if t.Fuse <= 0 {
		t.Dead = true
		return append(events, TNTEvent{
			Kind:   TntExploded,
			X:      t.X,
			Y:      t.Y + TNTHeight*tntBlastYShare,
			Z:      t.Z,
			Radius: float64(t.Power),
		})
	}
	return events
}

func (t *TNT) BlastOrigin() (x, y, z float64) {
	return t.X, t.Y, t.Z
}

func (t *TNT) CapFall() { CapFallAccumulation(t.VY, &t.fallDistance) }

func (t *TNT) BlastBox() (minX, minY, minZ, maxX, maxY, maxZ float64) {
	return t.X - TNTHalfWidth, t.Y, t.Z - TNTHalfWidth,
		t.X + TNTHalfWidth, t.Y + TNTHeight, t.Z + TNTHalfWidth
}

func (t *TNT) Push(vx, vy, vz float64) {
	t.VX += vx
	t.VY += vy
	t.VZ += vz
}

func (t *TNT) move(w World) bool {
	oldY, landingVY := t.Y, t.VY
	spent := t.stuck
	if _, _, _, slowed := spent.scale(0, 0, 0); slowed {
		landingVY = 0
	}
	x, y, z := t.X, t.Y, t.Z
	onGround, _ := moveBox(w, fallCtx(t.fallDistance), &x, &y, &z, &t.VX, &t.VY, &t.VZ, &t.stuck, TNTHalfWidth, TNTHeight)
	t.SetPos(x, y, z)
	t.LandedFall = bankFall(&t.fallDistance, oldY, t.Y, onGround)
	if onGround && landingVY < 0 {
		g := 0.0
		if !t.NoGravity {
			g = tntGravity
		}
		t.VY = bounceOffGround(w, t.X, t.Y, t.Z, TNTHalfWidth, 0, 0, landingVY, t.Y-oldY, g, airDragFloat, false)
		if t.VY > 0 {
			t.bounced = true
		}
	}
	return onGround
}

func (t *TNT) pushByFluids(w World) {
	box := AABB{
		minX: t.X - TNTHalfWidth, minY: t.Y, minZ: t.Z - TNTHalfWidth,
		maxX: t.X + TNTHalfWidth, maxY: t.Y + TNTHeight, maxZ: t.Z + TNTHalfWidth,
	}
	updateFluid(w, box, t.X, t.Y+tntEyeHeight, t.Z, true, &t.water, &t.lava)
	if t.water.height > 0 {
		if dx, dy, dz, ok := t.water.currentImpulse(waterCurrent, t.VX, t.VZ); ok {
			t.VX += dx
			t.VY += dy
			t.VZ += dz
		}
	}
	if t.lava.height > 0 {
		scale := lavaCurrent
		if w.FastLava() {
			scale = fastLavaCurrent
		}
		if dx, dy, dz, ok := t.lava.currentImpulse(scale, t.VX, t.VZ); ok {
			t.VX += dx
			t.VY += dy
			t.VZ += dz
		}
	}
}

func (b *TNT) FallDistance() float64 { return b.fallDistance }

func (b *TNT) SetFallDistance(d float64) { b.fallDistance = d }

func (t *TNT) TakeBounce() bool {
	n := t.bounced
	t.bounced = false
	return n
}
