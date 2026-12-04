package entity

import "math"

type lookControl struct {
	x, y, z  float64
	yawSpeed float32
	pitchMax float32
	cooldown int

	bodyYaw        float32
	bodyYawSet     bool
	headStable     int
	lastStableHead float32
}

const (
	defaultHeadRotSpeed = 10
	defaultMaxHeadXRot  = 40
	defaultMaxHeadYRot  = 75
)

func (m *Mob) headRotSpeed() float32 {
	if v := m.kind().headRotSpeed; v != 0 {
		return float32(v)
	}
	return defaultHeadRotSpeed
}

func (m *Mob) maxHeadXRot() float32 {
	if m.isCube() {
		return 0
	}
	if m.Type == TypeWolf && m.Tamable.SittingPose {
		return 20
	}
	if v := m.kind().maxHeadXRot; v != 0 {
		return float32(v)
	}
	return defaultMaxHeadXRot
}

func (m *Mob) maxHeadYRot() float32 {
	if m.Type == TypeArmadillo {
		if m.ArmadilloScared() {
			return 0
		}
		return 32
	}
	if v := m.kind().maxHeadYRot; v != 0 {
		return float32(v)
	}
	return defaultMaxHeadYRot
}

func (m *Mob) lookAt(x, y, z float64, yawSpeed, pitchMax float32) {
	m.look.x, m.look.y, m.look.z = x, y, z
	m.look.yawSpeed, m.look.pitchMax = yawSpeed, pitchMax
	m.look.cooldown = 2
}

func (m *Mob) lookAtDefault(x, y, z float64) {
	m.lookAt(x, y, z, m.headRotSpeed(), m.maxHeadXRot())
}

func (m *Mob) resetsXRot() bool {
	switch m.Type {
	case TypeFox:
		return !m.Fox.Pouncing && !m.Fox.Crouching && !m.Fox.Interested && !m.Fox.Faceplanted
	case TypeFrog:
		return m.FrogTongueTarget() == 0
	}
	return true
}

func rotateIfNecessary(base, target, maxDiff float32) float32 {
	diff := float32(wrapDegrees(float64(target - base)))
	if diff > maxDiff {
		diff = maxDiff
	} else if diff < -maxDiff {
		diff = -maxDiff
	}
	return target - diff
}

func (m *Mob) seedBodyYaw() {
	if !m.look.bodyYawSet {
		m.look.bodyYaw, m.look.bodyYawSet = m.Yaw, true
	}
}

func (m *Mob) lookControlTick(lookHeld bool) {
	if c := m.smoothSwimLookCenter(); c != 0 {
		m.smoothSwimLookTick(lookHeld, c)
		return
	}
	m.seedBodyYaw()
	l := &m.look
	if l.cooldown > 0 {
		l.cooldown--
		if m.resetsXRot() {
			m.Pitch = 0
		}
		dx, dz := l.x-m.X, l.z-m.Z
		if math.Abs(dz) > 1e-5 || math.Abs(dx) > 1e-5 {
			m.HeadYaw = turnToward(m.HeadYaw, float32(yawToward(dx, dz)), float64(l.yawSpeed))
		}
		dy := l.y - (m.Y + m.EyeHeight())
		if math.Abs(dy) > 1e-5 || math.Abs(dx) > 1e-5 || math.Abs(dz) > 1e-5 {
			m.Pitch = turnToward(m.Pitch, float32(pitchToward(dx, dy, dz)), float64(l.pitchMax))
		}
	} else if !lookHeld {
		if m.resetsXRot() {
			m.Pitch = 0
		}
		m.HeadYaw = turnToward(m.HeadYaw, l.bodyYaw, 10)
	}
	if len(m.navOf().nav.path) > 0 {
		m.HeadYaw = rotateIfNecessary(m.HeadYaw, l.bodyYaw, m.maxHeadYRot())
	}
}

func (m *Mob) smoothSwimLookCenter() float32 {
	switch {
	case m.Type == TypeAxolotl:
		return 20
	case m.Type == TypeDolphin, m.Type == TypeTadpole, IsNautilus(m.Type):
		return 10
	}
	return 0
}

func (m *Mob) smoothSwimLookTick(lookHeld bool, center float32) {
	if m.PlayingDead() {
		return
	}
	m.seedBodyYaw()
	l := &m.look
	if l.cooldown > 0 {
		l.cooldown--
		dx, dz := l.x-m.X, l.z-m.Z
		if math.Abs(dz) > 1e-5 || math.Abs(dx) > 1e-5 {
			m.HeadYaw = turnToward(m.HeadYaw, float32(yawToward(dx, dz))+20, float64(l.yawSpeed))
		}
		dy := l.y - (m.Y + m.EyeHeight())
		if math.Abs(dy) > 1e-5 || math.Abs(dx) > 1e-5 || math.Abs(dz) > 1e-5 {
			m.Pitch = turnToward(m.Pitch, float32(pitchToward(dx, dy, dz))+10, float64(l.pitchMax))
		}
	} else if !lookHeld {
		if m.navDone() {
			m.Pitch = turnToward(m.Pitch, 0, 5)
		}
		// yMaxRotSpeed is the last request's, 0 before the first.
		m.HeadYaw = turnToward(m.HeadYaw, l.bodyYaw, float64(l.yawSpeed))
	}
	if d := float32(wrapDegrees(float64(m.HeadYaw - l.bodyYaw))); d < -center {
		l.bodyYaw -= 4
	} else if d > center {
		l.bodyYaw += 4
	}
}

func (m *Mob) bodyRotationStep(fromX, fromZ float64) {
	m.seedBodyYaw()
	l := &m.look
	dx, dz := m.X-fromX, m.Z-fromZ
	maxY := m.maxHeadYRot()
	if dx*dx+dz*dz > 2.500000277905201e-7 {
		l.bodyYaw = m.Yaw
		m.HeadYaw = rotateIfNecessary(m.HeadYaw, l.bodyYaw, maxY)
		l.lastStableHead = m.HeadYaw
		l.headStable = 0
		return
	}
	if len(m.Passengers) > 0 {
		return
	}
	if math.Abs(float64(m.HeadYaw-l.lastStableHead)) > 15 {
		l.headStable = 0
		l.lastStableHead = m.HeadYaw
		l.bodyYaw = rotateIfNecessary(l.bodyYaw, m.HeadYaw, maxY)
		return
	}
	l.headStable++
	if l.headStable > 10 {
		frac := float32(l.headStable-10) / 10
		if frac > 1 {
			frac = 1
		}
		l.bodyYaw = rotateIfNecessary(l.bodyYaw, m.HeadYaw, maxY*(1-frac))
	}
}
