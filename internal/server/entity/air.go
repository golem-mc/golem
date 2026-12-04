package entity

import (
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const airRefillPerTick = 4

const drownDamage = 2.0

func (m *Mob) canBreatheUnderwater() bool {
	return m.SulfurCubeFilled() || m.Type == TypeHappyGhast && m.IsBaby() ||
		m.inTag(registry.EntityTypeTagIDCanBreatheUnderWater)
}

func (m *Mob) airStep(events []MobEvent) []MobEvent {
	if m.waterFluid.eyesIn && !m.waterFluid.bubbleAtEyes && m.Alive() &&
		m.Vehicle != nil && m.Vehicle.inTag(registry.EntityTypeTagIDDismountsUnderwater) {
		events = append(events, MobEvent{Mob: m, Kind: MobDismountedUnderwater})
	}
	if m.Type == TypeNautilus {
		return m.nautilusAirStep(events)
	}
	if m.Type == TypeAxolotl {
		return events
	}
	if m.kind().water && m.Type != TypeDolphin {
		return m.waterAirStep(events)
	}
	if m.IsGuardian() && m.InWater() {
		m.SetMetadataAirSupply(rules.MaxAirSupply)
		return events
	}
	var effects []effect.Instance
	submerged := m.waterFluid.eyesIn && !m.waterFluid.bubbleAtEyes
	if submerged {
		effects = m.effects.All()
	}
	maxAir := rules.MaxAirSupply
	increase := increaseLivingAirSupply
	if m.Type == TypeDolphin {
		maxAir = dolphinMaxAir
		increase = func(int) int { return dolphinMaxAir }
	}
	air := m.AirSupply
	drowned := livingAirTick(&air, maxAir, submerged, !m.canBreatheUnderwater() && !rules.HasWaterBreathing(effects), rules.ShouldRefillAirSupply(effects), func() bool {
		if m.Type == TypeIronGolem {
			return false
		}
		bonus := m.attrOr(registry.AttributeOxygenBonus, 0)
		return bonus <= 0 || m.Rand.Float64() < 1/(bonus+1)
	}, increase)
	m.SetMetadataAirSupply(air)
	if drowned {
		hurt := m.plainHurt(drownDamage, rules.DamageTypeDrown, false)
		if hurt.BodyHurt {
			m.noteLastDamage(rules.DamageTypeDrown)
		}
		if hurt.BodyHurt || !m.Dead {
			events = append(events, MobEvent{Mob: m, Kind: MobBurned, DamageType: rules.DamageTypeDrown, Softened: hurt.Softened || !hurt.BodyHurt})
		}
	}
	return events
}

func (m *Mob) waterAirStep(events []MobEvent) []MobEvent {
	if m.InWater() {
		m.SetMetadataAirSupply(rules.MaxAirSupply)
		return events
	}
	if !m.Alive() {
		return events
	}
	m.SetMetadataAirSupply(m.AirSupply - 1)
	if m.AirSupply <= rules.AirDrownFloor {
		m.SetMetadataAirSupply(0)
		if hurt := m.plainHurt(drownDamage, rules.DamageTypeDrown, false); hurt.BodyHurt {
			m.noteLastDamage(rules.DamageTypeDrown)
			events = append(events, MobEvent{Mob: m, Kind: MobBurned,
				DamageType: rules.DamageTypeDrown, Softened: hurt.Softened, NoBubble: true})
		}
	}
	return events
}
