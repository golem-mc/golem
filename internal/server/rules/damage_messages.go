package rules

import "github.com/golem-mc/golem/registry"

func deathKey(damageType registry.DamageType) string {
	return "death.attack." + damageType.Info().MessageID
}

func DamageScales(damageType registry.DamageType, causedByLivingNonPlayer bool) bool {
	switch damageType.Info().Scaling {
	case registry.DamageScalesAlways:
		return true
	case registry.DamageScalesWhenCausedByLivingNonPlayer:
		return causedByLivingNonPlayer
	}
	return false
}
