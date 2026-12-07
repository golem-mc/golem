package world

import (
	"math/rand"
	"strconv"

	"github.com/golem-mc/golem/registry"
)

const (
	frostedIceMaxAge           = 3
	frostedIceNeighboursToAge  = 4
	frostedIceNeighboursToMelt = 2
	frostedIceMeltLight        = 11
)

func frostedIcePlaceDelay(rng *rand.Rand) int64 {
	return int64(60 + rng.Intn(61))
}

func frostedIceMeltDelay(rng *rand.Rand) int64 {
	return int64(20 + rng.Intn(21))
}

var frostedIceAges, frostedIceStateByAge = func() (map[uint16]int, [frostedIceMaxAge + 1]uint16) {
	ages := make(map[uint16]int, frostedIceMaxAge+1)
	var states [frostedIceMaxAge + 1]uint16
	for age := 0; age <= frostedIceMaxAge; age++ {
		id, ok := registry.FindState("minecraft:frosted_ice", map[string]string{"age": strconv.Itoa(age)})
		if !ok {
			continue
		}
		states[age] = id
		ages[id] = age
	}
	return ages, states
}()

func frostedIceAgeOf(state uint16) int { return frostedIceAges[state] }

func (p *Physics) frostedIceFewerNeighboursThan(x, y, z int32, limit int) bool {
	count := 0
	for _, d := range dirDelta {
		if registry.BlockOf(p.w.BlockAt(x+d[0], y+d[1], z+d[2])) == registry.BlockFrostedIce {
			count++
			if count >= limit {
				return false
			}
		}
	}
	return true
}

func (p *Physics) meltIce(x, y, z int32, state uint16, changes *[]BlockChange, effects *[]Effect) {
	if p.w.WaterEvaporates(x, y, z) {
		if air, ok := p.veto(HookFade, x, y, z, airState, [3]int32{}); ok {
			p.setShaped(x, y, z, air, changes)
		}
		return
	}
	water, ok := p.veto(HookFade, x, y, z, waterByLevel[0], [3]int32{})
	if !ok {
		return
	}
	p.setShaped(x, y, z, water, changes)
	*effects = append(*effects, Effect{GameEvent: gameEventBlockDestroy, X: x, Y: y, Z: z})
}

func (p *Physics) slightlyMeltFrostedIce(x, y, z int32, state uint16, changes *[]BlockChange) bool {
	age := frostedIceAgeOf(state)
	if age < frostedIceMaxAge {
		p.setClientShaped(x, y, z, frostedIceStateByAge[age+1], changes)
		return false
	}
	p.meltIce(x, y, z, state, changes, &p.effects)
	return true
}

func (p *Physics) frostedIceTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	age := frostedIceAgeOf(state)
	if p.rng.Intn(3) == 0 || p.frostedIceFewerNeighboursThan(x, y, z, frostedIceNeighboursToAge) {
		brightness := int(p.w.MaxLocalRawLightAt(x, y, z))
		if p.w.DimensionName() == EndName {
			brightness = int(p.w.BlockLightAt(x, y, z))
		}
		if brightness > frostedIceMeltLight-age-registry.LightDampening(state) &&
			p.slightlyMeltFrostedIce(x, y, z, state, changes) {
			for _, d := range dirDelta {
				nx, ny, nz := x+d[0], y+d[1], z+d[2]
				neighbour := p.w.BlockAt(nx, ny, nz)
				if registry.BlockOf(neighbour) != registry.BlockFrostedIce {
					continue
				}
				if !p.slightlyMeltFrostedIce(nx, ny, nz, neighbour, changes) {
					p.schedule(nx, ny, nz, p.now+frostedIceMeltDelay(p.rng))
				}
			}
			return
		}
	}
	p.schedule(x, y, z, p.now+frostedIceMeltDelay(p.rng))
}

func (p *Physics) iceRandomTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if int(p.w.BlockLightAt(x, y, z)) > frostedIceMeltLight-registry.LightDampening(state) {
		p.meltIce(x, y, z, state, changes, &p.randomEffects)
	}
}
