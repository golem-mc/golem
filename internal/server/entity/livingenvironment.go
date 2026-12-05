package entity

import (
	"math"

	"github.com/golem-mc/golem/internal/server/effect"
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

func livingHotFloorContact(state uint16, careful bool, gear func() []rules.EnchPiece, hurt func(float64, registry.DamageType)) {
	if registry.BlockOf(state) == registry.BlockMagmaBlock && !careful &&
		!rules.ImmuneToDamage(gear(), &rules.EnchContext{DamageType: rules.DamageTypeHotFloor, Direct: true}) {
		hurt(1, rules.DamageTypeHotFloor)
	}
}

func livingCactusContact(w World, box AABB, scan *contactScan, hurt func(float64, registry.DamageType)) {
	if scan.touches(w, box, contactCactus) {
		box.insideCells(func(x, y, z int32) {
			if registry.BlockOf(w.BlockAt(x, y, z)) == registry.BlockCactus {
				hurt(float64(cactusDamage), rules.DamageTypeCactus)
			}
		})
	}
}

func livingBerryBushContact(w World, box AABB, scan *contactScan, dx, dz float64, hurt func(float64, registry.DamageType)) {
	if rules.BerryBushMoving(dx, dz) && scan.touches(w, box, contactBerryBush) {
		box.insideCells(func(x, y, z int32) {
			if state := w.BlockAt(x, y, z); registry.BlockOf(state) == registry.BlockSweetBerryBush && rules.BerryBushBears(state) {
				hurt(1, rules.DamageTypeSweetBerryBush)
			}
		})
	}
}

func livingWitherRoseContact(w World, box AABB, scan *contactScan, invulnerable func(registry.DamageType, bool) bool, apply func(effect.Instance)) {
	difficulty := w.Difficulty()
	if difficulty == rules.DifficultyPeaceful || !scan.touches(w, box, contactWitherRose) {
		return
	}
	if in, ok := rules.WitherRoseEffect(difficulty, invulnerable(rules.DamageTypeWither, false)); ok {
		apply(in)
	}
}

func livingFireContact(w World, box AABB, fire *int, ignite func(ticks int, x, y, z int32), hurt func(float64, registry.DamageType)) {
	ignited := false
	box.insideCells(func(x, y, z int32) {
		state := w.BlockAt(x, y, z)
		if amount, lit := rules.CampfireDamage(state); lit {
			hurt(amount, rules.DamageTypeCampfire)
			return
		}
		if !rules.IsFire(state) {
			return
		}
		damage := fireBlockDamage
		if registry.BlockOf(state) == registry.BlockSoulFire {
			damage = soulFireDamage
		}
		if !ignited {
			ignited = true
			if fireContactIgnites(fire) {
				ignite(fireTicksFire, x, y, z)
			}
		}
		hurt(float64(damage), rules.DamageTypeInFire)
	})
}

func livingLavaContact(w World, box AABB, inLava bool, ignite func(ticks int, x, y, z int32), hurt func(float64, registry.DamageType)) {
	var lx, ly, lz int32
	found := false
	box.insideCells(func(x, y, z int32) {
		state := w.BlockAt(x, y, z)
		if registry.BlockOf(state) == registry.BlockLava || registry.BlockOf(state) == registry.BlockLavaCauldron {
			inLava = true
			if !found {
				lx, ly, lz, found = x, y, z, true
			}
		}
	})
	if inLava {
		if !found {
			lx = int32(math.Floor((box.minX + box.maxX) / 2))
			ly = int32(math.Floor(box.minY))
			lz = int32(math.Floor((box.minZ + box.maxZ) / 2))
		}
		ignite(fireTicksLava, lx, ly, lz)
		hurt(float64(lavaDamage), rules.DamageTypeLava)
	}
}

func livingFireTick(ticks *int, immune, inLava bool, hurt func(float64, registry.DamageType)) {
	if *ticks == 0 {
		return
	}
	if immune {
		*ticks = 0
		return
	}
	if *ticks > 0 {
		if *ticks%20 == 0 && !inLava {
			hurt(1, rules.DamageTypeOnFire)
		}
		*ticks--
	}
}

func douseFire(ticks *int, wet bool) bool {
	if !wet || *ticks <= 0 {
		return false
	}
	*ticks = 0
	return true
}

func livingAirTick(air *int, maxAir int, submerged, drain, refill bool, spend func() bool, increase func(int) int) bool {
	if submerged && drain {
		if spend() {
			*air--
		}
		if *air <= rules.AirDrownFloor {
			*air = 0
			return true
		}
	} else if *air < maxAir && (!submerged || refill) {
		*air = increase(*air)
	}
	return false
}

func increaseLivingAirSupply(air int) int {
	return min(air+airRefillPerTick, rules.MaxAirSupply)
}

func fireContactIgnites(fire *int) bool {
	if *fire < 0 {
		*fire++
	}
	return *fire >= 0
}
