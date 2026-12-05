package rules

import "github.com/golem-mc/golem/registry"

type ProjectileBlockKind int

const (
	ProjectileBlockNone ProjectileBlockKind = iota
	ProjectileBlockTNT
	ProjectileBlockCampfire
	ProjectileBlockCandle
	ProjectileBlockBell

	ProjectileBlockBreaks

	ProjectileBlockAmethyst
	ProjectileBlockDripleaf
	ProjectileBlockSpeleothem
)

func ProjectileBlockKindOf(state uint16) ProjectileBlockKind {
	if int(state) >= registry.StateCount {
		return ProjectileBlockNone
	}
	switch registry.BlockOf(state).Type() {
	case registry.BlockTypeTnt:
		return ProjectileBlockTNT
	case registry.BlockTypeBell:
		return ProjectileBlockBell
	case registry.BlockTypeChorusFlower, registry.BlockTypeDecoratedPot:
		return ProjectileBlockBreaks
	case registry.BlockTypeAmethyst, registry.BlockTypeBuddingAmethyst, registry.BlockTypeAmethystCluster:
		return ProjectileBlockAmethyst
	case registry.BlockTypeBigDripleaf:
		return ProjectileBlockDripleaf
	case registry.BlockTypePointedDripstone, registry.BlockTypeSulfurSpike:
		return ProjectileBlockSpeleothem
	}
	switch {
	case registry.BlockOf(state).InTag(registry.TagIDCampfires):
		return ProjectileBlockCampfire
	case registry.BlockOf(state).InTag(registry.TagIDCandles),
		registry.BlockOf(state).InTag(registry.TagIDCandleCakes):
		return ProjectileBlockCandle
	}
	return ProjectileBlockNone
}

func (k ProjectileBlockKind) NeedsFire() bool {
	switch k {
	case ProjectileBlockTNT, ProjectileBlockCampfire, ProjectileBlockCandle:
		return true
	}
	return false
}

func ProjectileMayBreak(entityType int32, ruleOn bool) bool {
	return ruleOn && registry.EntityType(entityType).InTag(registry.EntityTypeTagIDImpactProjectiles)
}

const TridentBreaksSpeleothemSpeed = 0.6

func CrackedPot(state uint16) (uint16, bool) {
	if registry.BlockOf(state) != registry.BlockDecoratedPot {
		return 0, false
	}
	return registry.WithBool(state, registry.PropCracked, true)
}

func AmethystChimePitch(r float32) float32 {
	return 0.5 + r*1.2
}
