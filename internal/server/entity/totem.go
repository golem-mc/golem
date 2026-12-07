package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func (m *Mob) dies(damageType registry.DamageType, softened bool) bool {
	if m.dragon != nil {
		if !m.dragonIsSitting() {
			m.SetMetadataHealth(1)
			m.SetMetadataDragonPhase(dragonDying)
			m.dragon.hasTarget = false
			m.queued = append(m.queued, MobEvent{Mob: m, Kind: MobKillingBlow, DamageType: damageType, Softened: softened})
		}
		return false
	}
	if m.totemSave(damageType) {
		return false
	}
	m.Dead = true
	m.DeathSoftened = softened
	return true
}

func (m *Mob) totemSave(damageType registry.DamageType) bool {
	hand, death := rules.TotemHand(damageType, m.MainHand, m.OffHand)
	if hand < 0 {
		return false
	}
	slot := protocol.EquipMainHand
	if hand != protocol.HandMain {
		slot = protocol.EquipOffHand
	}
	held := m.EquipmentSlot(slot)
	if held.Count--; held.Count <= 0 {
		held = protocol.ItemStack{}
	}
	m.SetEquipment(slot, held)
	m.SetMetadataHealth(1)
	m.TotemSaved = true
	if m.DeathProtection != nil {
		m.DeathProtection(m, death)
	} else {
		rules.ConsumeOn(m, death, m.Rand.Float32)
	}
	return true
}
