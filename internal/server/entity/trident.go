package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

const (
	TridentBaseDamage   = 8.0
	tridentWaterInertia = 0.99
	tridentStuckDealt   = 4
	tridentEyeClimb     = 0.015
	tridentAccel        = 0.05
	tridentDampen       = 0.95
	TridentReturnVolume = 10.0
	tridentLoyaltyCap   = 127
)

var channelingEnchantment, _ = registry.EnchantmentID("minecraft:channeling")

func NewTrident(id int32, x, y, z, vx, vy, vz float64, pickup ArrowPickup, ownerID int32, stack protocol.ItemStack, seed int64, contexts ...*rules.EnchContext) *Arrow {
	a := NewArrow(id, x, y, z, vx, vy, vz, false, ArrowBaseDamage, pickup, ownerID, seed)
	a.Trident = true
	a.HitSound = registry.SoundItemTridentHitGround
	a.Channeling = max(stack.Enchantments[channelingEnchantment], 0)
	a.Weapon = stack
	ctx := rules.EnchContext{Victim: protocol.EntityTypeTrident, Attacker: -1, DirectAttacker: -1}
	if len(contexts) > 0 && contexts[0] != nil {
		ctx = *contexts[0]
	}
	ctx.Rand = a.Rand
	a.Loyalty = min(rules.TridentReturnAcceleration(stack, &ctx), tridentLoyaltyCap)
	return a
}

func (a *Arrow) TridentDeflect(w World) {
	a.dealtDamage = true
	a.VX *= -0.5
	a.VY *= -0.5
	a.VZ *= -0.5
	a.VX *= 0.02
	a.VY *= 0.2
	a.VZ *= 0.02
	a.Yaw += 170 + a.Rand.Float32()*20
	a.arrowTickTail(w)
}

func (a *Arrow) tridentReturnTick(w World, owner *ArrowTarget) []ArrowEvent {
	if a.ShakeTicks > 0 {
		a.ShakeTicks--
	}
	first := !a.NoPhysics

	aimX := (owner.MinX + owner.MaxX) / 2
	aimY := owner.EyeY
	aimZ := (owner.MinZ + owner.MaxZ) / 2
	if !first && owner.Type != protocol.EntityTypePlayer &&
		math.Sqrt((a.X-aimX)*(a.X-aimX)+(a.Y-aimY)*(a.Y-aimY)+(a.Z-aimZ)*(a.Z-aimZ)) < owner.MaxX-owner.MinX+1 {
		a.Dead = true
		return []ArrowEvent{{Kind: ArrowGone}}
	}
	a.NoPhysics = true

	vecX, vecY, vecZ := aimX-a.X, aimY-a.Y, aimZ-a.Z
	length := math.Sqrt(vecX*vecX + vecY*vecY + vecZ*vecZ)
	loyalty := float64(a.Loyalty)
	a.Y += vecY * tridentEyeClimb * loyalty
	a.VX = a.VX * tridentDampen
	a.VY = a.VY * tridentDampen
	a.VZ = a.VZ * tridentDampen
	if length >= 1e-4 {
		a.VX += vecX / length * tridentAccel * loyalty
		a.VY += vecY / length * tridentAccel * loyalty
		a.VZ += vecZ / length * tridentAccel * loyalty
	}

	a.Yaw = lerpRotation(a.Yaw, arrowTargetYaw(-a.VX, -a.VZ))
	a.Pitch = lerpRotation(a.Pitch, arrowTargetPitch(a.VY, a.VX, a.VZ))

	a.SetPos(a.X+a.VX, a.Y+a.VY, a.Z+a.VZ)
	a.VX *= arrowAirDrag
	a.VY *= arrowAirDrag
	a.VZ *= arrowAirDrag
	a.touchWater(w)

	if !first {
		return nil
	}
	return []ArrowEvent{{Kind: ArrowTridentReturn, X: a.X, Y: a.Y, Z: a.Z}}
}

func (a *Arrow) DealtDamage() bool {
	return a.dealtDamage
}

func (a *Arrow) RestoreDealtDamage(dealt bool) {
	a.dealtDamage = dealt
}

func tridentHitDamage(a *Arrow, target *ArrowTarget) float64 {
	damage := TridentBaseDamage
	if len(a.Weapon.Enchantments) > 0 {
		ctx := &rules.EnchContext{
			DamageType:     rules.DamageTypeTrident,
			Direct:         false,
			Victim:         target.Type,
			DirectAttacker: protocol.EntityTypeTrident,
		}
		a.bindLoot(ctx, target)
		damage = rules.EnchantedDamage(a.Weapon, ctx, damage)
	}
	return damage
}
