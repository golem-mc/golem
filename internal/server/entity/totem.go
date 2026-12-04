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
	m.deathSoftened = softened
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
	m.totemChanges = append(m.totemChanges, rules.ConsumeOn(m, death, m.Rand.Float32).Changes...)
	m.totemSaved = true
	return true
}

func (m *Mob) DeathSoftened() bool { return m.deathSoftened }

func (m *Mob) TotemSaved() bool { return m.totemSaved }

func (m *Mob) totemEvents(events []MobEvent) []MobEvent {
	if !m.totemSaved {
		return events
	}
	events = append(events, MobEvent{Mob: m, Kind: MobTotemSaved})
	for _, ch := range m.totemChanges {
		events = append(events, MobEvent{Mob: m, Kind: MobEffectChanged, EffectChange: ch})
	}
	m.totemSaved = false
	m.totemChanges = m.totemChanges[:0]
	return events
}
