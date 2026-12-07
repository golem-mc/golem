package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

func (m *Mob) WaterSensitiveStep(w World, events []MobEvent) []MobEvent {
	if m.Dead || !m.kind().waterSensitive {
		return events
	}
	if m.InWater() || rules.RainsOnBody(w, m.X, m.Y, m.Z, m.Y+m.BbHeight()) {
		events = m.bite(rules.DamageTypeDrown, events)
	}
	return events
}

func (m *Mob) HurtByWaterSplash(fromX, fromZ float64, owner HurtSource) HurtResult {
	if !m.kind().waterSensitive || m.Dead || m.InvulnerableTo(rules.DamageTypeIndirectMagic, owner.Creative) {
		return HurtResult{}
	}
	hurt := m.HurtVia(waterSplashDamage, rules.DamageTypeIndirectMagic, owner, uuid.Nil, fromX-m.X, fromZ-m.Z, nil)
	m.repeatedlyTryToTeleport()
	return hurt
}

const waterSplashDamage = 1.0

func (m *Mob) snowGolemStep(w World, events []MobEvent) []MobEvent {
	if m.Dead {
		return events
	}
	c := m.cell()
	if w.SnowGolemMelts(c.X, c.Y, c.Z) {
		events = m.bite(rules.DamageTypeOnFire, events)
	}
	if !w.MobGriefing() {
		return events
	}
	y := int32(math.Floor(m.Y))
	for i := range 4 {
		x := int32(math.Floor(m.X + float64(float32(i%2*2-1)*0.25)))
		z := int32(math.Floor(m.Z + float64(float32(i/2%2*2-1)*0.25)))
		if !w.IsAirAt(x, y, z) || !w.SnowLayerSurvives(x, y, z) {
			continue
		}
		events = append(events, MobEvent{Mob: m, Kind: MobLaidSnow, X: float64(x), Y: float64(y), Z: float64(z)})
	}
	return events
}

func (m *Mob) bite(damageType registry.DamageType, events []MobEvent) []MobEvent {
	if hurt := m.plainHurt(1, damageType, false); hurt.BodyHurt {
		m.noteLastDamage(damageType)
		if !hurt.Softened {
			events = append(events, MobEvent{Mob: m, Kind: MobBurned, DamageType: damageType})
		}
	}
	return events
}

const (
	snowballSpeed        = 1.25
	snowballInterval     = 20
	snowballRadius       = 10.0
	snowballScanInterval = 10
	snowballPower        = 1.6
	snowballInaccuracy   = 12
	snowballEyeDrop      = float64(float32(1.1))
	snowballStartDrop    = float64(float32(0.1))
	snowballLift         = float64(float32(0.2))
)

func (m *Mob) throwSnowball(t *tickView, p *Player, _ float64) {
	_, eye := p.targetBody(t)
	y := m.Y + m.EyeHeight() - snowballStartDrop
	dx, dz := p.X-m.X, p.Z-m.Z
	dy := p.Y + eye - snowballEyeDrop + math.Sqrt(dx*dx+dz*dz)*snowballLift - y
	vx, vy, vz := ShootVelocity(dx, dy, dz, snowballPower, snowballInaccuracy, m.Rand)
	pitch := float32(0.4 / (m.Rand.Float64()*0.4 + 0.8))
	t.events = append(t.events, MobEvent{Mob: m, Kind: MobThrewSnowball, X: m.X, Y: y, Z: m.Z, VX: vx, VY: vy, VZ: vz, Pitch: pitch})
}

func (m *Mob) golemCrackLevel() int {
	if m.Type != TypeIronGolem {
		return 0
	}
	switch fraction := float32(m.Health) / float32(m.HealthCap()); {
	case fraction < 0.25:
		return 3
	case fraction < 0.5:
		return 2
	case fraction < 0.75:
		return 1
	}
	return 0
}

func (m *Mob) HealIronGolem() bool {
	before := m.Health
	m.heal(25)
	return m.Health != before
}

func (m *Mob) golemCrackStep(events []MobEvent) []MobEvent {
	if !m.golemCracked {
		return events
	}
	m.golemCracked = false
	return append(events, MobEvent{Mob: m, Kind: MobGolemCracked})
}
