package entity

func (m *Mob) PlanMoveTo(w World, x, y, z, speedFactor float64) bool {
	if m.NoAI || m.Dead {
		return false
	}
	held := m.seekTo(w, x, y, z, speedFactor, navReach)
	m.moveOrder = held && !m.navDone()
	return held
}

func (m *Mob) StopMoving() {
	m.moveOrder = false
	m.stopSeeking()
}

func (m *Mob) LookAtPoint(x, y, z float64) { m.lookAtDefault(x, y, z) }

func (m *Mob) goalsStandAside() bool {
	if m.moveOrder && m.navDone() {
		m.moveOrder = false
	}
	return m.moveOrder
}
