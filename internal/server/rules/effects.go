package rules

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/registry"
)

const (
	DamageTypeMagic         = registry.DamageTypeMagic
	DamageTypeWither        = registry.DamageTypeWither
	DamageTypeIndirectMagic = registry.DamageTypeIndirectMagic
)

const (
	effectHunger         = registry.MobEffectHunger
	effectPoison         = registry.MobEffectPoison
	effectWeakness       = registry.MobEffectWeakness
	effectWither         = registry.MobEffectWither
	effectRegeneration   = registry.MobEffectRegeneration
	effectInfested       = registry.MobEffectInfested
	effectOozing         = registry.MobEffectOozing
	effectAbsorption     = registry.MobEffectAbsorption
	effectHealthBoost    = registry.MobEffectHealthBoost
	effectSaturation     = registry.MobEffectSaturation
	effectInstantHealth  = registry.MobEffectInstantHealth
	effectInstantDamage  = registry.MobEffectInstantDamage
	effectResistance     = registry.MobEffectResistance
	effectFireResistance = registry.MobEffectFireResistance
	effectWaterBreathing = registry.MobEffectWaterBreathing
	effectConduitPower   = registry.MobEffectConduitPower
	effectNautilus       = registry.MobEffectBreathOfTheNautilus
	effectHaste          = registry.MobEffectHaste
	effectMiningFatigue  = registry.MobEffectMiningFatigue
	effectInvisibility   = registry.MobEffectInvisibility
	effectGlowing        = registry.MobEffectGlowing
	effectSlowFalling    = registry.MobEffectSlowFalling
	effectBlindness      = registry.MobEffectBlindness
	effectLevitation     = registry.MobEffectLevitation
	effectJumpBoost      = registry.MobEffectJumpBoost
)

func ResetsFall(effects []effect.Instance) bool {
	return hasEffect(effects, effectSlowFalling) || hasEffect(effects, effectLevitation)
}

func HasBlindness(effects []effect.Instance) bool { return hasEffect(effects, effectBlindness) }

func HasLevitation(effects []effect.Instance) bool { return hasEffect(effects, effectLevitation) }

func JumpBoostPower(effects []effect.Instance) float64 {
	for _, in := range effects {
		if in.ID == effectJumpBoost {
			return float64(0.1 * (float32(in.Amplifier) + 1))
		}
	}
	return 0
}

func LevitationLift(effects []effect.Instance) (lift float64, ok bool) {
	for _, in := range effects {
		if in.ID == effectLevitation {
			return LevitationTarget(in.Amplifier), true
		}
	}
	return 0, false
}

func LevitationTarget(amplifier int32) float64 {
	return 0.05 * float64(amplifier+1)
}

func SafeFallDistance(effects []effect.Instance) float64 {
	var a player.Attributes
	UpdateEffectAttributes(&a, effects)
	return a.Value(registry.AttributeSafeFallDistance)
}

// Deliberate difference: hurts apply after the food tick, where vanilla's baseTick applies them before.
func tickEffects(v *player.Vitals, effects *effect.Set, a *player.Attributes, hurts *[]Hurt) []effect.Change {
	changes := effects.Tick(int32(v.AgeTicks), func(in *effect.Instance) bool {
		return applyEffectTick(v, effects, a, in, hurts)
	})
	clampAbsorption(v, effects)
	ClampHealth(v, effects, a)
	return changes
}

var (
	nautilusEntityType   = mustEntityType("minecraft:nautilus")
	spiderEntityType     = mustEntityType("minecraft:spider")
	caveSpiderEntityType = mustEntityType("minecraft:cave_spider")
	parchedEntityType    = mustEntityType("minecraft:parched")
	witherSkelEntityType = mustEntityType("minecraft:wither_skeleton")
)

func mustEntityType(name string) int32 {
	id, ok := registry.EntityTypeID(name)
	if !ok {
		panic("rules: unknown entity type " + name)
	}
	return id
}

func CanBeAffected(entityType, effectID int32) bool {
	switch {
	case registry.EntityType(entityType).InTag(registry.EntityTypeTagIDImmuneToInfested):
		return effectID != effectInfested
	case registry.EntityType(entityType).InTag(registry.EntityTypeTagIDImmuneToOozing):
		return effectID != effectOozing
	}
	if effectID == effectPoison && (entityType == spiderEntityType || entityType == caveSpiderEntityType || entityType == nautilusEntityType) {
		return false
	}
	if effectID == effectWeakness && entityType == parchedEntityType {
		return false
	}
	if effectID == effectWither && entityType == witherSkelEntityType {
		return false
	}
	if registry.EntityType(entityType).InTag(registry.EntityTypeTagIDIgnoresPoisonAndRegen) {
		return effectID != effectPoison && effectID != effectRegeneration
	}
	return true
}

func HealOrHarm(entityType, effectID, amplifier int32) (amount float64, hurt bool) {
	hurt = effectID == effectInstantDamage
	if registry.EntityType(entityType).InTag(registry.EntityTypeTagIDInvertedHealingAndHarm) {
		hurt = !hurt
	}
	base := int32(4)
	if hurt {
		base = 6
	}
	return float64(max(javaShift(base, amplifier), 0)), hurt
}

func InstantAmount(base, factor float64) float64 {
	return math.Floor(base*factor + 0.5)
}

func OozingSlimeCount() int {
	return 2
}

func OozingSlimesToSpawn(maxEntityCramming, nearbySlimes, numberRequested int) int {
	if maxEntityCramming < 1 {
		return numberRequested
	}
	return max(0, min(maxEntityCramming-nearbySlimes, numberRequested))
}

func WeavingMaxCobwebs(dice *rand.Rand) int {
	return 2 + dice.Intn(2)
}

func applyEffectTick(v *player.Vitals, effects *effect.Set, a *player.Attributes, in *effect.Instance, hurts *[]Hurt) bool {
	switch id := in.ID; id {
	case effectHunger:
		Exhaust(v, float64(0.005*float32(in.Amplifier+1)))
	case effectPoison:
		if v.Health > 1 {
			*hurts = append(*hurts, Hurt{DamageTypeMagic, 1})
		}
	case effectWither:
		*hurts = append(*hurts, Hurt{DamageTypeWither, 1})
	case effectRegeneration:
		if v.Health < MaxHealthOf(effects, a) {
			Heal(v, effects, a, 1)
		}
	case effectAbsorption:
		return v.Absorption > 0
	case effectSaturation:

		ApplyInstantSaturation(v, *in)
	case effectInstantHealth, effectInstantDamage:
		amount, hurt := InstantEffect(protocol.EntityTypePlayer, id, in.Amplifier, 1)
		if hurt {
			*hurts = append(*hurts, Hurt{DamageTypeMagic, amount})
		} else {
			Heal(v, effects, a, amount)
		}
	}
	return true
}

func javaShift(x, n int32) int32 {
	return x << (n & 31)
}

func Heal(v *player.Vitals, effects *effect.Set, a *player.Attributes, amount float64) {
	if v.Health > 0 {
		v.Health = math.Min(MaxHealthOf(effects, a), v.Health+amount)
	}
}

func MaxHealthOf(effects *effect.Set, a *player.Attributes) float64 {
	if a == nil {
		a = &player.Attributes{}
	}
	in, ok := effect.Instance{}, false
	if effects != nil {
		in, ok = effects.Get(effectHealthBoost)
	}
	healthBoost.apply(a, in, ok)
	return a.Value(healthBoost.attribute)
}

func MaxAbsorption(effects *effect.Set) float64 {
	if in, ok := effects.Get(effectAbsorption); ok {
		return float64(4 * (in.Amplifier + 1))
	}
	return 0
}

func clampAbsorption(v *player.Vitals, effects *effect.Set) {
	v.Absorption = math.Max(0, math.Min(v.Absorption, MaxAbsorption(effects)))
}

func ClampHealth(v *player.Vitals, effects *effect.Set, a *player.Attributes) {
	v.Health = math.Min(v.Health, MaxHealthOf(effects, a))
}

func AddEffect(v *player.Vitals, effects *effect.Set, in effect.Instance) (effect.Change, bool) {
	change, changed := effects.Add(in)
	if in.ID == effectAbsorption {
		v.Absorption = math.Max(v.Absorption, float64(4*(1+in.Amplifier)))
	}
	clampAbsorption(v, effects)
	return change, changed
}

func RemoveEffect(v *player.Vitals, effects *effect.Set, a *player.Attributes, id int32) (effect.Change, bool) {
	change, ok := effects.Remove(id)
	clampAbsorption(v, effects)
	ClampHealth(v, effects, a)
	return change, ok
}

func ClearEffects(v *player.Vitals, effects *effect.Set, a *player.Attributes) []effect.Change {
	changes := effects.Clear()
	clampAbsorption(v, effects)
	ClampHealth(v, effects, a)
	return changes
}

type Consumed struct {
	Changes      []effect.Change
	WorldActions []registry.ConsumeEffect
}

type EffectBody interface {
	AddEffect(in effect.Instance) (effect.Change, bool)
	RemoveEffect(id int32) (effect.Change, bool)
	ClearEffects() []effect.Change
}

type playerEffects struct {
	v       *player.Vitals
	effects *effect.Set
	a       *player.Attributes
}

func (p playerEffects) AddEffect(in effect.Instance) (effect.Change, bool) {
	return AddEffect(p.v, p.effects, in)
}

func (p playerEffects) RemoveEffect(id int32) (effect.Change, bool) {
	return RemoveEffect(p.v, p.effects, p.a, id)
}

func (p playerEffects) ClearEffects() []effect.Change { return ClearEffects(p.v, p.effects, p.a) }

func Consume(v *player.Vitals, effects *effect.Set, a *player.Attributes, consume []registry.ConsumeEffect, rng *rand.Rand) Consumed {
	return ConsumeOn(playerEffects{v, effects, a}, consume, rng.Float32)
}

func ConsumeOn(b EffectBody, consume []registry.ConsumeEffect, nextFloat func() float32) Consumed {
	var out Consumed
	for _, ce := range consume {
		switch ce.Type {
		case registry.ApplyEffects:
			if nextFloat() >= ce.Probability {
				continue
			}
			for _, spec := range ce.Effects {
				if in, ok := effect.FromSpec(spec); ok {
					if change, ok := b.AddEffect(in); ok {
						out.Changes = append(out.Changes, change)
					}
				}
			}
		case registry.RemoveEffects:
			for _, name := range ce.Remove {
				if id, ok := registry.MobEffectID(name); ok {
					if change, ok := b.RemoveEffect(id); ok {
						out.Changes = append(out.Changes, change)
					}
				}
			}
		case registry.ClearAllEffects:
			out.Changes = append(out.Changes, b.ClearEffects()...)
		case registry.PlaySound, registry.TeleportRandomly:
			out.WorldActions = append(out.WorldActions, ce)
		}
	}
	return out
}

func FireImmune(effects []effect.Instance, damageType registry.DamageType) bool {
	return damageType.InTag(registry.DamageTypeTagIDIsFire) && hasEffect(effects, effectFireResistance)
}

func HasWaterBreathing(effects []effect.Instance) bool {
	return hasEffect(effects, effectWaterBreathing) ||
		hasEffect(effects, effectConduitPower) ||
		hasEffect(effects, effectNautilus)
}

const turtleHelmetBreathingTicks = 200

func TurtleHelmetBreathing(head protocol.ItemStack, eyesInWater bool) (effect.Instance, bool) {
	if eyesInWater || head.Empty() || head.ItemID != int32(registry.ItemTurtleHelmet) {
		return effect.Instance{}, false
	}
	return effect.New(effectWaterBreathing, turtleHelmetBreathingTicks, 0, false, false, true), true
}

func ShouldRefillAirSupply(effects []effect.Instance) bool {
	return !hasEffect(effects, effectNautilus) ||
		hasEffect(effects, effectWaterBreathing) ||
		hasEffect(effects, effectConduitPower)
}

func Invisible(effects []effect.Instance) bool {
	return hasEffect(effects, effectInvisibility)
}

func InvisibleToOthers(mode int32, effects []effect.Instance) bool {
	return mode == protocol.GameModeSpectator || Invisible(effects)
}

func SpectatorBodyVisible(viewerSpectator, bodySpectator, bodyOnOwnCamera bool) bool {
	if viewerSpectator {
		return bodyOnOwnCamera
	}
	return !bodySpectator
}

func Glowing(effects []effect.Instance) bool {
	return hasEffect(effects, effectGlowing)
}

func EffectAddedSound(id int32) registry.Sound {
	switch id {
	case registry.MobEffectBadOmen:
		return registry.SoundEventMobEffectBadOmen
	case registry.MobEffectTrialOmen:
		return registry.SoundEventMobEffectTrialOmen
	case registry.MobEffectRaidOmen:
		return registry.SoundEventMobEffectRaidOmen
	}
	return registry.SoundNone
}

func Resist(effects []effect.Instance, damageType registry.DamageType, damage float64) float64 {
	if damageType.InTag(registry.DamageTypeTagIDBypassesEffects) ||
		damageType.InTag(registry.DamageTypeTagIDBypassesResistance) {
		return damage
	}
	for _, in := range effects {
		if in.ID == effectResistance {
			absorb := 25 - (in.Amplifier+1)*5
			return math.Max(float64(float32(damage)*float32(absorb)/25), 0)
		}
	}
	return damage
}

func ProtectionBypassed(damageType registry.DamageType) bool {
	return damageType.InTag(registry.DamageTypeTagIDBypassesEffects) ||
		damageType.InTag(registry.DamageTypeTagIDBypassesEnchantments)
}

func AbsorbDamage(v *player.Vitals, damage float64) float64 {
	left := math.Max(damage-v.Absorption, 0)
	v.Absorption = math.Max(0, v.Absorption-(damage-left))
	return left
}

func hasEffect(effects []effect.Instance, id int32) bool {
	for _, in := range effects {
		if in.ID == id {
			return true
		}
	}
	return false
}

func Levitating(effects []effect.Instance) bool {
	return hasEffect(effects, effectLevitation)
}
