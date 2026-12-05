package rules

import (
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func TotemHand(damageType registry.DamageType, mainhand, offhand protocol.ItemStack) (int32, []registry.ConsumeEffect) {
	if damageType.InTag(registry.DamageTypeTagIDBypassesInvulnerability) {
		return -1, nil
	}
	if !mainhand.Empty() {
		if death, ok := registry.StackDeathProtection(mainhand); ok {
			return protocol.HandMain, death
		}
	}
	if !offhand.Empty() {
		if death, ok := registry.StackDeathProtection(offhand); ok {
			return protocol.HandOff, death
		}
	}
	return -1, nil
}

func TotemSave(v *player.Vitals, effects *effect.Set, a *player.Attributes, death []registry.ConsumeEffect, rng *rand.Rand) []effect.Change {
	v.Dead = false
	v.Health = 1
	return Consume(v, effects, a, death, rng).Changes
}
