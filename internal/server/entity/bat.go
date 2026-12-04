package entity

import (
	"math"
)

const batWakeRange = 4.0

var (
	batPull  = float64(float32(0.1))
	batClimb = float64(float32(0.7))
)

const batVerticalDamping = 0.6

type batState struct {
	target    Waypoint
	hasTarget bool
}

func (m *Mob) batMoveStep(t *tickView) []MobEvent {
	var events []MobEvent
	above := m.cell()
	above.Y++
	wasResting := m.Resting
	if m.Resting {
		if conductorAt(t.w, above.X, above.Y, above.Z) {
			if m.Rand.Intn(200) == 0 {
				m.HeadYaw = float32(m.Rand.Intn(360))
			}
			if m.nearestPlayerWithin(t, batWakeRange, true) != nil {
				events = m.batWake(events)
			}
		} else {
			events = m.batWake(events)
		}
	} else {
		m.batFly(t, above)
	}
	if wasResting && m.Resting {
		m.batHang()
		return events
	}
	events = m.step(t.w, &t.contacts, events)
	if m.Resting {
		m.batHang()
		return events
	}
	m.VY *= batVerticalDamping
	return events
}

func (m *Mob) batHang() {
	m.VX, m.VY, m.VZ = 0, 0, 0
	m.Y = math.Floor(m.Y) + 1 - m.BbHeight()
}

func (m *Mob) batWake(events []MobEvent) []MobEvent {
	m.SetMetadataResting(false)
	if !m.Silent {
		events = append(events, MobEvent{Mob: m, Kind: MobBatTookOff})
	}
	return events
}

func (m *Mob) batFly(t *tickView, above Waypoint) {
	b := &m.bat
	if b.hasTarget && (!t.w.IsAirAt(b.target.X, b.target.Y, b.target.Z) || b.target.Y <= t.w.MinY()) {
		b.hasTarget = false
	}
	if !b.hasTarget || m.Rand.Intn(30) == 0 || m.nearBatTarget() {
		x := int32(math.Floor(m.X + float64(m.Rand.Intn(7)) - float64(m.Rand.Intn(7))))
		y := int32(math.Floor(m.Y + float64(m.Rand.Intn(6)) - 2.0))
		z := int32(math.Floor(m.Z + float64(m.Rand.Intn(7)) - float64(m.Rand.Intn(7))))
		b.target, b.hasTarget = Waypoint{X: x, Y: y, Z: z}, true
	}
	dx := float64(b.target.X) + 0.5 - m.X
	dy := float64(b.target.Y) + 0.1 - m.Y
	dz := float64(b.target.Z) + 0.5 - m.Z
	m.VX += (signum(dx)*0.5 - m.VX) * batPull
	m.VY += (signum(dy)*batClimb - m.VY) * batPull
	m.VZ += (signum(dz)*0.5 - m.VZ) * batPull
	yawDiff := wrapDegrees(math.Atan2(m.VZ, m.VX)*57.2957763671875 - 90 - float64(m.Yaw))
	m.Yaw += float32(yawDiff)
	yaw := float64(m.Yaw) * math.Pi / 180
	m.walk.dirX, m.walk.dirZ = -math.Sin(yaw), math.Cos(yaw)
	if m.Rand.Intn(100) == 0 && conductorAt(t.w, above.X, above.Y, above.Z) {
		m.SetMetadataResting(true)
	}
}

func (m *Mob) nearBatTarget() bool {
	b := m.bat.target
	return Dist2(float64(b.X)+0.5, float64(b.Y)+0.5, float64(b.Z)+0.5, m.X, m.Y, m.Z) < 4
}
