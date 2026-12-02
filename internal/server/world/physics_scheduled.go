package world

import "github.com/golem-mc/golem/registry"

// vanilla: ServerLevel.tick
func (p *Physics) runScheduledTicks(changes *[]BlockChange, falls *[]FallingSpawn, primes *[]TNTPrime) {
	p.collectDueTicks(blockTickKind, maxBlockTicksPerTick)
	for p.nextCollected < len(p.collected) {
		next := p.collected[p.nextCollected]
		p.nextCollected++
		if len(p.willTick) != 0 {
			delete(p.willTick, blockBook{next.pos, next.block})
		}
		p.runBlockTick(next, changes, falls, primes)
	}
	p.collected, p.nextCollected = p.collected[:0], 0

	p.collectDueTicks(fluidTickKind, maxFluidTicksPerTick)
	for p.nextCollected < len(p.collected) {
		next := p.collected[p.nextCollected]
		p.nextCollected++
		x, y, z := next.pos.x, next.pos.y, next.pos.z
		state := p.w.BlockAt(x, y, z)
		// vanilla: ServerLevel.tickFluid
		if int(state) >= registry.StateCount {
			continue
		}
		if fs := fluidHolding(state); fs.kind != fluidNone && fluidTypeOf(fs) == next.fluid {
			p.fluidTick(x, y, z, state, fs, changes)
		}
	}
	p.collected, p.nextCollected = p.collected[:0], 0

	// Piston block events can enqueue more events for this drain.
	for {
		next, ok := p.popDueTick(pistonTickKind)
		if !ok {
			break
		}
		p.forgetBooking(next)
		if next.priority == tickPriorityFinalize {
			p.runBlockTick(next, changes, falls, primes)
		} else {
			x, y, z := next.pos.x, next.pos.y, next.pos.z
			if state := p.w.BlockAt(x, y, z); int(state) < registry.StateCount {
				p.pistonEventTick(x, y, z, state, next.event, changes)
			}
		}
	}
}

// collectDueTicks releases each selected booking before any visit runs.
// vanilla: LevelTicks.collectTicks, LevelChunkTicks.poll
func (p *Physics) collectDueTicks(kind tickKind, limit int) {
	for len(p.collected) < limit {
		next, ok := p.popDueTick(kind)
		if !ok {
			break
		}
		if next.event == survivalTickEvent {
			next.fall = p.fallBooked[next.pos]
		}
		p.forgetBooking(next)
		p.collected = append(p.collected, next)
	}
}

func (p *Physics) popDueTick(kind tickKind) (scheduledTick, bool) {
	for len(p.queues[kind]) != 0 && p.queues[kind][0].due <= p.now {
		next := p.popTick(kind)
		if p.tickCancelled(next) {
			delete(p.cancelled, next.seq)
			continue
		}
		if !p.chunkTicksNow(next.pos.x, next.pos.z) {
			p.park(next)
			continue
		}
		return next, true
	}
	return scheduledTick{}, false
}

func (p *Physics) runBlockTick(next scheduledTick, changes *[]BlockChange, falls *[]FallingSpawn, primes *[]TNTPrime) {
	x, y, z := next.pos.x, next.pos.y, next.pos.z
	state := p.w.BlockAt(x, y, z)
	if int(state) >= registry.StateCount || registry.BlockOf(state) != next.block {
		return
	}
	switch next.event {
	case frogspawnHatchEvent:
		p.frogspawnTick(x, y, z, state, changes)
	case snifferEggHatchEvent:
		p.snifferEggTick(x, y, z, state, changes)
	case driedGhastHydrationEvent:
		p.driedGhastTick(x, y, z, state, changes)
	case cauldronDripEvent:
		p.cauldronDripTick(x, y, z, state, changes)
	case leafTickEvent:
		p.leafTick(x, y, z, state, changes)
	case dirtPathTickEvent:
		// vanilla: PathBlock.tick
		p.turnSoilToDirt(x, y, z, changes, &p.effects)
	case farmlandTickEvent:
		p.farmlandSurvivalScheduled(x, y, z, changes)
	case scaffoldingTickEvent:
		p.scaffoldingTick(x, y, z, state, changes, falls)
	case redstoneTickEvent:
		p.redstoneTick(x, y, z, state, changes)
	case coralTickEvent:
		p.coralTick(x, y, z, state, changes)
	case sculkTickEvent:
		p.sculkTick(x, y, z, changes)
	case lightningRodTickEvent:
		p.lightningRodTick(x, y, z, state, changes)
	case survivalTickEvent:
		p.survivalTick(x, y, z, state, next.fall, changes, falls)
	case 0:
		switch block := next.block; {
		case block == registry.BlockWater || block == registry.BlockBubbleColumn:
			p.updateBubbleColumn(x, y, z, state, changes)
		case gravityBlock[block]:
			p.fallTick(x, y, z, state, changes, falls)
		case p.survivalTick(x, y, z, state, false, changes, falls):
		case block == registry.BlockFire:
			p.fireTick(x, y, z, state, changes, primes)
		case block == registry.BlockSugarCane:
			p.caneSurvivalScheduled(x, y, z, changes)
		case block == registry.BlockCactus:
			p.cactusSurvivalScheduled(x, y, z, changes)
		case block == registry.BlockFrostedIce:
			p.frostedIceTick(x, y, z, state, changes)
		case block == registry.BlockCreakingHeart:
			p.creakingHeartTick(x, y, z, state, changes)
		case isEyeblossom(state):
			p.eyeblossomScheduledTick(x, y, z, state, changes)
		default:
			p.redstoneTick(x, y, z, state, changes)
		}
	}
}

// willBlockTick reports whether a collected block tick is still to run.
// vanilla: LevelTicks.willTickThisTick
func (p *Physics) willBlockTick(pos blockKey, block registry.Block) bool {
	remaining := p.collected[p.nextCollected:]
	if len(remaining) == 0 || remaining[0].fluid != 0 {
		return false
	}
	if len(p.willTick) == 0 {
		if p.willTick == nil {
			p.willTick = make(map[blockBook]struct{}, len(remaining))
		}
		for _, tick := range remaining {
			p.willTick[blockBook{tick.pos, tick.block}] = struct{}{}
		}
	}
	_, ok := p.willTick[blockBook{pos, block}]
	return ok
}
