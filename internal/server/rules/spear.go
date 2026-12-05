package rules

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
)

const StabKnockback = 0.4

func StabDamage(held protocol.ItemStack, ctx *EnchContext, attackDamage, strength float64) (damage, magic float64) {
	magic = (EnchantedDamage(held, ctx, attackDamage) - attackDamage) * strength
	return AttackDamage(attackDamage, false, strength) + magic, magic
}

func StabCountsAsHit(hurtLanded, dealsKnockback bool) bool {
	return hurtLanded || dealsKnockback
}

type PiercingAftermath struct {
	Wear int32

	Exhaustion float64

	Impulse    [3]float64
	HasImpulse bool

	Sound protocol.SoundHolder

	Level  int32
	Effect registry.EnchEntityEffect
}

func PostPiercingAttack(weapon protocol.ItemStack, user EnchUser, yaw, pitch float32) []PiercingAftermath {
	var out []PiercingAftermath
	ctx := EnchContext{User: user}
	for _, ench := range enchantsOn(weapon) {
		for _, spawned := range ench.def.Effects.PostPiercingAttack {
			if !enchCondition(spawned.Requires, &ctx) {
				continue
			}
			e := spawned.Effect
			a := PiercingAftermath{Sound: protocol.SoundHolder{ID: -1}, Level: ench.level, Effect: e, Exhaustion: enchLevelValue(e.ApplyExhaustion, ench.level)}
			a.Wear = int32(enchLevelValue(e.ChangeItemDamage, ench.level))
			if i := e.ApplyImpulse; i != nil {
				a.Impulse = LookImpulse(yaw, pitch, i.CoordinateScale, enchLevelValue(i.Magnitude, ench.level))
				a.HasImpulse = true
			}
			if s := e.PlaySound; s != nil {
				sound := s.Sound
				if len(s.Sounds) > 0 {
					sound = s.Sounds[min(max(int(ench.level)-1, 0), len(s.Sounds)-1)]
				}
				a.Sound = sound
			}
			out = append(out, a)
		}
	}
	return out
}

func LookImpulse(yaw, pitch float32, scale [3]float32, magnitude float64) [3]float64 {
	const rad = math.Pi / 180
	x := -math.Sin(float64(yaw)*rad) * math.Cos(float64(pitch)*rad)
	y := -math.Sin(float64(pitch) * rad)
	z := math.Cos(float64(yaw)*rad) * math.Cos(float64(pitch)*rad)
	return [3]float64{
		x * float64(scale[0]) * magnitude,
		y * float64(scale[1]) * magnitude,
		z * float64(scale[2]) * magnitude,
	}
}
