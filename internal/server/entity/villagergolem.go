package entity

import "math"

const (
	golemScanRate        = 200
	golemMemory          = 599
	golemVillagerBox     = 10
	golemSleepWindow     = 24000
	golemGossipVillagers = 5
	golemPanicVillagers  = 3
	golemPanicEvery      = 100
)

func (m *Mob) golemStep(t *tickView) {
	vb := &m.vb
	if vb.golemScan--; vb.golemScan <= 0 {
		vb.golemScan = golemScanRate
		for _, o := range t.others {
			if o.Type == TypeIronGolem && o.Alive() && m.NearBox(o, m.followRange()) {
				m.GolemDetected(m.GameTime)
				break
			}
		}
	}
	if m.GameTime%golemPanicEvery == 0 && (vb.danger.hurt || vb.danger.hostile != nil) {
		m.spawnGolemIfNeeded(t, golemPanicVillagers)
	}
}

func (m *Mob) GolemDetected(now int64) { m.vb.golemUntil = now + golemMemory }

func (m *Mob) WantsGolem() bool {
	slept := m.vb.lastSlept
	return slept != 0 && m.GameTime-slept < golemSleepWindow && m.GameTime >= m.vb.golemUntil
}

func (m *Mob) spawnGolemIfNeeded(t *tickView, needed int) {
	if !m.WantsGolem() {
		return
	}
	wanting := 1
	for _, o := range t.villagerMobs() {
		if o != m && o.Alive() && o.WantsGolem() && o.NearBox(m, golemVillagerBox) {
			wanting++
		}
	}
	if min(wanting, 5) >= needed {
		t.events = append(t.events, MobEvent{Mob: m, Kind: MobWantsGolem})
	}
}

func (m *Mob) NearBox(o *Mob, r float64) bool {
	mw, mh := KindDims(m.Type)
	ow, oh := KindDims(o.Type)
	return math.Abs(m.X-o.X) < (mw+ow)/2+r && math.Abs(m.Z-o.Z) < (mw+ow)/2+r &&
		m.Y < o.Y+oh+r && m.Y+mh > o.Y-r
}
