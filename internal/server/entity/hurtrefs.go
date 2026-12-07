package entity

import (
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/nbt"
	"github.com/golem-mc/golem/registry"
	"github.com/google/uuid"
)

type hurtRef struct {
	id   int32
	Uuid uuid.UUID
	ok   bool
}

func (r *hurtRef) note(id int32, who uuid.UUID) {
	if who != uuid.Nil {
		*r = hurtRef{id: id, Uuid: who, ok: true}
	}
}

func (m *Mob) rememberHurtAttacker(damageType registry.DamageType, source HurtSource) bool {
	if !source.Living || source.ID == 0 || damageType.InTag(registry.DamageTypeTagIDNoAnger) ||
		damageType == rules.DamageTypeWindCharge && m.Type != TypeBreeze && m.inTag(registry.EntityTypeTagIDNoAngerFromWindCharge) {
		return false
	}
	m.setRetaliate(source.ID)
	m.Grudge = hurtRef{id: source.ID, Uuid: source.UUID, ok: source.UUID != uuid.Nil}
	if m.Type == TypeVillager && m.Grudge.ok {
		m.OnReputationEvent(ReputationVillagerHurt, source.UUID)
	}
	return true
}

func (m *Mob) ResolveSquidAttacker(resolve func(uuid.UUID) (id int32, dead bool)) {
	if !m.Grudge.ok {
		return
	}
	id, dead := resolve(m.Grudge.Uuid)
	if dead || m.Age-m.lastAttackerAge > 100 {
		m.Grudge = hurtRef{}
		id = 0
	}
	m.Grudge.id, m.lastAttackerID, m.Retaliate = id, id, id
}

func (m *Mob) saveHurtBy(tag nbt.CompoundTag) {
	if m.playerMemoryTicks > 0 && m.credit.ok && (m.credit.id == m.PlayerCreditID || m.credit.id == 0) {
		tag.Set("last_hurt_by_player", nbt.UUIDToIntArray(m.credit.Uuid))
		tag.Set("last_hurt_by_player_memory_time", nbt.Int(int32(m.playerMemoryTicks)))
	}
	if m.Grudge.ok && m.Age-m.lastAttackerAge <= 100 && (m.Grudge.id == m.lastAttackerID || m.Grudge.id == 0) {
		tag.Set("last_hurt_by_mob", nbt.UUIDToIntArray(m.Grudge.Uuid))
		tag.Set("ticks_since_last_hurt_by_mob", nbt.Int(int32(m.Age-m.lastAttackerAge)))
	}
}

func (m *Mob) loadHurtBy(compound nbt.Compound) {
	if who, ok := nbt.UUIDField(compound, "last_hurt_by_player"); ok {
		ticks, _ := nbt.IntField(compound, "last_hurt_by_player_memory_time")
		m.credit = hurtRef{Uuid: who, ok: true}
		m.PlayerCreditID, m.playerMemoryTicks = 0, int(ticks)
		m.HurtByPlayer = ticks > 0
	}
	if who, ok := nbt.UUIDField(compound, "last_hurt_by_mob"); ok {
		ticks, _ := nbt.IntField(compound, "ticks_since_last_hurt_by_mob")
		m.Grudge = hurtRef{Uuid: who, ok: true}
		m.lastAttackerID, m.Retaliate = 0, 0
		m.lastAttackerAge = m.Age - int(ticks)
		m.retaliateStamp = m.lastAttackerAge
	}
}

func (m *Mob) learnHurtRefs(players []Player, others []*Mob) {
	if m.credit.ok && m.credit.id == 0 {
		for i := range players {
			if players[i].UUID == m.credit.Uuid {
				m.credit.id, m.PlayerCreditID = players[i].EntityID, players[i].EntityID
				break
			}
		}
	} else if m.playerMemoryTicks > 0 && m.PlayerCreditID != 0 && m.credit.id != m.PlayerCreditID {
		for i := range players {
			if players[i].EntityID == m.PlayerCreditID {
				m.credit.note(m.PlayerCreditID, players[i].UUID)
				break
			}
		}
	}
	if m.is(TypeSquid) {
		return
	}
	if m.Grudge.ok && m.Grudge.id == 0 {
		for i := range players {
			if players[i].UUID == m.Grudge.Uuid {
				m.Grudge.id, m.lastAttackerID, m.Retaliate = players[i].EntityID, players[i].EntityID, players[i].EntityID
				return
			}
		}
		for _, o := range others {
			if o.UUID == m.Grudge.Uuid {
				m.Grudge.id, m.lastAttackerID, m.Retaliate = o.ID, o.ID, o.ID
				return
			}
		}
	} else if id := m.lastAttackerID; id != 0 && m.Grudge.id != id && m.Age-m.lastAttackerAge <= 100 {
		for i := range players {
			if players[i].EntityID == id {
				m.Grudge.note(id, players[i].UUID)
				return
			}
		}
		for _, o := range others {
			if o.ID == id {
				m.Grudge.note(id, o.UUID)
				return
			}
		}
	}
}
