package world

import "github.com/golem-mc/golem/registry"

func (p *Physics) TargetProjectiled(x, y, z int32, power, hold int) ([]BlockChange, []Effect, []TNTPrime) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	if registry.BlockOf(state) != registry.BlockTarget || p.hasBlockTick(blockKey{x, y, z}, registry.BlockTarget) {
		return nil, nil, nil
	}
	var changes []BlockChange
	p.effects, p.wakePrimes = nil, nil
	next, _ := registry.WithInt(state, registry.PropPower, power)
	p.setClient(x, y, z, next, &changes)
	p.wireWakeNeighbors(x, y, z, &changes)
	p.shapeUpdateNeighbors(x, y, z, &changes)
	p.schedule(x, y, z, p.now+int64(hold))
	effects, primes := p.takeWake()
	return changes, effects, primes
}

func (p *Physics) targetOnPlace(x, y, z int32, state, oldState uint16, changes *[]BlockChange) {
	if registry.BlockOf(oldState) == registry.BlockOf(state) {
		return
	}
	if registry.StatePower(state) == 0 || p.hasBlockTick(blockKey{x, y, z}, registry.BlockTarget) {
		return
	}
	next, _ := registry.WithInt(state, registry.PropPower, 0)
	p.setClient(x, y, z, next, changes)
}

func (p *Physics) targetTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if registry.StatePower(state) == 0 {
		return
	}
	next, _ := registry.WithInt(state, registry.PropPower, 0)
	p.setClient(x, y, z, next, changes)
	p.wireWakeNeighbors(x, y, z, changes)
	p.shapeUpdateNeighbors(x, y, z, changes)
}
