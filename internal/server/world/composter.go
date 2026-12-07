package world

import "github.com/golem-mc/golem/registry"

const composterReadyDelay = 20

func (p *Physics) composterOnPlace(x, y, z int32, state uint16) {
	if registry.StateValue(state, registry.PropLevel) == "7" {
		p.schedulePriority(x, y, z, p.now+composterReadyDelay, tickPriorityNormal)
	}
}

func (p *Physics) composterTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if registry.StateValue(state, registry.PropLevel) != "7" {
		return
	}
	old := p.w.BlockAt(x, y, z)
	if next, ok := registry.WithInt(state, registry.PropLevel, 8); ok {
		p.setClient(x, y, z, next, changes)
		p.neighborUpdate(x, y, z, old, p.w.BlockAt(x, y, z), changes, wakeWithShapePass)
		p.shapeUpdateNeighbors(x, y, z, changes)
		p.effects = append(p.effects, Effect{SoundID: registry.SoundBlockComposterReady, X: x, Y: y, Z: z, Volume: 1, Pitch: 1})
	}
}
