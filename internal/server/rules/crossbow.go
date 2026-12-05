package rules

import (
	"github.com/golem-mc/golem/registry"

	"github.com/golem-mc/golem/internal/protocol"
)

const (
	CrossbowArrowPower = 3.15

	CrossbowFireworkPower = 1.6
)

func CrossbowShotPower(anyFirework bool) float64 {
	if anyFirework {
		return CrossbowFireworkPower
	}
	return CrossbowArrowPower
}

func CrossbowWearPerShot(firework bool) int32 {
	if firework {
		return 3
	}
	return 1
}

func CrossbowChargeTicks(crossbow protocol.ItemStack, ctx ...*EnchContext) int32 {
	value := unfilteredEnchValue(crossbow, ctx, func(e *registry.EnchantmentEffects) *registry.EnchEffect { return e.CrossbowChargeTime }, 1.25)
	return int32(float32(max(0, value)) * 20)
}

func CrossbowChargeStep(elapsed, duration int32) (start, mid, load bool) {
	share := func(e int32) float32 { return float32(e) / float32(duration) }
	first := func(percent float32) bool {
		return share(elapsed) >= percent && !(share(elapsed-1) >= percent)
	}
	return first(0.2), first(0.5), share(elapsed) >= 1
}

func CrossbowProjectileCount(crossbow protocol.ItemStack, ctx ...*EnchContext) int {
	value := itemEnchValue(crossbow, ctx, func(e *registry.EnchantmentEffects) []registry.EnchConditional { return e.ProjectileCount }, 1)
	return max(0, int(value))
}

func CrossbowMaxSpread(crossbow protocol.ItemStack, ctx ...*EnchContext) float32 {
	value := itemEnchValue(crossbow, ctx, func(e *registry.EnchantmentEffects) []registry.EnchConditional { return e.ProjectileSpread }, 0)
	return float32(max(0, value))
}

func CrossbowAngles(n int, maxAngle float32) []float32 {
	angles := make([]float32, n)
	var step float32
	if n > 1 {
		step = 2 * maxAngle / float32(n-1)
	}
	offset := float32((n-1)%2) * step / 2
	direction := float32(1)
	for i := range n {
		angles[i] = offset + direction*float32((i+1)/2)*step
		direction = -direction
	}
	return angles
}

func PiercingLevel(weapon, ammo protocol.ItemStack, contexts ...*EnchContext) int32 {
	ctx := EnchContext{Tool: ammo, Victim: -1, Attacker: -1, DirectAttacker: -1}
	if len(contexts) > 0 && contexts[0] != nil {
		ctx.Rand = contexts[0].Rand
	}
	value := itemEnchValue(weapon, []*EnchContext{&ctx}, func(e *registry.EnchantmentEffects) []registry.EnchConditional { return e.ProjectilePiercing }, 0)
	return max(0, int32(value))
}

func CrossbowDraw(crossbow, ammo protocol.ItemStack, infinite bool, ctx *EnchContext) (volley []protocol.ItemStack, spent int32) {
	if ammo.Empty() {
		return nil, 0
	}
	n := CrossbowProjectileCount(crossbow, ctx)
	volley = make([]protocol.ItemStack, 0, n)
	for i := range n {
		use := int32(0)
		if i == 0 && !infinite {
			use = ProcessAmmoUse(crossbow, ammo)
		}
		if use > ammo.Count {
			continue
		}
		if use > 0 || i == 0 {
			spent = use
		}
		if use < 0 {
			continue
		}
		one := ammo
		one.Count = 1
		switch {
		case use == 0:
			one.Intangible = true
		case use > 1:
			one.Count = use
		}
		volley = append(volley, one)
	}
	return volley, spent
}
