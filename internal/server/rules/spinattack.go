package rules

import (
	"github.com/golem-mc/golem/internal/protocol"
	"github.com/golem-mc/golem/registry"
	"math"
)

const (
	SpinAttackTicks  = 20
	SpinAttackDamage = 8.0

	SpinAttackBounce = -0.2

	SpinAttackGroundLift = 1.1999999284744263
)

func SpinAttackStrength(stack protocol.ItemStack, ctx ...*EnchContext) float64 {
	return unfilteredEnchValue(stack, ctx, func(e *registry.EnchantmentEffects) *registry.EnchEffect { return e.TridentSpinAttackStrength }, 0)
}

func SpinAttackPush(yaw, pitch float32, strength float64) (x, y, z float64) {
	const rad = math.Pi / 180
	xd := -math.Sin(float64(yaw)*rad) * math.Cos(float64(pitch)*rad)
	yd := -math.Sin(float64(pitch) * rad)
	zd := math.Cos(float64(yaw)*rad) * math.Cos(float64(pitch)*rad)
	s := strength / math.Sqrt(xd*xd+yd*yd+zd*zd)
	return xd * s, yd * s, zd * s
}
