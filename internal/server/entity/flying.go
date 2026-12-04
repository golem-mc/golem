package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	flySpeedRatio     = 5.0 / 3.0
	flyYawTurn        = 90
	flyPitchTurn      = 180
	flyArriveSqr      = 2.500000277905201e-7
	flyOrderMin       = 150
	flyOrderSpread    = 101
	flyWaterDrag      = 0.8
	flyLavaDrag       = 0.5
	flyAirDrag        = 0.91
	flyWanderDistance = 16
	flyTargetAttempts = 64
	flyWanderPace     = 1.0
	flyCorridorStep   = 0.5
)

var flyAvoidBlocks = registry.BlockTagOf("minecraft:happy_ghast_avoids")

var flyDirections = [6]struct{ dx, dy, dz int32 }{
	{0, -1, 0}, {0, 1, 0}, {0, 0, -1}, {0, 0, 1}, {-1, 0, 0}, {1, 0, 0},
}

type flyingWander struct {
	m        *Mob
	priority int
	anywhere bool
}

func (g *flyingWander) Priority() int {
	if g.priority != 0 {
		return g.priority
	}
	return priorityStroll
}
func (g *flyingWander) Flags() GoalFlags {
	return GoalMove
}

func (g *flyingWander) CanStart(*tickView) bool {
	o := g.m.navOf()
	if !o.nav.flyActive {
		return true
	}
	dx := o.nav.flyX - g.m.X
	dy := o.nav.flyY - g.m.Y
	dz := o.nav.flyZ - g.m.Z
	dd := dx*dx + dy*dy + dz*dz
	return dd < 1 || dd > 3600
}

func (g *flyingWander) Start(t *tickView) {
	x, y, z := g.m.flyTarget(t.w, g.anywhere)
	g.m.seekToFly(x, y, z, flyWanderPace)
}

func (g *flyingWander) ShouldContinue(*tickView) bool { return false }
func (g *flyingWander) Tick(*tickView)                {}
func (g *flyingWander) Stop(*tickView)                {}

func (g *flyingWander) RequiresEveryTick() bool { return false }

type ghastlingStroll struct{ m *Mob }

func (g *ghastlingStroll) Priority() int                 { return priorityStroll }
func (g *ghastlingStroll) Flags() GoalFlags              { return GoalMove }
func (g *ghastlingStroll) CanStart(*tickView) bool       { return g.m.navDone() }
func (g *ghastlingStroll) ShouldContinue(*tickView) bool { return false }
func (g *ghastlingStroll) Tick(*tickView)                {}
func (g *ghastlingStroll) Stop(*tickView)                {}
func (g *ghastlingStroll) RequiresEveryTick() bool       { return false }

func (g *ghastlingStroll) Start(t *tickView) {
	if cell, ok := g.m.ghastlingStrollPos(t.w); ok {
		g.m.seekToFly(float64(cell.X)+0.5, float64(cell.Y), float64(cell.Z)+0.5, 1)
	}
}

func (m *Mob) ghastlingStrollPos(w World) (Waypoint, bool) {
	const reach, rise, heightBias = 10, 7, -2
	dirX, _, dirZ := lookVector(m.HeadYaw, m.Pitch)
	center := math.Atan2(dirZ, dirX) - math.Pi/2
	restrict := m.homeRestricted(reach)
	return randomPosScored(ghastlingStrollValue, w, m, func() (Waypoint, bool) {
		angle := center + float64(2*m.Rand.Float32()-1)*math.Pi/2
		distance := math.Sqrt(m.Rand.Float64()) * reach * math.Sqrt2
		dx, dz := -distance*math.Sin(angle), distance*math.Cos(angle)
		if math.Abs(dx) > reach || math.Abs(dz) > reach {
			return Waypoint{}, false
		}
		dy := m.Rand.Intn(2*rise+1) - rise + heightBias
		cell := m.offsetTowardHome(int(math.Floor(dx)), dy, int(math.Floor(dz)), reach)
		if cell.Y < w.MinY() || cell.Y >= w.MaxY() || restrict && !m.withinHome(cell) {
			return Waypoint{}, false
		}
		for cell.Y < w.MaxY() && registry.IsSolid(w.BlockAt(cell.X, cell.Y, cell.Z)) {
			cell.Y++
		}
		return cell, !hasMalus(w, m, cell)
	}, func(cell Waypoint) (Waypoint, bool) { return cell, true })
}

func ghastlingStrollValue(w World, cell Waypoint) float64 {
	if !flyCellAir(w, cell.X, cell.Y, cell.Z) {
		return 0
	}
	if flyCellAir(w, cell.X, cell.Y-1, cell.Z) && !flyCellAir(w, cell.X, cell.Y-2, cell.Z) {
		return 10
	}
	return 5
}

func (m *Mob) flyTarget(w World, anywhere bool) (float64, float64, float64) {
	var x, y, z float64
	drawn := false
	for range flyTargetAttempts {
		x = m.X + (m.Rand.Float64()*2-1)*flyWanderDistance
		y = m.Y + (m.Rand.Float64()*2-1)*flyWanderDistance
		z = m.Z + (m.Rand.Float64()*2-1)*flyWanderDistance
		if m.home.set && !m.withinHomeAt(x, y, z) {
			drawn = false
			continue
		}
		drawn = true
		if anywhere || flyTargetGood(w, x, y, z) {
			return x, y, z
		}
	}
	if !drawn {
		x = m.X + (m.Rand.Float64()*2-1)*flyWanderDistance
		y = m.Y + (m.Rand.Float64()*2-1)*flyWanderDistance
		z = m.Z + (m.Rand.Float64()*2-1)*flyWanderDistance
	}
	cell := cellAt(x, y, z)
	if height := w.MotionBlockingHeight(cell.X, cell.Z) + 1; height < cell.Y && height > w.MinY() {
		y = m.Y - math.Abs(m.Y-y)
	}
	return x, y, z
}

func flyTargetGood(w World, x, y, z float64) bool {
	cell := cellAt(x, y, z)
	if !flyCellAir(w, cell.X, cell.Y, cell.Z) {
		return false
	}
	for _, d := range flyDirections {
		for i := int32(1); i < flyWanderDistance; i++ {
			if !flyCellAir(w, cell.X+d.dx*i, cell.Y+d.dy*i, cell.Z+d.dz*i) {
				return true
			}
		}
	}
	return false
}

func flyCellAir(w World, x, y, z int32) bool {
	return world.IsAirState(w.BlockAt(x, y, z))
}

func (m *Mob) seekToFly(x, y, z, speedFactor float64) {
	o := m.navOf()
	o.nav.speedFactor = speedFactor
	if !o.nav.flyActive {
		o.nav.flyTimeout = flyOrderMin + m.Rand.Intn(flyOrderSpread)
	}
	o.nav.flyActive = true
	o.nav.flyX, o.nav.flyY, o.nav.flyZ = x, y, z
}

func (m *Mob) flyInput(speedFactor, dy float64) {
	speed := m.kind().speed
	air := speed * flySpeedRatio
	switch m.Type {
	case TypeHappyGhast:
		speed = m.attrOr(registry.AttributeFlyingSpeed, flyingSpeedBase(m.Type))
		air = speed * flySpeedRatio
		if m.OnGround {
			speed = m.attrOr(registry.AttributeMovementSpeed, m.kind().speed)
		}
	case TypeBee, TypeParrot:
		speed = m.attrOr(registry.AttributeFlyingSpeed, flyingSpeedBase(m.Type))
		air = beeAirAcceleration
	case TypeAllay:
		speed = m.attrOr(registry.AttributeFlyingSpeed, flyingSpeedBase(m.Type))
		air = speedFactor * speed
	}
	pace := speedFactor * speed
	rise := -pace
	if dy > 0 {
		rise = pace
	}
	if length := math.Hypot(pace, rise); length > 1 {
		pace /= length
		rise /= length
	}
	sin, cos := math.Sincos(float64(m.Yaw) * math.Pi / 180)
	m.VX += -pace * sin * air
	m.VZ += pace * cos * air
	m.VY += rise * air
}

func (m *Mob) flyMoveStep(t *tickView) {
	o := m.navOf()
	if m.kind().flyPath != nil {
		m.flyFollowPath()
	}
	if m.IsBaby() || m.Type == TypeBee || m.Type == TypeAllay || m.Type == TypeWither {
		m.flyBabyControl(&o.nav)
	} else {
		m.flyGhastControl(&o.nav, t.w)
	}
	m.jumpStep(t.w)
	m.move(t.w, &t.contacts, m.VX, m.VY, m.VZ)
	m.jump = false
	switch {
	case m.InWater():
		m.VX, m.VY, m.VZ = m.VX*flyWaterDrag, m.VY*flyWaterDrag, m.VZ*flyWaterDrag
	case m.InLava():
		m.VX, m.VY, m.VZ = m.VX*flyLavaDrag, m.VY*flyLavaDrag, m.VZ*flyLavaDrag
	case m.Type == TypeWither && m.gravity() != 0:
		m.VX, m.VY, m.VZ = m.VX*flyAirDrag, (m.VY-m.effectiveGravity())*verticalDrag, m.VZ*flyAirDrag
	default:
		m.VX, m.VY, m.VZ = m.VX*flyAirDrag, m.VY*flyAirDrag, m.VZ*flyAirDrag
	}
}

func (m *Mob) flyBabyControl(o *mobNav) {
	if !o.flyActive {
		if m.Type == TypeWither {
			m.SetMetadataNoGravity(false)
		}
		return
	}
	m.SetMetadataNoGravity(true)
	dx := o.flyX - m.X
	dy := o.flyY - m.Y
	dz := o.flyZ - m.Z
	o.flyTimeout--
	if o.flyTimeout <= 0 || dx*dx+dy*dy+dz*dz < flyArriveSqr ||
		len(o.path) == 0 && cellAt(m.X, m.Y, m.Z) == cellAt(o.flyX, o.flyY, o.flyZ) {
		o.flyActive = false
		return
	}
	m.Yaw = turnToward(m.Yaw, float32(yawToward(dx, dz)), flyYawTurn)
	pitchTurn := float64(flyPitchTurn)
	if m.Type == TypeBee || m.Type == TypeAllay {
		pitchTurn = beePitchTurn
	}
	if m.Type == TypeParrot {
		pitchTurn = parrotPitchTurn
	}
	m.Pitch = turnToward(m.Pitch, float32(pitchToward(dx, dy, dz)), pitchTurn)
	m.flyInput(o.speedFactor, dy)
}

func (m *Mob) flyGhastControl(o *mobNav, w World) {
	if m.stillTimeout > 0 {
		o.flyActive = false
	}
	if !o.flyActive {
		return
	}
	dx := o.flyX - m.X
	dy := o.flyY - m.Y
	dz := o.flyZ - m.Z
	// The count is read before it is spent, vanilla's floatDuration-- <= 0.
	old := o.flyFloatDuration
	o.flyFloatDuration--
	if old <= 0 {
		o.flyFloatDuration += m.Rand.Intn(5) + 2
		if !m.flyCanReach(w, dx, dy, dz) {
			o.flyActive = false
			return
		}
		if length := math.Sqrt(dx*dx + dy*dy + dz*dz); length > 1e-7 {
			impulse := m.attrOr(registry.AttributeFlyingSpeed, flyingSpeedBase(m.Type)) * flySpeedRatio
			m.VX += dx / length * impulse
			m.VY += dy / length * impulse
			m.VZ += dz / length * impulse
		}
	}
	if m.Type != TypeGhast {
		m.Yaw = turnToward(m.Yaw, float32(yawToward(dx, dz)), flyYawTurn)
	}
}

func (m *Mob) flyCanReach(w World, dx, dy, dz float64) bool {
	box := m.mobBox()
	dest := box.moved(dx, dy, dz)
	careful := m.Type != TypeGhast
	inflated := AABB{dest.minX - 1, dest.minY - 1, dest.minZ - 1, dest.maxX + 1, dest.maxY + 1, dest.maxZ + 1}
	if careful && !m.flyBoxClear(w, inflated, false, false, careful) {
		return false
	}
	distance := math.Sqrt(dx*dx + dy*dy + dz*dz)
	steps := int(math.Ceil(distance / flyCorridorStep))
	for i := 1; i <= steps; i++ {
		f := float64(i) / float64(steps)
		if !m.flyBoxClear(w, box.moved(dx*f, dy*f, dz*f), m.InWater(), m.InLava(), careful) {
			return false
		}
	}
	return true
}

func (m *Mob) flyBoxClear(w World, box AABB, canWater, canLava, careful bool) bool {
	for x := int32(math.Floor(box.minX)); x <= int32(math.Floor(box.maxX)); x++ {
		for y := int32(math.Floor(box.minY)); y <= int32(math.Floor(box.maxY)); y++ {
			for z := int32(math.Floor(box.minZ)); z <= int32(math.Floor(box.maxZ)); z++ {
				if !flyCellPassable(w, x, y, z, canWater, canLava, careful) {
					return false
				}
			}
		}
	}
	return true
}

func flyCellPassable(w World, x, y, z int32, canWater, canLava, careful bool) bool {
	state := w.BlockAt(x, y, z)
	if world.IsAirState(state) {
		return true
	}
	if !careful {
		return len(blockBoxes(state)) == 0
	}
	if registry.BlockOf(state).InTag(flyAvoidBlocks) {
		return false
	}
	switch fluidCellOf(state).kind {
	case fluidWater:
		if !canWater {
			return false
		}
	case fluidLava:
		if !canLava {
			return false
		}
	}
	return len(blockBoxes(state)) == 0
}
