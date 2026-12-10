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
			spawned.Effect.Each(func(e registry.EnchEntityEffect) {
				a := PiercingAftermath{Sound: protocol.SoundHolder{ID: -1}, Level: ench.level, Effect: e, Exhaustion: enchLevelValue(e.ApplyExhaustion, ench.level)}
				a.Wear = int32(enchLevelValue(e.ChangeItemDamage, ench.level))
				if i := e.ApplyImpulse; i != nil {
					a.Impulse = LookImpulse(yaw, pitch, i.Direction, i.CoordinateScale, enchLevelValue(i.Magnitude, ench.level))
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
			})
		}
	}
	return out
}

func LookImpulse(yaw, pitch float32, dir, scale [3]float32, magnitude float64) [3]float64 {
	const rad = math.Pi / 180
	rx, ry := float64(pitch)*rad, -float64(yaw)*rad
	sx, cx := math.Sin(rx), math.Cos(rx)
	sy, cy := math.Sin(ry), math.Cos(ry)
	dx, dy, dz := float64(dir[0]), float64(dir[1]), float64(dir[2])
	y1 := dy*cx - dz*sx
	z1 := dy*sx + dz*cx
	x2 := dx*cy + z1*sy
	z2 := -dx*sy + z1*cy
	return [3]float64{
		x2 * float64(scale[0]) * magnitude,
		y1 * float64(scale[1]) * magnitude,
		z2 * float64(scale[2]) * magnitude,
	}
}
