package rules

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/player"
	"github.com/golem-mc/golem/internal/server/world"
	"github.com/golem-mc/golem/registry"
)

type VitalsEvent int

const (
	VitalsSteady VitalsEvent = iota

	VitalsHealed

	VitalsStarved
)

func TickVitals(v *player.Vitals, effects *effect.Set, a *player.Attributes, difficulty uint8, belowVoid bool, around Habitat, rng *rand.Rand, oxygenBonus float64, regen bool) (VitalsEvent, []Hurt, Douse, []effect.Change) {

	v.AgeTicks++
	if v.HurtTime > 0 {
		v.HurtTime--
	}
	if v.InvulnerableTicks > 0 {
		v.InvulnerableTicks--
	}
	if v.Dead {
		return VitalsSteady, nil, Douse{}, nil
	}

	if v.ImpulseGraceTicks > 0 {
		v.ImpulseGraceTicks--
	}
	TickArrowCount(v)
	TickStingerCount(v)

	invulnerable := ModeInvulnerable(v.GameMode)

	if around.InLava {
		v.FallDistance *= 0.5
	}

	var hurts, blocks []Hurt
	env, douse := TickEnvironment(v, around, rng, oxygenBonus)
	for _, h := range env {
		if baseTickHurt(h.DamageType) {
			hurts = append(hurts, h)
		} else {
			blocks = append(blocks, h)
		}
	}

	if belowVoid {
		hurts = append(hurts, Hurt{DamageTypeOutOfWorld, VoidDamage})
	}
	var changes []effect.Change
	if effects != nil {
		changes = tickEffects(v, effects, a, &hurts)
		if v.GameMode != protocol.GameModeSpectator && overlaps(around.Overlapped, registry.BlockWitherRose) {
			if in, ok := WitherRoseEffect(difficulty, false); ok {
				if change, added := AddEffect(v, effects, in); added {
					changes = append(changes, change)
				}
			}
		}
	}
	hurts = append(hurts, blocks...)

	freezeHurts := TickFreeze(v, overlaps(around.Overlapped, registry.BlockPowderSnow), !around.FreezeImmune)
	if !invulnerable {
		hurts = append(hurts, freezeHurts...)
	}

	var starved, healed bool

	bar := MaxHealthOf(effects, a)

	if regen && difficulty == world.DifficultyPeaceful {

		if v.AgeTicks%peacefulHealTicks == 0 {
			if v.Health < bar {
				v.Health = math.Min(bar, v.Health+1)
				healed = true
			}
			if v.Saturation < MaxFood {
				v.Saturation++
			}
		}
		if v.AgeTicks%peacefulFeedTicks == 0 && v.Food < MaxFood {
			v.Food++
			healed = true
		}
	}

	drainExhaustion(v, difficulty)

	hurt := v.Health > 0 && v.Health < bar
	switch {
	case regen && v.Saturation > 0 && hurt && v.Food >= MaxFood:
		v.FoodTicks++
		if v.FoodTicks >= saturatedRegenTicks {
			spent := math.Min(v.Saturation, maxSaturatedHeal)
			v.Health = math.Min(bar, v.Health+spent/maxSaturatedHeal)
			exhaust(v, spent)
			v.FoodTicks = 0
			healed = true
		}
	case regen && v.Food >= regenFood && hurt:
		v.FoodTicks++
		if v.FoodTicks >= vitalsStepTicks {
			v.Health = math.Min(bar, v.Health+1)
			exhaust(v, healExhaustion)
			v.FoodTicks = 0
			healed = true
		}
	case v.Food <= 0:
		v.FoodTicks++
		if v.FoodTicks >= vitalsStepTicks {
			if v.Health > starveFloors[difficulty] {
				starved = true
			}
			v.FoodTicks = 0
		}
	default:
		v.FoodTicks = 0
	}

	switch {
	case starved:
		return VitalsStarved, hurts, douse, changes
	case healed:
		return VitalsHealed, hurts, douse, changes
	}
	return VitalsSteady, hurts, douse, changes
}

func baseTickHurt(damageType registry.DamageType) bool {
	return damageType == DamageTypeOnFire || damageType == DamageTypeInWall || damageType == DamageTypeDrown
}

type Water uint8

const (
	Dry Water = iota

	Wading

	Submerged
)

func FallDamage(fallDistance, safeDistance, modifier float64) float64 {
	fall := (fallDistance + fallPowerEpsilon - safeDistance) * modifier
	if fall > 0 {
		return math.Floor(fall)
	}
	return 0
}

func LandingParticleCount(fallDistance, safeFallDistance float64) int32 {
	power := math.Max(0, math.Floor(fallDistance+fallPowerEpsilon-safeFallDistance))
	if power <= 0 {
		return 0
	}
	return int32(150 * math.Min(float64(float32(0.2))+power/15, 2.5))
}

func LandingParticleXZ(x, z float64, onX, onZ int32) (float64, float64) {
	if int32(math.Floor(x)) == onX && int32(math.Floor(z)) == onZ {
		return x, z
	}
	xDiff := x - float64(onX) - 0.5
	zDiff := z - float64(onZ) - 0.5
	maxDiff := math.Max(math.Abs(xDiff), math.Abs(zDiff))
	return float64(onX) + 0.5 + xDiff/maxDiff*0.5, float64(onZ) + 0.5 + zDiff/maxDiff*0.5
}

type Landing struct {
	Ground uint16

	GroundX, GroundY, GroundZ int32

	Feet uint16

	Overlapped []uint16
}

type FallEffect struct {
	Scale, Offset, Modifier float64
	DamageType              registry.DamageType
	Powder                  bool
}

func FallOn(state uint16) FallEffect {
	plain := FallEffect{Scale: 1, Modifier: 1, DamageType: DamageTypeFall}
	switch b := registry.BlockOf(state); {
	case b == registry.BlockHayBlock, b == registry.BlockHoneyBlock:
		plain.Modifier = 0.2
	case bedBlocks[b], b == registry.BlockShelfMushroom:
		plain.Scale = 0.5
	case b == registry.BlockSlimeBlock:
		plain.Modifier = 0
	case b == registry.BlockPowderSnow:
		plain.Modifier, plain.Powder = 0, true
	case b == registry.BlockPointedDripstone &&
		registry.StateValue(state, registry.PropThickness) == "tip" &&
		registry.StateValue(state, registry.PropVerticalDirection) == "up":
		plain.Offset, plain.Modifier, plain.DamageType = 2.5, 2, DamageTypeStalagmite
	}
	return plain
}

const (
	honeySlideStart = 0.13
	honeyMinFall    = 0.08
	honeyThrottle   = 0.05
)

func honeyOldDeltaY(vy float64) float64 {
	return vy/float64(float32(0.98)) + 0.08
}

func HoneyFalling(vy float64, onGround bool) bool {
	return HoneyStepFalling(honeyOldDeltaY(vy), onGround)
}

func HoneyStepFalling(dy float64, onGround bool) bool {
	return !onGround && dy < -honeyMinFall
}

func HoneySliding(cellX, cellY, cellZ int32, x, y, z, vy, width float64, onGround bool) bool {
	return HoneyStepSliding(cellX, cellY, cellZ, x, y, z, honeyOldDeltaY(vy), width, onGround)
}

func HoneyStepSliding(cellX, cellY, cellZ int32, x, y, z, dy, width float64, onGround bool) bool {
	if !HoneyStepFalling(dy, onGround) || y > float64(cellY)+0.9375-1e-7 {
		return false
	}
	dx := math.Abs(float64(cellX) + 0.5 - x)
	dz := math.Abs(float64(cellZ) + 0.5 - z)
	overlap := 0.4375 + width/2
	return dx+1e-7 > overlap || dz+1e-7 > overlap
}

func HoneySlide(vx, vy, vz float64) (float64, float64, float64) {
	if old := honeyOldDeltaY(vy); old < -honeySlideStart {
		f := -honeyThrottle / old
		vx, vz = vx*f, vz*f
	}
	return vx, (-honeyThrottle - 0.08) * float64(float32(0.98)), vz
}

type FallKind int

const (
	FallGeneric FallKind = iota
	FallHostile
	FallPlayer
)

func FallSound(damage float64, kind FallKind) registry.Sound {
	small, big := registry.SoundEntityGenericSmallFall, registry.SoundEntityGenericBigFall
	switch kind {
	case FallHostile:
		small, big = registry.SoundEntityHostileSmallFall, registry.SoundEntityHostileBigFall
	case FallPlayer:
		small, big = registry.SoundEntityPlayerSmallFall, registry.SoundEntityPlayerBigFall
	}
	if damage > 4 {
		return big
	}
	return small
}

func PowderFallSound(fall float64, kind FallKind) (registry.Sound, bool) {
	if fall < 4 {
		return 0, false
	}
	if fall < 7 {
		return FallSound(0, kind), true
	}
	return FallSound(5, kind), true
}

func FallResetSweep(w BlockReader, fallDistance float64, was, now player.Position, isPlayer, netherPortalInstant bool) bool {
	if fallDistance == 0 {
		return false
	}
	dx, dy, dz := now.X-was.X, now.Y-was.Y, now.Z-was.Z
	length := math.Sqrt(dx*dx + dy*dy + dz*dz)
	if length < 1 {
		return false
	}
	if length > fallSweepReach {
		scale := fallSweepReach / length
		dx, dy, dz = dx*scale, dy*scale, dz*scale
	}
	return world.TraverseBlocks(was.X, was.Y, was.Z, dx, dy, dz, func(x, y, z, _ int32) bool {
		return writesFallOff(w.BlockAt(x, y, z), isPlayer, netherPortalInstant)
	})
}

const fallSweepReach = 8.0

func writesFallOff(state uint16, isPlayer, netherPortalInstant bool) bool {
	if IsWater(state) {
		return true
	}
	b := registry.BlockOf(state)
	if b.IsFallDamageResetting() {
		return true
	}
	if !isPlayer {
		return false
	}
	switch b {
	case registry.BlockEndPortal, registry.BlockEndGateway:
		return true
	case registry.BlockNetherPortal:
		return netherPortalInstant
	}
	return false
}

func impulseFallDamage(v *player.Vitals, fall, y, safeDistance, modifier float64) float64 {
	if v.ImpulseImpact != nil {
		fall = math.Min(fall, v.ImpulseImpact[1]-y)
		if fall <= 0 {
			ResetImpulse(v)
		} else {
			TryResetImpulse(v)
		}
	}
	damage := FallDamage(fall, safeDistance, modifier)
	if damage > 0 {
		ResetImpulse(v)
	}
	return damage
}

const impulseGraceTicks = 40

func SetImpulseImpact(v *player.Vitals, pos [3]float64) {
	ApplyImpulseGrace(v, impulseGraceTicks)
	v.ImpulseImpact = &pos
}

func ApplyImpulseGrace(v *player.Vitals, ticks int) {
	v.ImpulseGraceTicks = max(v.ImpulseGraceTicks, ticks)
}

func TryResetImpulse(v *player.Vitals) {
	if v.ImpulseGraceTicks == 0 {
		ResetImpulse(v)
	}
}

func ResetImpulse(v *player.Vitals) {
	v.ImpulseGraceTicks, v.ImpulseImpact = 0, nil
}

func TrackMovement(v *player.Vitals, resetFallEffect bool, was, now player.Position, flying, sprinting bool, water Water, swimming, climbing, swept bool, safeFallDistance, fallDamageMultiplier float64, landing Landing) (float64, float64) {
	dy := now.Y - was.Y
	stuck := registry.BlockOf(landing.Feet) == registry.BlockPowderSnow || overlaps(landing.Overlapped, registry.BlockCobweb, registry.BlockSweetBerryBush)
	defer func() {
		if now.OnGround || water != Dry && dy < 1e-5 || climbing || stuck || v.GameMode == protocol.GameModeSpectator {
			TryResetImpulse(v)
		}
	}()
	if v.Dead || v.GameMode == protocol.GameModeSpectator || flying {
		v.FallDistance = 0
		return 0, 0
	}

	if swept {
		v.FallDistance = 0
	}
	if water != Dry || resetFallEffect || stuck && (!now.OnGround || !FallOn(landing.Ground).Powder) {
		v.FallDistance = 0
	} else {
		if climbing {
			v.FallDistance = 0
		}
		if dy < 0 {
			v.FallDistance -= dy
		}
	}
	var fallDamage float64
	var landedFall float64
	switch {
	case now.OnGround:

		landedFall = v.FallDistance

		if v.FallDistance > 0 && !ModeInvulnerable(v.GameMode) {
			if fall := FallOn(landing.Ground); !fall.Powder {
				fallDamage = impulseFallDamage(v, v.FallDistance*fall.Scale+fall.Offset, now.Y, safeFallDistance, fall.Modifier*fallDamageMultiplier)
			}
		}
		v.FallDistance = 0
	case dy > 0:
		if was.OnGround {
			Exhaust(v, jumpExhaustion)
			if sprinting {
				Exhaust(v, 3*jumpExhaustion)
			}
		}
		v.FallDistance = 0
	}

	dx, dz := now.X-was.X, now.Z-was.Z
	centimetres := func(d float64) float64 { return float64(int32(math.Round(d * 100))) }
	switch {
	case swimming || water == Submerged:
		Exhaust(v, centimetres(math.Sqrt(dx*dx+dy*dy+dz*dz))*waterExhaustion*0.01)
	case water == Wading:
		Exhaust(v, centimetres(math.Hypot(dx, dz))*waterExhaustion*0.01)
	case now.OnGround && sprinting:
		Exhaust(v, centimetres(math.Hypot(dx, dz))*sprintExhaustion*0.01)
	}
	return fallDamage, landedFall
}
