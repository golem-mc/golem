package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

func DrinkPotion(v *player.Vitals, effects *effect.Set, a *player.Attributes, contents protocol.PotionContents, durationScale float32, hurts *[]Hurt) []effect.Change {
	var changes []effect.Change
	for _, in := range PotionInstances(contents) {
		switch in.ID {
		case effectInstantHealth, effectInstantDamage:
			amount, hurt := InstantEffect(protocol.EntityTypePlayer, in.ID, in.Amplifier, 1)
			if hurt {
				*hurts = append(*hurts, Hurt{DamageTypeIndirectMagic, amount})
			} else {
				Heal(v, effects, a, amount)
			}
		default:
			if change, ok := AddEffect(v, effects, ScaledDuration(in, durationScale)); ok {
				changes = append(changes, change)
			}
		}
	}
	return changes
}

func IsHealOrHarm(id int32) bool { return id == effectInstantHealth || id == effectInstantDamage }

func InstantEffect(entityType, id, amplifier int32, scale float64) (amount float64, hurt bool) {
	base, hurt := HealOrHarm(entityType, id, amplifier)
	return InstantAmount(base, scale), hurt
}

func ApplyInstantSaturation(v *player.Vitals, in effect.Instance) bool {
	if in.ID != effectSaturation {
		return false
	}
	food := in.Amplifier + 1
	Eat(v, registry.Food{Nutrition: food, Saturation: float32(food) * 2})
	return true
}

func ScaledDuration(in effect.Instance, scale float32) effect.Instance {
	if in.IsInfinite() || in.Duration == 0 {
		return in
	}

	scaled := math.Floor(float64(float32(in.Duration) * scale))
	switch {
	case math.IsNaN(scaled):
		scaled = 0
	case scaled > math.MaxInt32:
		scaled = math.MaxInt32
	}
	in.Duration = int32(max(scaled, 1))
	return in
}

func PotionInstances(contents protocol.PotionContents) []effect.Instance {
	var out []effect.Instance
	if contents.Potion != protocol.NoPotion {
		for _, spec := range registry.PotionEffects(contents.Potion) {
			if in, ok := effect.FromSpec(spec); ok {
				out = append(out, in)
			}
		}
	}
	for _, spec := range contents.CustomEffects {
		out = append(out, effect.FromWireSpec(spec))
	}
	return out
}

func SplashInstance(in effect.Instance, scale float64, durationScale float32) (effect.Instance, bool) {
	if registry.MobEffectOf(in.ID).Instant {
		return effect.Instance{}, false
	}
	out := effect.Instance{
		ID:        in.ID,
		Duration:  in.Duration,
		Amplifier: in.Amplifier,
		Ambient:   in.Ambient,
		Visible:   in.Visible,
		ShowIcon:  in.Visible,
	}
	if !in.IsInfinite() && in.Duration != 0 {
		out.Duration = int32(scale*float64(in.Duration)*float64(durationScale) + 0.5)
	}
	if !out.IsInfinite() && out.Duration <= splashKeepTicks {
		return effect.Instance{}, false
	}
	return out, true
}

func LingeringInstance(in effect.Instance, scale float64) effect.Instance {
	if !registry.MobEffectOf(in.ID).Instant && !in.IsInfinite() {
		in.Duration = int32(math.Max(1, math.Floor(float64(in.Duration)*scale)))
	}
	return in
}

const (
	LingeringDurationScale = 0.25
	CloudInstantScale      = 0.5
)

var waterPotion = registry.MustPotion("minecraft:water")

func PotionIsWater(contents protocol.PotionContents) bool {
	return contents.Potion == waterPotion && len(contents.CustomEffects) == 0
}

func PotionInTag(contents protocol.PotionContents, tag registry.PotionTagID) bool {
	return contents.Potion != protocol.NoPotion && len(contents.CustomEffects) == 0 && registry.PotionInTag(contents.Potion, tag)
}

const splashKeepTicks = 20

func InstantBrewing(contents protocol.PotionContents) bool {
	if contents.Potion == protocol.NoPotion {
		return false
	}
	for _, spec := range registry.PotionEffects(contents.Potion) {
		if id, ok := registry.MobEffectID(spec.Effect); ok && registry.MobEffectOf(id).Instant {
			return true
		}
	}
	return false
}

const BasePotionColour = -13083194

func PotionColour(contents protocol.PotionContents) int32 {
	if contents.CustomColor != nil {
		return *contents.CustomColor
	}
	var red, green, blue, weight int32
	for _, in := range PotionInstances(contents) {
		if !in.Visible {
			continue
		}
		props := registry.MobEffectOf(in.ID)
		strength := in.Amplifier + 1
		red += strength * (props.Color >> 16 & 0xFF)
		green += strength * (props.Color >> 8 & 0xFF)
		blue += strength * (props.Color & 0xFF)
		weight += strength
	}
	if weight == 0 {
		return BasePotionColour
	}

	return (BasePotionColour & -0x1000000) | (red/weight)<<16 | (green/weight)<<8 | blue/weight
}
