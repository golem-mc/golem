package world

import (
	"github.com/golem-mc/golem/internal/server/blocklogic"
	"github.com/golem-mc/golem/registry"
)

const commandBlockDelay = 1

func (p *Physics) commandBlockPowerChanged(x, y, z int32, block registry.Block, state uint16) {
	be := p.w.BlockEntity(x, y, z)
	if be == nil || be.Kind != KindCommandBlock {
		return
	}
	var book bool
	be.Use(func(b *BlockEntity) {
		powered := p.hasNeighborSignal(x, y, z)
		if b.Powered == powered {
			return
		}
		b.Powered = powered
		book = powered && !b.Automatic && block != registry.BlockChainCommandBlock
	})
	if book {
		p.commandBlockMark(x, y, z, state)
	}
}

func (p *Physics) commandBlockMark(x, y, z int32, state uint16) {
	met := p.commandConditionMet(x, y, z, state)
	if be := p.w.BlockEntity(x, y, z); be != nil && be.Kind == KindCommandBlock {
		be.Use(func(b *BlockEntity) { b.ConditionMet = met })
	}
	p.schedule(x, y, z, p.now+commandBlockDelay)
}

// Entity locks are taken one at a time so facing command blocks cannot deadlock.
func (p *Physics) commandConditionMet(x, y, z int32, state uint16) bool {
	if !registry.StateBool(state, registry.PropConditional) {
		return true
	}
	back := blocklogic.Opposite(facingOfState(state))
	bx, by, bz := x+dirDelta[back][0], y+dirDelta[back][1], z+dirDelta[back][2]
	if !isCommandBlock[registry.BlockOf(p.w.BlockAt(bx, by, bz))] {
		return false
	}
	be := p.w.BlockEntity(bx, by, bz)
	if be == nil || be.Kind != KindCommandBlock {
		return false
	}
	met := false
	be.Use(func(b *BlockEntity) { met = b.SuccessCount > 0 })
	return met
}

func (p *Physics) commandBlockTick(x, y, z int32, state uint16) {
	block := registry.BlockOf(state)
	be := p.w.BlockEntity(x, y, z)
	if be == nil || be.Kind != KindCommandBlock {
		return
	}
	if block == registry.BlockChainCommandBlock {
		p.analogOutputChanged(x, y, z, p.now)
		return
	}
	met := p.commandConditionMet(x, y, z, state)
	var run, reschedule bool
	be.Use(func(b *BlockEntity) {
		wasMet := b.ConditionMet
		if block == registry.BlockRepeatingCommandBlock {
			b.ConditionMet = met
			reschedule = b.Powered || b.Automatic
		}
		if wasMet {
			run = true
		} else if registry.StateBool(state, registry.PropConditional) {
			b.SuccessCount = 0
		}
	})
	if run {
		p.commandRuns = append(p.commandRuns, CommandRun{X: x, Y: y, Z: z})
	}
	if reschedule {
		p.schedule(x, y, z, p.now+commandBlockDelay)
	}
	p.analogOutputChanged(x, y, z, p.now)
}

func (p *Physics) CommandConditionMet(x, y, z int32, state uint16) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.commandConditionMet(x, y, z, state)
}

func (p *Physics) ScheduleCommandBlock(x, y, z int32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.w.BlockAt(x, y, z)
	if !isCommandBlock[registry.BlockOf(state)] {
		return
	}
	p.commandBlockMark(x, y, z, state)
}
