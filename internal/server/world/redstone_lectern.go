package world

import "github.com/golem-mc/golem/registry"

const lecternPulseTicks = 2

func (p *Physics) LecternPageChanged(x, y, z int32) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockLectern {
		return nil, nil, nil
	}
	var changes []BlockChange
	p.effects, p.wakePrimes = nil, nil
	p.lecternSetPowered(x, y, z, state, true, &changes)
	p.schedule(x, y, z, p.now+lecternPulseTicks)
	p.analogOutputChanged(x, y, z, p.now)
	effects, primes := p.takeWake()
	return changes, effects, primes
}

func (p *Physics) LecternBookChanged(x, y, z int32, hasBook bool) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockLectern {
		return nil, nil, nil
	}
	var changes []BlockChange
	p.effects, p.wakePrimes = nil, nil
	next, _ := registry.WithBool(state, registry.PropPowered, false)
	next, _ = registry.WithBool(next, registry.PropHasBook, hasBook)
	p.setClientShaped(x, y, z, next, &changes)
	p.wireWakeNeighbors(x, y, z, &changes)
	p.wireWakeNeighbors(x, y-1, z, &changes)
	p.analogOutputChanged(x, y, z, p.now)
	effects, primes := p.takeWake()
	return changes, effects, primes
}

func (p *Physics) lecternSetPowered(x, y, z int32, state uint16, powered bool, changes *[]BlockChange) {
	next, _ := registry.WithBool(state, registry.PropPowered, powered)
	p.setClientShaped(x, y, z, next, changes)
	p.wireWakeNeighbors(x, y, z, changes)
	p.wireWakeNeighbors(x, y-1, z, changes)
}
