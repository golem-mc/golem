package world

import (
	"github.com/golem-mc/golem/registry"
)

const (
	driedGhastMaxHydration = 3

	driedGhastHydrationDelay = 5000

	driedGhastHydrationEvent = 1 << 7
)

type GhastlingSpawn struct {
	X, Y, Z int32
	Facing  string
}

func (p *Physics) TakeGhastlingSpawns() []GhastlingSpawn {
	out := p.ghastlings
	p.ghastlings = nil
	return out
}

func (p *Physics) driedGhastRandomTick(x, y, z int32, state uint16) {
	hydration, ok := registry.StateInt(state, registry.PropHydration)
	if !ok {
		return
	}
	if !registry.StateBool(state, registry.PropWaterlogged) && hydration <= 0 {
		return
	}
	p.scheduleDriedGhast(x, y, z, p.now+driedGhastHydrationDelay)
}

func (p *Physics) scheduleDriedGhast(x, y, z int32, due int64) {
	p.scheduleBooked(p.ghastBooked, x, y, z, due, driedGhastHydrationEvent)
}

func (p *Physics) driedGhastTick(x, y, z int32, state uint16, changes *[]BlockChange) {
	if registry.BlockOf(state) != registry.BlockDriedGhast {
		return
	}
	hydration, ok := registry.StateInt(state, registry.PropHydration)
	if !ok {
		return
	}
	if !registry.StateBool(state, registry.PropWaterlogged) {
		if hydration <= 0 {
			return
		}
		if next, ok := registry.WithInt(state, registry.PropHydration, hydration-1); ok {
			p.setClientShaped(x, y, z, next, changes)
		}
		return
	}
	if hydration >= driedGhastMaxHydration {
		p.setShaped(x, y, z, waterByLevel[0], changes)
		p.ghastlings = append(p.ghastlings, GhastlingSpawn{X: x, Y: y, Z: z, Facing: registry.StateValue(state, registry.PropFacing)})
		return
	}
	p.effects = append(p.effects, Effect{
		SoundID: registry.SoundBlockDriedGhastTransition, X: x, Y: y, Z: z, Volume: 1, Pitch: 1,
	})
	if next, ok := registry.WithInt(state, registry.PropHydration, hydration+1); ok {
		p.setClientShaped(x, y, z, next, changes)
	}
}
