package entity

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

var armorStandAttributeSupplier = func() *player.Supplier {
	s := player.NewSupplier(mannequinAttributeSupplier.Has)
	s.Bases[registry.AttributeStepHeight] = 0
	return s
}()

func (s *ArmorStand) Attributes() *player.Attributes { return s.attrs }

func (s *ArmorStand) HealthCap() float64 { return s.attrs.Value(registry.AttributeMaxHealth) }

func (s *ArmorStand) OnAttributeUpdated() bool {
	s.Health = min(s.Health, s.HealthCap())
	scale := float64(float32(s.attrs.Value(registry.AttributeScale)))
	changed := scale != s.scale
	s.scale = scale
	return changed
}

func (s *ArmorStand) AddEffect(in effect.Instance) (effect.Change, bool) {
	if !rules.CanBeAffected(protocol.EntityTypeArmorStand, in.ID) {
		return effect.Change{}, false
	}
	return s.LivingEffects.AddEffect(in)
}

func (s *ArmorStand) SyncEffectAttributes() {
	rules.UpdateSupportedEffectAttributes(s.attrs, s.AllEffects())
	s.Health = min(s.Health, s.HealthCap())
}

func (s *ArmorStand) tickEffects() {
	s.age++
	if s.age == 1 {
		s.attrs.Instance(registry.AttributeMovementSpeed)
	}
	changes := s.effects.Tick(s.age, func(in *effect.Instance) bool {
		return applyLivingEffect(in, protocol.EntityTypeArmorStand, s.Health, s.HealthCap(), s.Absorption, func(healing float64) {
			s.Health = min(s.Health+healing, s.HealthCap())
		}, func(float64, registry.DamageType) {
		})
	})
	if len(changes) != 0 {
		s.effectsChanged()
		s.clampAbsorption()
		s.SyncEffectAttributes()
	}
}
