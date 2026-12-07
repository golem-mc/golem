package world

import "github.com/golem-mc/golem/registry"

const observerDelay = 2

func (p *Physics) observerTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	powered := !registry.StatePowered(state)
	next, _ := registry.WithBool(state, registry.PropPowered, powered)
	p.setClientShaped(x, y, z, next, changes)
	if powered {
		p.schedulePriority(x, y, z, p.now+observerDelay, tickPriorityNormal)
	}
	p.repeaterWakeFront(x, y, z, facingOfState(state), changes)
}

func (p *Physics) observerOnPlace(x, y, z int32, state uint16, changes *[]BlockChange) {
	if !registry.StatePowered(state) || p.hasBlockTick(blockKey{x, y, z}, registry.BlockObserver) {
		return
	}
	off, _ := registry.WithBool(state, registry.PropPowered, false)
	p.setClient(x, y, z, off, changes)
	p.repeaterWakeFront(x, y, z, facingOfState(state), changes)
}

func (p *Physics) observerAfterRemoval(x, y, z int32, state uint16, changes *[]BlockChange) {
	if !registry.StatePowered(state) || !p.hasBlockTick(blockKey{x, y, z}, registry.BlockObserver) {
		return
	}
	p.repeaterWakeFront(x, y, z, facingOfState(state), changes)
}
