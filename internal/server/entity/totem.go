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
	for i := range death {
		result := rules.ConsumeOn(m, death[i:i+1], m.Rand.Float32)
		for _, change := range result.Changes {
			m.totemEvents = append(m.totemEvents, MobEvent{Mob: m, Kind: MobEffectChanged, EffectChange: change})
		}
		for _, action := range result.WorldActions {
			switch action.Type {
			case registry.PlaySound:
				m.totemEvents = append(m.totemEvents, m.consumeEffectSound(action.Sound))
			case registry.TeleportRandomly:
				m.totemEvents = append(m.totemEvents, MobEvent{Mob: m, Kind: MobConsumeTeleport, Diameter: action.Diameter, Directional: action.Directional})
			}
		}
	}
	m.totemEvents = append(m.totemEvents, MobEvent{Mob: m, Kind: MobTotemSaved})
	return true
}

func (m *Mob) TotemSaved() bool { return len(m.totemEvents) > 0 }
