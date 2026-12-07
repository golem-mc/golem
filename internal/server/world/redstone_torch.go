package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

func (p *Physics) torchShouldBeLit(x, y, z int32, block registry.Block, state uint16) bool {
	if block == registry.BlockRedstoneWallTorch {
		return p.signalAt(x, y, z, blocklogic.Opposite(facingOfState(state))) > 0
	}
	return p.signalAt(x, y, z, dirDown) > 0
}

func (p *Physics) torchTooFrequent(x, y, z int32, now int64, record bool) bool {
	key := blockKey{x, y, z}
	list := p.torchToggles[key]
	if record {
		list = append(list, now)
		p.torchToggles[key] = list
	}
	return len(list) >= 8
}

func (p *Physics) pruneTorchToggles(x, y, z int32, now int64) {
	key := blockKey{x, y, z}
	list := p.torchToggles[key]
	for len(list) > 0 && now-list[0] > 60 {
		list = list[1:]
	}
	if len(list) == 0 {
		delete(p.torchToggles, key)
		return
	}
	p.torchToggles[key] = list
}

func (p *Physics) torchTick(x, y, z int32, block registry.Block, state uint16, changes *[]BlockChange, effects *[]Effect) {
	p.pruneTorchToggles(x, y, z, p.now)
	should := p.torchShouldBeLit(x, y, z, block, state)
	lit := registry.StateLit(state)
	wake := func() { p.redstoneWakeAround(x, y, z, changes) }
	if lit && should {
		if p.redstonePower(x, y, z, 15, 0) > 0 {
			return
		}
		off, _ := registry.WithBool(state, registry.PropLit, false)
		p.setClientShaped(x, y, z, off, changes)
		wake()
		if p.torchTooFrequent(x, y, z, p.now, true) {
			*effects = append(*effects, Effect{LevelEvent: 1502, X: x, Y: y, Z: z})
			p.schedulePriority(x, y, z, p.now+torchBurnoutFuse, tickPriorityNormal)
		}
		return
	}
	if !lit && !should && !p.torchTooFrequent(x, y, z, p.now, false) {
		if p.redstonePower(x, y, z, 0, 15) == 0 {
			return
		}
		on, _ := registry.WithBool(state, registry.PropLit, true)
		p.setClientShaped(x, y, z, on, changes)
		wake()
	}
}

func (p *Physics) redstoneWakeAround(x, y, z int32, changes *[]BlockChange) {
	for _, d := range [6]int{dirDown, dirUp, dirNorth, dirSouth, dirWest, dirEast} {
		p.wireWakeFrom(x+dirDelta[d][0], y+dirDelta[d][1], z+dirDelta[d][2], true, changes)
	}
	p.wireWakeNeighbors(x, y, z, changes)
}
