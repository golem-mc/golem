package entity

import (
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

// insideSteps collects the fire, lava, extinguish, cauldron and powder-snow
// contacts of a walk by effect step, to replay after the walk.
// vanilla: InsideBlockEffectApplier.StepBasedCollector
type insideSteps struct {
	// fires, cauldrons and snows hold every step's cells; a step owns the
	// range since the previous step's end.
	fires      []float32
	cauldrons  [][3]int32
	snows      [][3]int32
	steps      []stepEffects
	lava       int
	extinguish bool
	lastStep   int
}

type stepEffects struct {
	fires, cauldrons, snows int // end of this step's range
	lava                    int
	extinguish              bool
}

// insideApplier applies one step's effects to a body. Each callback runs only
// while the body is alive; dead reports it.
type insideApplier struct {
	dead       func() bool
	snow       func()                            // the step met powder snow
	fires      func(damages []float32)           // the step's fire cells
	lava       func(cells int)                   // the step's lava contacts
	extinguish func(cauldrons, snows [][3]int32) // the step extinguishes
}

func (c *insideSteps) begin(step int) {
	if step != c.lastStep {
		c.flush()
		c.lastStep = step
	}
}

func (c *insideSteps) addFire(damage float32) { c.fires = append(c.fires, damage) }
func (c *insideSteps) addLava()               { c.lava++ }
func (c *insideSteps) addWater()              { c.extinguish = true }

func (c *insideSteps) addSnow(x, y, z int32) {
	c.snows = append(c.snows, [3]int32{x, y, z})
	c.extinguish = true
}

func (c *insideSteps) addCauldron(x, y, z int32) {
	c.cauldrons = append(c.cauldrons, [3]int32{x, y, z})
	c.extinguish = true
}

func (c *insideSteps) flush() {
	prev := stepEffects{}
	if n := len(c.steps); n > 0 {
		prev = c.steps[n-1]
	}
	if len(c.fires) > prev.fires || c.lava > 0 || c.extinguish || len(c.cauldrons) > prev.cauldrons || len(c.snows) > prev.snows {
		c.steps = append(c.steps, stepEffects{len(c.fires), len(c.cauldrons), len(c.snows), c.lava, c.extinguish})
	}
	c.lava = 0
	c.extinguish = false
}

// replay applies each step in order, stopping when the body dies. A step runs
// snow, fire, lava, then extinguish.
// vanilla: InsideBlockEffectApplier.applyAndClear
func (c *insideSteps) replay(a *insideApplier) {
	c.flush()
	prev := stepEffects{}
	for _, st := range c.steps {
		if a.dead() {
			return
		}
		if st.snows > prev.snows {
			a.snow()
		}
		if st.fires > prev.fires {
			a.fires(c.fires[prev.fires:st.fires])
		}
		if st.lava > 0 && !a.dead() {
			a.lava(st.lava)
		}
		if st.extinguish && !a.dead() {
			a.extinguish(c.cauldrons[prev.cauldrons:st.cauldrons], c.snows[prev.snows:st.snows])
		}
		prev = st
	}
}

// vehicleBurnPass applies per-cell hurts in effect-step order, stopping when
// a hurt removes the vehicle. Ignition is deduplicated per step; hurts are not.
// Powder snow adds one frozen tick per step (once however many cells it meets),
// lava clears the count. No non-living entity type is in freeze_immune_entity_types.
// A layered cauldron met while on fire is appended to doused, and powder snow
// to melted, as the step's extinguish runs. A cactus hurts during the walk;
// every other effect replays after it, only for a live vehicle.
// vanilla: InsideBlockEffectApplier.StepBasedCollector, Entity.applyEffectsFromBlocks,
// CactusBlock.entityInside
func vehicleBurnPass(w World, move bodyMove, rel AABB, fire, frozen *int, dead *bool, hurt func(float64, registry.DamageType, bool) bool, visit insideVisitor, doused, melted *[][3]int32) (burns, fizzles int) {
	if *dead {
		return
	}
	wasOnFire := *fire > 0
	previousFire := *fire
	var fireBuf [16]float32
	var stepBuf [4]stepEffects
	steps := insideSteps{fires: fireBuf[:0], steps: stepBuf[:0], lastStep: -1}
	walkInside(w, []bodyMove{move}, rel, func(x, y, z int32, state uint16, step int, from AABB, dx, dy, dz float64) bool {
		steps.begin(step)
		if *dead {
			return false
		}
		if visit != nil {
			visit(x, y, z, state, step, from, dx, dy, dz)
		}
		switch {
		case rules.IsFire(state):
			damage := fireBlockDamage
			if rules.IsSoulFire(state) {
				damage = soulFireDamage
			}
			steps.addFire(damage)
		case rules.IsPowderSnow(state):
			steps.addSnow(x, y, z)
		case rules.IsLayeredCauldron(state):
			steps.addCauldron(x, y, z)
		case rules.IsCactus(state):
			hurt(float64(cactusDamage), rules.DamageTypeCactus, false)
		case sweptLavaCauldron(x, y, z, state, from, dx, dy, dz):
			steps.addLava()
		default:
			switch sweptFluid(w, x, y, z, state, from, dx, dy, dz) {
			case fluidLava:
				steps.addLava()
			case fluidWater:
				steps.addWater()
			}
		}
		return !*dead
	})
	steps.replay(&insideApplier{
		dead: func() bool { return *dead },
		snow: func() { *frozen = min(rules.FullyFrozenTicks, *frozen+1) },
		fires: func(damages []float32) {
			// vanilla: BaseFireBlock.fireIgnite (a vehicle is not a player)
			if fireContactIgnites(fire) {
				*fire = max(*fire, fireTicksFire)
			}
			for _, damage := range damages {
				if *dead {
					return
				}
				hurt(float64(damage), rules.DamageTypeInFire, false)
			}
		},
		lava: func(cells int) {
			*frozen = 0 // vanilla: InsideBlockEffectType.CLEAR_FREEZE
			*fire = max(*fire, fireTicksLava)
			for range cells {
				if *dead {
					return
				}
				if hurt(float64(lavaDamage), rules.DamageTypeLava, false) {
					burns++
				}
			}
		},
		extinguish: func(cauldrons, snows [][3]int32) {
			// vanilla: LayeredCauldronBlock.entityInside and
			// PowderSnowBlock.entityInside act only for a body still on fire.
			if *fire > 0 {
				*doused = append(*doused, cauldrons...)
				*melted = append(*melted, snows...)
			}
			*fire = 0
		},
	})
	if *fire > 0 && rainLandsOn(w, move.tx, move.ty, move.tz, rel.maxY-rel.minY) {
		*fire = 0
	}
	if wasOnFire && *fire <= 0 {
		fizzles++
	}
	// vanilla: Entity.getFireImmuneTicks (vehicles return zero)
	if *fire <= 0 && *fire <= previousFire {
		*fire = 0
	}
	return
}
