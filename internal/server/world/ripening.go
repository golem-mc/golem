package world

import (
	"github.com/golem-mc/golem/registry"
)

const (
	netherWartMaxAge = 3
	cocoaMaxAge      = 2
	berryBushMaxAge  = 3
)

func (p *Physics) netherWartTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	age, ok := registry.StateInt(state, registry.PropAge)
	if !ok || age >= netherWartMaxAge {
		return
	}
	if p.rng.Intn(10) != 0 {
		return
	}
	p.ripen(x, y, z, state, age, changes)
}

func (p *Physics) cocoaTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if p.rng.Intn(5) != 0 {
		return
	}
	age, ok := registry.StateInt(state, registry.PropAge)
	if !ok || age >= cocoaMaxAge {
		return
	}
	p.ripen(x, y, z, state, age, changes)
}

func (p *Physics) berryBushTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	age, ok := registry.StateInt(state, registry.PropAge)
	if !ok || age >= berryBushMaxAge {
		return
	}
	if p.rng.Intn(5) != 0 {
		return
	}
	if rawLightAt(p.w, x, y+1, z) < 9 {
		return
	}
	p.ripen(x, y, z, state, age, changes)
	p.randomEffects = append(p.randomEffects, Effect{GameEvent: gameEventBlockChange, X: x, Y: y, Z: z})
}

func (p *Physics) ripen(x, y, z int32, state uint16, age int, changes *[]BlockChange) {
	if next, found := registry.WithInt(state, registry.PropAge, age+1); found {
		p.setClientShaped(x, y, z, next, changes)
	}
}
