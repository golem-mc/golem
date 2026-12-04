package entity

import (
	"github.com/golem-mc/golem/internal/server/rules"
	"github.com/golem-mc/golem/registry"
)

type insideSteps struct {
	// A slice pointing into its own collector would force the buffers onto the heap.
	fireBuf   [16]float32
	fireMore  []float32
	nFires    int
	stepBuf   [4]stepEffects
	stepMore  []stepEffects
	nSteps    int
	cauldrons [][3]int32
	snows     [][3]int32

	lava       int
	extinguish bool
	lastStep   int
}

type stepEffects struct {
	fires, cauldrons, snows int
	lava                    int
	extinguish              bool
}

func (c *insideSteps) start() { c.lastStep = -1 }

func (c *insideSteps) fires() []float32 {
	if c.fireMore != nil {
		return c.fireMore
	}
	return c.fireBuf[:c.nFires]
}

func (c *insideSteps) steps() []stepEffects {
	if c.stepMore != nil {
		return c.stepMore
	}
	return c.stepBuf[:c.nSteps]
}

func (c *insideSteps) begin(step int) {
	if step != c.lastStep {
		c.flush()
		c.lastStep = step
	}
}

func (c *insideSteps) addFire(damage float32) {
	if c.fireMore == nil && c.nFires < len(c.fireBuf) {
		c.fireBuf[c.nFires] = damage
	} else {
		if c.fireMore == nil {
			c.fireMore = append(make([]float32, 0, 2*len(c.fireBuf)), c.fireBuf[:]...)
		}
		c.fireMore = append(c.fireMore, damage)
	}
	c.nFires++
}

func (c *insideSteps) addLava()  { c.lava++ }
func (c *insideSteps) addWater() { c.extinguish = true }

func (c *insideSteps) addSnow(x, y, z int32) {
	c.snows = append(c.snows, [3]int32{x, y, z})
	c.extinguish = true
}

func (c *insideSteps) addCauldron(x, y, z int32) {
	c.cauldrons = append(c.cauldrons, [3]int32{x, y, z})
	c.extinguish = true
}

func (c *insideSteps) flush() {
	var prev stepEffects
	if c.nSteps > 0 {
		prev = c.steps()[c.nSteps-1]
	}
	if c.nFires > prev.fires || c.lava > 0 || c.extinguish || len(c.cauldrons) > prev.cauldrons || len(c.snows) > prev.snows {
		st := stepEffects{c.nFires, len(c.cauldrons), len(c.snows), c.lava, c.extinguish}
		if c.stepMore == nil && c.nSteps < len(c.stepBuf) {
			c.stepBuf[c.nSteps] = st
		} else {
			if c.stepMore == nil {
				c.stepMore = append(make([]stepEffects, 0, 2*len(c.stepBuf)), c.stepBuf[:]...)
			}
			c.stepMore = append(c.stepMore, st)
		}
		c.nSteps++
	}
	c.lava = 0
	c.extinguish = false
}

type stepView struct {
	snow       bool
	fires      []float32
	lava       int
	extinguish bool
	cauldrons  [][3]int32
	snows      [][3]int32
}

func (c *insideSteps) view() int {
	c.flush()
	return c.nSteps
}

func (c *insideSteps) step(i int) stepView {
	steps := c.steps()
	var prev stepEffects
	if i > 0 {
		prev = steps[i-1]
	}
	st := steps[i]
	return stepView{
		snow:       st.snows > prev.snows,
		fires:      c.fires()[prev.fires:st.fires],
		lava:       st.lava,
		extinguish: st.extinguish,
		cauldrons:  c.cauldrons[prev.cauldrons:st.cauldrons],
		snows:      c.snows[prev.snows:st.snows],
	}
}

// Cactus hurts during the walk, before deferred effects replay for surviving vehicles.
func vehicleBurnPass(w World, move bodyMove, rel AABB, fire, frozen *int, dead *bool, hurt func(float64, registry.DamageType, bool) bool, visit insideVisitor, doused, melted *[][3]int32) (burns, fizzles int) {
	if *dead {
		return
	}
	wasOnFire := *fire > 0
	wasFreezing := *frozen > 0
	previousFire := *fire
	var steps insideSteps
	steps.start()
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
	for i := range steps.view() {
		if *dead {
			break
		}
		st := steps.step(i)
		if st.snow {
			*frozen = min(rules.FullyFrozenTicks, *frozen+1)
		}
		if len(st.fires) > 0 {
			*frozen = 0
			if fireContactIgnites(fire) {
				*fire = max(*fire, fireTicksFire)
			}
			for _, damage := range st.fires {
				if *dead {
					break
				}
				hurt(float64(damage), rules.DamageTypeInFire, false)
			}
		}
		if *dead {
			break
		}
		if st.lava > 0 {
			*frozen = 0
			*fire = max(*fire, fireTicksLava)
			for range st.lava {
				if *dead {
					break
				}
				if hurt(float64(lavaDamage), rules.DamageTypeLava, false) {
					burns++
				}
			}
		}
		if !*dead && st.extinguish {
			if *fire > 0 {
				*doused = append(*doused, st.cauldrons...)
				*melted = append(*melted, st.snows...)
			}
			*fire = 0
		}
	}
	if *fire > 0 && rainLandsOn(w, move.tx, move.ty, move.tz, rel.maxY-rel.minY) {
		*fire = 0
	}
	if wasOnFire && *fire <= 0 || wasFreezing && *frozen <= 0 {
		fizzles++
	}
	if *fire <= 0 && *fire <= previousFire {
		*fire = 0
	}
	return
}
