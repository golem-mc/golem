package rules

import (
	"math"
	"math/rand"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

func BowPower(chargeTicks int) float64 {
	f := float64(chargeTicks) / 20.0
	f = (f*f + 2*f) / 3
	if f > 1 {
		f = 1
	}
	return f
}

const playerAttackSpeedBase = 4.0

const criticalStrength = 0.9

const KnockbackAttackBonus = 0.5

func AttackKnockback(enchantedKnockback float64, knockbackAttack bool) float64 {
	extra := enchantedKnockback / 2
	if knockbackAttack {
		extra += KnockbackAttackBonus
	}
	return extra
}

func AttackSpeed(held protocol.ItemStack) float64 {
	return playerAttackSpeedBase + float64(registry.AttackSpeed(held.ItemID))
}

func AttackStrengthScale(ticks int, attackSpeed float64) float64 {
	s := (float64(ticks) + 0.5) / (1 / attackSpeed * 20)
	if s < 0 {
		return 0
	}
	if s > 1 {
		return 1
	}
	return s
}

const StabChargeTolerance = 5

func CannotAttackWithItem(held protocol.ItemStack, ticks, tolerance int, attackSpeed float64) bool {
	required := float64(registry.StackMinimumAttackCharge(held))
	return required > 0 && float64(ticks+tolerance)/(1/attackSpeed*20) < required
}

func AttackDamage(attackDamage float64, falling bool, strength float64) float64 {
	return AttackDamageBonus(attackDamage, 0, falling, strength)
}

func AttackDamageBonus(attackDamage, bonus float64, falling bool, strength float64) float64 {
	damage := attackDamage*(0.2+strength*strength*0.8) + bonus
	if falling && strength > criticalStrength {
		damage *= criticalMultiplier
	}
	return damage
}

type Blow struct {
	Strength  float64
	Critical  bool
	Sprinting bool
	OnGround  bool

	KnownSpeedSq float64

	Speed      float64
	Sword      bool
	MagicBoost float64
}

type AttackFeedback struct {
	Knockback bool
	Critical  bool
	Sweep     bool
	Strong    bool
	Magic     bool
}

func (b Blow) Feedback() AttackFeedback {
	full := b.Strength > criticalStrength
	knockback := b.Sprinting && full
	critical := full && b.Critical
	return AttackFeedback{
		Knockback: knockback,
		Critical:  critical,
		Sweep: full && !critical && !knockback && b.OnGround &&

			b.KnownSpeedSq < math.Pow(float64(float32(b.Speed))*2.5, 2) && b.Sword,
		Strong: full,
		Magic:  b.MagicBoost > 0,
	}
}

const sweepPlainDamage = 1.0

func SweepDamage(sweepingRatio, baseDamage float64) float64 {
	return sweepPlainDamage + sweepingRatio*baseDamage
}

const SweepShove = 0.4

const (
	sweepGrowSide     = 1.0
	sweepGrowVertical = 0.25
	sweepMaxFeetSq    = 9.0
)

func SweptVolume(minX, minY, minZ, maxX, maxY, maxZ float64) (min, max [3]float64) {
	return [3]float64{minX - sweepGrowSide, minY - sweepGrowVertical, minZ - sweepGrowSide},
		[3]float64{maxX + sweepGrowSide, maxY + sweepGrowVertical, maxZ + sweepGrowSide}
}

func SweepReaches(ax, ay, az, bx, by, bz float64, volMin, volMax, bodyMin, bodyMax [3]float64) bool {
	dx, dy, dz := ax-bx, ay-by, az-bz
	return dx*dx+dy*dy+dz*dz < sweepMaxFeetSq && BoxesIntersect(volMin, volMax, bodyMin, bodyMax)
}

func DamageIndicatorCount(dealt float64) int32 {
	if dealt <= 2 {
		return 0
	}
	return int32(dealt * 0.5)
}

const knockbackDirectionEpsilonSq = 1.0e-5

const knockbackDirectionJitter = 0.01

func KnockbackDirection(dx, dz float64, rng *rand.Rand) (ux, uz float64) {
	for dx*dx+dz*dz < knockbackDirectionEpsilonSq {
		dx = (rng.Float64() - rng.Float64()) * knockbackDirectionJitter
		dz = (rng.Float64() - rng.Float64()) * knockbackDirectionJitter
	}
	distance := math.Hypot(dx, dz)
	return dx / distance, dz / distance
}

func KnockbackFacing(yaw float64) (ux, uz float64) {
	rad := yaw * math.Pi / 180
	return -math.Sin(rad), math.Cos(rad)
}

func ExtraKnockbackPush(yaw, k float64) (vx, vy, vz float64) {
	ux, uz := KnockbackFacing(yaw)
	return ux * k, 0.1, uz * k
}

func KnockbackExtra(dx, dz, yaw, extra, scale float64, onGround bool, rng *rand.Rand) (vx, vy, vz float64) {
	ux, uz := KnockbackDirection(dx, dz, rng)
	if onGround {
		vy = knockbackStrength * scale
	}
	if extra <= 0 {
		return ux * knockbackStrength * scale, vy, uz * knockbackStrength * scale
	}
	ex, ez := KnockbackFacing(yaw)
	vx = (ux*knockbackStrength/2 + ex*extra) * scale
	vz = (uz*knockbackStrength/2 + ez*extra) * scale
	if onGround {
		vy = math.Min(knockbackStrength, (knockbackStrength/2+extra)*scale)
	}
	return vx, vy, vz
}

func KnockbackExtraOnly(yaw, extra, scale float64, onGround bool) (vx, vy, vz float64) {
	ux, uz := KnockbackFacing(yaw)
	if onGround {
		vy = math.Min(knockbackStrength, extra*scale)
	}
	return ux * extra * scale, vy, uz * extra * scale
}

const (
	arrowPunchPush = 0.6
	arrowPunchLift = 0.1
)

func ArrowDefaultKnockback(flightVX, flightVZ, scale float64, onGround bool, rng *rand.Rand) (vx, vy, vz float64) {
	if scale <= 0 {
		return 0, 0, 0
	}
	ux, uz := KnockbackDirection(flightVX, flightVZ, rng)
	if onGround {
		vy = knockbackStrength * scale
	}
	return ux * knockbackStrength * scale, vy, uz * knockbackStrength * scale
}

func ArrowPunch(flightVX, flightVZ, punch, scale float64) (vx, vy, vz float64) {
	if punch <= 0 || scale <= 0 {
		return 0, 0, 0
	}
	horizontal := math.Hypot(flightVX, flightVZ)
	if horizontal <= 1e-9 {
		return 0, 0, 0
	}
	ux, uz := flightVX/horizontal, flightVZ/horizontal
	push := punch * arrowPunchPush * scale
	return ux * push, arrowPunchLift, uz * push
}

func DamageAfterArmour(damage, points, toughness float64) float64 {
	return DamageAfterArmourEffective(damage, points, toughness, 0)
}

func DamageAfterArmourEffective(damage, points, toughness, effectiveness float64) float64 {
	d, p := float32(damage), float32(points)
	tough := 2 + float32(toughness)/4
	effective := min(20, max(p*0.2, p-d/tough))
	fraction := effective / 25
	if effectiveness != 0 {
		fraction = min(1, max(0, fraction+float32(effectiveness)))
	}
	return float64(d * (1 - fraction))
}

func DamageAfterEnchantmentProtection(damage, points float64) float64 {
	if points <= 0 {
		return damage
	}
	return float64(float32(damage) * (1 - min(20, float32(points))/25))
}

func ArmourWearPerPiece(damage float64) int32 {
	return int32(math.Max(1, math.Floor(damage/4)))
}

func ArmourBypassed(damageType registry.DamageType) bool {
	return damageType.InTag(registry.DamageTypeTagIDBypassesArmor)
}

func SnowballHitDamage(entityType int32) float64 {
	if registry.EntityType(entityType) == registry.EntityTypeBlaze {
		return 3
	}
	return 0
}

func MobAttackAfterDifficulty(damage float64, difficulty uint8) float64 {
	return ScaledWithDifficulty(damage, difficulty)
}

func ScaledWithDifficulty(damage float64, difficulty uint8) float64 {
	switch difficulty {
	case DifficultyPeaceful:
		return 0
	case DifficultyEasy:
		return math.Min(damage/2+1, damage)
	case DifficultyHard:
		return damage * 3 / 2
	}
	return damage
}

type Killer struct {
	Name   protocol.Text
	Weapon protocol.ItemStack
}

func (k *Killer) weaponText() (protocol.Text, bool) {
	if k == nil || k.Weapon.Empty() || k.Weapon.CustomName == nil {
		return protocol.Text{}, false
	}
	return ItemText(k.Weapon, 1), true
}

func DeathMessage(damageType registry.DamageType, victim protocol.Text, killer *Killer) protocol.Text {
	if damageType.Info().DeathMessage == registry.DeathMessageIntentionalGameDesign {

		return protocol.Text{
			Translate: deathKey(damageType) + ".message",
			With:      []protocol.Text{victim, badRespawnLink(deathKey(damageType))},
		}
	}
	if killer == nil && damageType.Info().DeathMessage != registry.DeathMessageFallVariants {

		return protocol.Text{Translate: deathKey(damageType), With: []protocol.Text{victim}}
	}
	named := victim
	if killer != nil {
		named = killer.Name
	}
	switch damageType {
	case DamageTypeArrow, DamageTypeTrident,
		DamageTypePlayerAttack, DamageTypeMobAttack, DamageTypeMobAttackNoAggro, DamageTypeMaceSmash,
		DamageTypeThorns, DamageTypeSting:

		key := deathKey(damageType)
		if item, ok := killer.weaponText(); ok {
			return protocol.Text{
				Translate: key + ".item",
				With:      []protocol.Text{victim, named, item},
			}
		}
		return protocol.Text{
			Translate: key,
			With:      []protocol.Text{victim, named},
		}
	case DamageTypeIndirectMagic:

		return protocol.Text{
			Translate: deathKey(damageType),
			With:      []protocol.Text{victim, named},
		}
	case DamageTypeOutOfWorld:
		return protocol.Text{
			Translate: deathKey(damageType),
			With:      []protocol.Text{victim},
		}
	case DamageTypeExplosion, DamageTypePlayerExplosion:

		if item, ok := killer.weaponText(); ok {
			return protocol.Text{
				Translate: "death.attack.explosion.player.item",
				With:      []protocol.Text{victim, named, item},
			}
		}
		if killer != nil && damageType == DamageTypeExplosion {
			return protocol.Text{
				Translate: "death.attack.explosion",
				With:      []protocol.Text{victim, named},
			}
		}
		if killer != nil {
			return protocol.Text{
				Translate: "death.attack.explosion.player",
				With:      []protocol.Text{victim, named},
			}
		}
		return protocol.Text{
			Translate: "death.attack.explosion",
			With:      []protocol.Text{victim},
		}
	case DamageTypeFireworks:

		if item, ok := killer.weaponText(); ok {
			return protocol.Text{
				Translate: "death.attack.fireworks.item",
				With:      []protocol.Text{victim, named, item},
			}
		}
		if killer != nil {
			return protocol.Text{
				Translate: "death.attack.fireworks.player",
				With:      []protocol.Text{victim, named},
			}
		}
		return protocol.Text{
			Translate: "death.attack.fireworks",
			With:      []protocol.Text{victim},
		}
	case DamageTypeFallingAnvil, DamageTypeFallingBlock, DamageTypeFallingStalactite:

		key := deathKey(damageType)
		return protocol.Text{
			Translate: key,
			With:      []protocol.Text{victim, named},
		}
	case DamageTypeStarve:
		return protocol.Text{
			Translate: deathKey(damageType),
			With:      []protocol.Text{victim},
		}
	case DamageTypeGenericKill:
		return protocol.Text{
			Translate: deathKey(damageType),
			With:      []protocol.Text{victim},
		}
	case DamageTypeInFire, DamageTypeOnFire, DamageTypeLava,
		DamageTypeDrown, DamageTypeInWall, DamageTypeCactus,
		DamageTypeHotFloor, DamageTypeSweetBerryBush, DamageTypeCampfire,
		DamageTypeMagic, DamageTypeWither, DamageTypeFreeze, DamageTypeOutsideBorder,
		DamageTypeStalagmite, DamageTypeGeneric:

		key := deathKey(damageType)
		return namedDeath(key, victim, killer)
	default:
		if damageType.Info().DeathMessage == registry.DeathMessageFallVariants {
			return protocol.Text{
				Translate: "death.fell.accident.generic",
				With:      []protocol.Text{victim},
			}
		}
		return namedDeath(deathKey(damageType), victim, killer)
	}
}

func namedDeath(key string, victim protocol.Text, killer *Killer) protocol.Text {
	if killer == nil {
		return protocol.Text{Translate: key, With: []protocol.Text{victim}}
	}
	if item, ok := killer.weaponText(); ok {
		return protocol.Text{Translate: key + ".item", With: []protocol.Text{victim, killer.Name, item}}
	}
	return protocol.Text{Translate: key, With: []protocol.Text{victim, killer.Name}}
}

func KillCreditMessage(damageType registry.DamageType, victim protocol.Text, credit *Killer) protocol.Text {
	key := DeathMessage(damageType, victim, nil).Translate
	if isFallVariantType(damageType) {

		key = deathKey(damageType)
	}
	return protocol.Text{Translate: key + ".player", With: []protocol.Text{victim, credit.Name}}
}

func badRespawnLink(msgKey string) protocol.Text {
	const issue = "MCPE-28723"
	return protocol.Text{
		Translate: "chat.square_brackets",
		With:      []protocol.Text{{Translate: msgKey + ".link"}},
		ClickURL:  "https://bugs.mojang.com/browse/" + issue,
		HoverText: &protocol.Text{Text: issue},
	}
}

func IronGolemLift(resistance float64) float64 {
	return float64(float32(0.4)) * math.Max(0, 1-resistance)
}
