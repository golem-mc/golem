package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func (m *Mob) startHurt(dmg float64) {
	// Flush the pending hurt while blowAttacker still names its attacker.
	m.recordHurt()
	m.hurt = rules.CombatEntry{Damage: dmg, FallDistance: m.FallDistance, Location: m.fallLocation(), Tick: m.Age}
}

func (m *Mob) noteHurtType(damageType registry.DamageType) {
	if m.hurt.DamageType != 0 {
		// The caller can overwrite blowAttacker after setting the type.
		m.recordHurt()
	}
	if m.hurt.Damage > 0 {
		m.hurt.DamageType = damageType
	}
}

func (m *Mob) noteFallHurt(damageType registry.DamageType, landed float64) {
	m.noteLastDamage(damageType)
	if m.hurt.Damage > 0 {
		m.hurt.FallDistance = landed
	}
}

func (m *Mob) recordHurt() {
	e := m.hurt
	if e.Damage <= 0 {
		return
	}
	m.hurt = rules.CombatEntry{}
	if e.DamageType == 0 {
		e.DamageType = m.lastDamageType
	}
	if m.BlowAttacker != 0 {
		e.AttackerID = m.BlowAttacker + 1
		e.Attacker = &rules.Killer{}
	}
	m.combat.Record(e.Tick, e)
}

func (m *Mob) fallLocation() rules.FallLocation {
	if m.climbed {
		return rules.BlockFallLocation(m.climbedIn.BlockAt(m.climbedAt[0], m.climbedAt[1], m.climbedAt[2]))
	}
	if m.InWater() {
		return rules.FallLocationWater
	}
	return ""
}

func (m *Mob) CombatDeathMessage(victim protocol.Text, name func(entityID int32) *rules.Killer, credit *rules.Killer) protocol.Text {
	m.recordHurt()
	byID := func(attackerID int32) *rules.Killer { return name(attackerID - 1) }
	named := m.combat.WithAttackers(byID)
	return named.DeathMessageAlive(victim, m.Age, credit, m.PlayerKillCredit(),
		func(attackerID int32) bool { return byID(attackerID) != nil })
}
