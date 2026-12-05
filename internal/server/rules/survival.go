package rules

import (
	"crypto/sha256"
	"encoding/binary"
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

const (
	MaxHealth = 20.0

	MaxFood = 20

	HurtInvulnerableTicks = 10

	spawnSaturation     = 5.0
	fallPowerEpsilon    = 1e-6
	healExhaustion      = 6.0
	regenFood           = 18
	vitalsStepTicks     = 80
	saturatedRegenTicks = 10
	maxSaturatedHeal    = 6.0
	peacefulHealTicks   = 20
	peacefulFeedTicks   = 10
	knockbackStrength   = 0.4
	jumpExhaustion      = 0.05
	criticalMultiplier  = 1.5
	sprintExhaustion    = 0.1
	waterExhaustion     = 0.01
)

const (
	AttackExhaustion = 0.1
	MineExhaustion   = 0.005
)

const VoidDamage = 4.0

const (
	DamageTypeArrow  = registry.DamageTypeArrow
	DamageTypeThrown = registry.DamageTypeThrown

	DamageTypeSpit = registry.DamageTypeSpit

	DamageTypeWindCharge = registry.DamageTypeWindCharge

	DamageTypeFireball             = registry.DamageTypeFireball
	DamageTypeUnattributedFireball = registry.DamageTypeUnattributedFireball

	DamageTypeWitherSkull = registry.DamageTypeWitherSkull

	DamageTypeTrident = registry.DamageTypeTrident
	DamageTypeFall    = registry.DamageTypeFall

	DamageTypeStalagmite = registry.DamageTypeStalagmite

	DamageTypeEnderPearl   = registry.DamageTypeEnderPearl
	DamageTypePlayerAttack = registry.DamageTypePlayerAttack
	DamageTypeMobAttack    = registry.DamageTypeMobAttack

	DamageTypeMobProjectile = registry.DamageTypeMobProjectile

	DamageTypeMobAttackNoAggro = registry.DamageTypeMobAttackNoAggro
	DamageTypeMaceSmash        = registry.DamageTypeMaceSmash
	DamageTypeThorns           = registry.DamageTypeThorns
	DamageTypeSting            = registry.DamageTypeSting
	DamageTypeExplosion        = registry.DamageTypeExplosion

	DamageTypePlayerExplosion = registry.DamageTypePlayerExplosion
	DamageTypeOutOfWorld      = registry.DamageTypeOutOfWorld
	DamageTypeStarve          = registry.DamageTypeStarve
	DamageTypeOutsideBorder   = registry.DamageTypeOutsideBorder
	DamageTypeGeneric         = registry.DamageTypeGeneric
	DamageTypeGenericKill     = registry.DamageTypeGenericKill

	DamageTypeBadRespawnPoint = registry.DamageTypeBadRespawnPoint

	DamageTypeFireworks = registry.DamageTypeFireworks

	DamageTypeFallingAnvil = registry.DamageTypeFallingAnvil
	DamageTypeFallingBlock = registry.DamageTypeFallingBlock

	DamageTypeFallingStalactite = registry.DamageTypeFallingStalactite
)

const (
	DifficultyPeaceful uint8 = 0
	DifficultyEasy     uint8 = 1
	DifficultyNormal   uint8 = 2
	DifficultyHard     uint8 = 3
)

var starveFloors = [4]float64{10, 10, 1, 0}

func FreshVitals(mode int32) player.Vitals {
	return player.Vitals{
		GameMode:   mode,
		Health:     MaxHealth,
		Food:       MaxFood,
		Saturation: spawnSaturation,
		AirSupply:  MaxAirSupply,
	}
}

func RespawnVitalsKeeping(old player.Vitals, keepInventory, keepLevel bool) (player.Vitals, bool) {
	v := FreshVitals(old.GameMode)

	v.PreviousGameMode, v.HasPreviousGameMode = old.PreviousGameMode, old.HasPreviousGameMode
	v.LastDeath = old.LastDeath

	v.EnteredNether = old.EnteredNether
	spectator := old.GameMode == protocol.GameModeSpectator
	kept := keepInventory || spectator
	if keepLevel || spectator {
		v.Score = old.Score
		v.ExperienceLevel = old.ExperienceLevel
		v.ExperienceProgress = old.ExperienceProgress
		v.ExperienceTotal = old.ExperienceTotal
	}
	return v, kept
}

func ModeInvulnerable(mode int32) bool {
	return mode == protocol.GameModeCreative || mode == protocol.GameModeSpectator
}

func InvulnerabilityBypassed(damageType registry.DamageType) bool {
	return damageType.InTag(registry.DamageTypeTagIDBypassesInvulnerability)
}

func ModeMayBuild(mode int32) bool {
	return mode == protocol.GameModeSurvival || mode == protocol.GameModeCreative
}

func Exhaust(v *player.Vitals, amount float64) {
	if ModeInvulnerable(v.GameMode) {
		return
	}
	exhaust(v, amount)
}

func DamageExhaustion(damageType registry.DamageType) float64 {
	return damageType.Info().Exhaustion
}

func DamageRuleGate(damageType registry.DamageType) world.GameRuleIndex {
	switch {
	case damageType.InTag(registry.DamageTypeTagIDIsDrowning):
		return world.RuleDrowningDamage
	case damageType.InTag(registry.DamageTypeTagIDIsFall):
		return world.RuleFallDamage
	case damageType.InTag(registry.DamageTypeTagIDIsFire):
		return world.RuleFireDamage
	case damageType.InTag(registry.DamageTypeTagIDIsFreezing):
		return world.RuleFreezeDamage
	}
	return world.RuleUnknown
}

func exhaust(v *player.Vitals, amount float64) {
	v.Exhaustion = math.Min(v.Exhaustion+amount, 40)
}

func drainExhaustion(v *player.Vitals, difficulty uint8) {
	if v.Exhaustion <= 4 {
		return
	}
	v.Exhaustion -= 4
	if v.Saturation > 0 {
		v.Saturation = math.Max(0, v.Saturation-1)
	} else if difficulty != DifficultyPeaceful && v.Food > 0 {
		v.Food--
	}
}

func ObfuscateSeed(seed int64) int64 {
	var in [8]byte
	binary.LittleEndian.PutUint64(in[:], uint64(seed))
	sum := sha256.Sum256(in[:])
	return int64(binary.LittleEndian.Uint64(sum[:8]))
}
